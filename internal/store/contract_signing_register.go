// File metadata (manifest mirror):
// Purpose: Registers contract signing: normalizes signing input, registers transactions, lists registrations, and loads signing summaries.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"context"
	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func validateSigningDate(value string, now time.Time) error {
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil || parsed.Format("2006-01-02") != value {
		return fault.Invalid("signing_date 必须为 YYYY-MM-DD")
	}
	if parsed.Before(time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)) || parsed.After(now.UTC().Truncate(24*time.Hour)) {
		return fault.Invalid("signing_date 必须在 1900-01-01 至服务器当天之间")
	}
	return nil
}
func normalizeSigningInput(input *ContractSigningRegistrationInput) error {
	if input.ExpectedRowVersion < 1 {
		return fault.Invalid("签署登记必须携带当前合同 row_version")
	}
	if err := validateCLMIdempotencyKey(input.IdempotencyKey); err != nil {
		return err
	}
	if err := normalizeContractUUIDField("baseline_revision_id", &input.BaselineRevisionID); err != nil {
		return err
	}
	if err := validateSigningDate(input.SigningDate, time.Now()); err != nil {
		return err
	}
	if err := validateMaterialRef(&input.SignedEvidence); err != nil {
		return err
	}
	if input.SignedEvidence.Purpose != "signed_contract" {
		return fault.Invalid("签署原件材料 purpose 必须为 signed_contract")
	}
	if err := validateManualSigningComparison(input.ManualComparison, input.BaselineRevisionID); err != nil {
		return err
	}
	input.LegacyApprovalBasis = strings.TrimSpace(input.LegacyApprovalBasis)
	if runeCount(input.LegacyApprovalBasis) > 2000 {
		return fault.Invalid("legacy_approval_basis 最多 2000 个字符")
	}
	if input.SignatureEvidenceStatus == "" {
		input.SignatureEvidenceStatus = "document_only"
	}
	switch input.SignatureEvidenceStatus {
	case "unknown", "document_only":
		if strings.TrimSpace(input.SignatureEvidenceRef) != "" {
			return fault.Invalid("signature_evidence_ref 仅可用于 external_evidence")
		}
		input.SignatureEvidenceRef = ""
	case "external_evidence":
		input.SignatureEvidenceRef = strings.TrimSpace(input.SignatureEvidenceRef)
		if input.SignatureEvidenceRef == "" || runeCount(input.SignatureEvidenceRef) > 500 {
			return fault.Invalid("external_evidence 必须提供不超过 500 字的外部证据引用")
		}
	default:
		return fault.Invalid("signature_evidence_status 必须为 unknown、document_only 或 external_evidence")
	}
	if len(input.Parties) < 1 || len(input.Parties) > 20 {
		return fault.Invalid("签署各方必须为 1 到 20 项")
	}
	for index := range input.Parties {
		party := &input.Parties[index]
		party.Role = strings.TrimSpace(party.Role)
		party.Name = strings.TrimSpace(party.Name)
		if party.Role != "buyer" && party.Role != "supplier" && party.Role != "witness" && party.Role != "other" {
			return fault.Invalid("签署方 role 必须为 buyer、supplier、witness 或 other")
		}
		if party.Name == "" || runeCount(party.Name) > 200 {
			return fault.Invalid("签署方 name 必须为 1 到 200 个字符")
		}
	}
	sanitizeDraftReferences(&input.SignedContent)
	if err := validateDraftContent(&input.SignedContent); err != nil {
		return err
	}
	return validateDraftAmounts(&input.SignedContent, contractmoneyStageForSigning())
}
func (s *Store) RegisterContractSigning(ctx context.Context, user accounts.User, input ContractSigningRegistrationInput) (ContractSigningRegistration, error) {
	ctx = commandContext(ctx, user)
	id, err := normalizeContractUUID(input.ContractID)
	if err != nil {
		return ContractSigningRegistration{}, err
	}
	input.ContractID = id
	if err := normalizeSigningInput(&input); err != nil {
		return ContractSigningRegistration{}, err
	}
	digest, err := clmRequestDigest(clmRouteRegisterSigning, "POST", "/api/contracts/"+id+"/registrations", input.ExpectedRowVersion, input)
	if err != nil {
		return ContractSigningRegistration{}, err
	}
	tx, current, err := s.beginCLMWrite(ctx, user, "只读模式下不能登记签署合同", nil)
	if err != nil {
		return ContractSigningRegistration{}, err
	}
	defer rollbackCLM(tx)
	if err := lockWriteReceipt(ctx, tx, current, clmRouteRegisterSigning, input.IdempotencyKey); err != nil {
		return ContractSigningRegistration{}, err
	}
	receipt, found, err := replayCLMWriteReceipt(ctx, tx, current, clmRouteRegisterSigning, input.IdempotencyKey, digest, id)
	if err != nil {
		return ContractSigningRegistration{}, err
	}
	if found {
		var result ContractSigningRegistration
		if err := json.Unmarshal(receipt.Response, &result); err != nil {
			return ContractSigningRegistration{}, err
		}
		record, err := loadCLMContract(ctx, tx, accounts.Tenant(current), id)
		if err != nil || !authorizeContractRead(ctx, tx, record, current) {
			return ContractSigningRegistration{}, fault.NotFound("没有找到对应记录")
		}
		if err := requireSigningCaseRead(ctx, tx, current, result.SignedMaterial.CaseOrgID, result.SignedMaterial.CaseID); err != nil {
			return ContractSigningRegistration{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return ContractSigningRegistration{}, err
		}
		return result, nil
	}
	if err := scopedContractLock(ctx, tx, id); err != nil {
		return ContractSigningRegistration{}, err
	}
	record, err := loadCLMContract(ctx, tx, accounts.Tenant(current), id)
	if err != nil {
		return ContractSigningRegistration{}, err
	}
	if !authorizeContractRead(ctx, tx, record, current) {
		return ContractSigningRegistration{}, fault.NotFound("没有找到对应记录")
	}
	if !authorizeContract(record, current, access.Manage) {
		return ContractSigningRegistration{}, fault.Forbidden("当前授权不能登记签署合同")
	}
	if record.AuthorityMode != "native" {
		return ContractSigningRegistration{}, fault.Forbidden("外部权威合同不能在本地登记")
	}
	if record.ValidityState != "active" || (record.LifecycleState != "draft" && record.LifecycleState != "ready_to_sign" && record.LifecycleState != "registered") {
		return ContractSigningRegistration{}, fault.Conflict("合同当前状态不允许登记签署")
	}
	if record.RowVersion != input.ExpectedRowVersion {
		return ContractSigningRegistration{}, fault.Conflict("合同已被修改，请刷新后重试")
	}
	if record.CurrentRevisionID == nil || *record.CurrentRevisionID != input.BaselineRevisionID {
		return ContractSigningRegistration{}, fault.Conflict("请选择当前定稿版本核对签署稿")
	}
	var inReview bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM clm_approval_rounds
		WHERE tenant_id=$1 AND contract_id=$2 AND state='in_review')`, accounts.Tenant(current), id).Scan(&inReview); err != nil {
		return ContractSigningRegistration{}, err
	}
	if inReview {
		return ContractSigningRegistration{}, fault.Conflict("会签尚未结束，不能登记签署")
	}
	comparison, err := compareSignedTerms(ctx, tx, current, record, input.BaselineRevisionID, input.SignedContent)
	if err != nil {
		return ContractSigningRegistration{}, err
	}
	if !comparison.CanRegister {
		paths := make([]string, 0, len(comparison.Fields)+len(comparison.RestrictedFields))
		for _, field := range comparison.Fields {
			paths = append(paths, field.Path)
		}
		for _, field := range comparison.RestrictedFields {
			if field.Changed == nil || *field.Changed {
				paths = append(paths, field.Path)
			}
		}
		sort.Strings(paths)
		if comparison.ComparisonResult == "comparison_unavailable" {
			return ContractSigningRegistration{}, fault.Conflict("受限字段无法安全比较，不能登记签署合同")
		}
		return ContractSigningRegistration{}, fault.Conflict("签署内容存在实质差异：" + strings.Join(paths, ", "))
	}
	evidence, err := resolveMaterialVersion(ctx, tx, accounts.Tenant(current), input.SignedEvidence)
	if err != nil {
		return ContractSigningRegistration{}, err
	}
	caseRecord, err := loadCLMCase(ctx, tx, current, evidence.CaseOrgID, evidence.CaseID)
	if err != nil {
		return ContractSigningRegistration{}, err
	}
	if input.ManualComparison.SignedMaterialDigest != evidence.Digest {
		return ContractSigningRegistration{}, fault.Conflict("人工核对确认中的原件摘要与授权材料版本不一致")
	}
	_, sealedTerms, _, err := sealDraftContentBound(ctx, input.SignedContent, record.TenantID, record.ContractID)
	if err != nil {
		return ContractSigningRegistration{}, err
	}
	sealedTerms, err = canonicalStoredJSON(ctx, tx, sealedTerms)
	if err != nil {
		return ContractSigningRegistration{}, err
	}
	var approvalRoundID *string
	var approvalBasis, approvalStatus string
	var approvedRound, latestApprovalState string
	err = tx.QueryRow(ctx, `SELECT approval_round_id,state FROM clm_approval_rounds
		WHERE tenant_id=$1 AND contract_id=$2 AND contract_revision_id=$3
		ORDER BY round_number DESC LIMIT 1`, accounts.Tenant(current), id, input.BaselineRevisionID).Scan(&approvedRound, &latestApprovalState)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return ContractSigningRegistration{}, err
	}
	if err == nil && latestApprovalState == "approved" {
		approvalRoundID, approvalBasis, approvalStatus = &approvedRound, "approved_round", "approved_round"
	} else if err == nil {
		return ContractSigningRegistration{}, fault.Conflict("该不可变修订存在退回、撤回或终止会签历史，不能登记签署")
	} else {
		var importedRevision, importedStatus string
		importErr := tx.QueryRow(ctx, `SELECT contract_revision_id::text,approval_history_status FROM clm_legacy_imports
			WHERE tenant_id=$1 AND contract_id=$2`, accounts.Tenant(current), id).Scan(&importedRevision, &importedStatus)
		if errors.Is(importErr, pgx.ErrNoRows) || importedRevision != input.BaselineRevisionID ||
			importedStatus != "unknown" || input.LegacyApprovalBasis == "" {
			return ContractSigningRegistration{}, fault.Conflict("仅可登记已批准修订；历史未知的旧合同须有真实导入记录及明确人工依据")
		}
		if importErr != nil && !errors.Is(importErr, pgx.ErrNoRows) {
			return ContractSigningRegistration{}, importErr
		}
		approvalBasis, approvalStatus = "legacy_manual_basis", "legacy_unknown_with_manual_basis"
	}
	if record.LifecycleState == "registered" && approvalBasis != "legacy_manual_basis" {
		return ContractSigningRegistration{}, fault.Conflict("已登记合同仅允许真实历史导入且历史审批未知的签署补录")
	}
	registrationID, err := newContractUUID()
	if err != nil {
		return ContractSigningRegistration{}, err
	}
	var rowVersion int64
	err = tx.QueryRow(ctx, `UPDATE clm_contracts SET lifecycle_state='registered', row_version=row_version+1,
		updated_at=clock_timestamp() WHERE tenant_id=$1 AND contract_id=$2 AND row_version=$3
		AND authority_mode='native' AND validity_state='active' AND lifecycle_state IN ('draft','ready_to_sign','registered')
		AND current_revision_id=$4 RETURNING row_version`, accounts.Tenant(current), id,
		input.ExpectedRowVersion, input.BaselineRevisionID).Scan(&rowVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return ContractSigningRegistration{}, fault.Conflict("合同状态或版本已变化，请刷新后确认")
	}
	if err != nil {
		return ContractSigningRegistration{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO clm_contract_cases (tenant_id,contract_id,case_org_id,case_id,linked_by)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT (tenant_id,contract_id,case_org_id,case_id) DO NOTHING`,
		accounts.Tenant(current), id, caseRecord.OwnerOrgID, caseRecord.ID, current.ID); err != nil {
		return ContractSigningRegistration{}, err
	}
	warnings := []string{"source_content_not_machine_verified", "signature_authenticity_not_verified"}
	if approvalStatus == "legacy_unknown_with_manual_basis" {
		warnings = append(warnings, "approval_history_unknown")
	}
	result := ContractSigningRegistration{
		RegistrationID: registrationID, ContractID: id, ContractRevisionID: input.BaselineRevisionID,
		SigningDate: input.SigningDate,
		SignedMaterial: ContractVersionMaterial{MaterialID: evidence.MaterialID, MaterialVersionID: evidence.DocumentID,
			MaterialVersion: evidence.Version, Filename: evidence.Filename, Digest: evidence.Digest,
			Purpose: "signed_contract", CaseID: evidence.CaseID, CaseOrgID: evidence.CaseOrgID},
		Parties: input.Parties, SignatureEvidenceStatus: input.SignatureEvidenceStatus,
		SignatureEvidenceRef: input.SignatureEvidenceRef, ApprovalBasis: approvalBasis,
		ApprovalBasisNote:      input.LegacyApprovalBasis,
		ApprovalEvidenceStatus: approvalStatus, ApprovalRoundID: approvalRoundID,
		ComparisonMethod: clmSigningComparisonMethod, ComparisonResult: "human_transcription_confirmed",
		VerificationStatus: "human_transcription_confirmed", ComparisonConfirmedBy: current.ID,
		ComparisonConfirmedAt: time.Now().UTC(), ComparisonScope: clmSigningComparisonScope, Warnings: warnings,
		RegisteredBy: current.ID, RegisteredAt: time.Now().UTC(), ContractState: "registered", RowVersion: rowVersion,
	}
	partiesJSON, err := json.Marshal(input.Parties)
	if err != nil {
		return ContractSigningRegistration{}, err
	}
	varianceJSON, err := json.Marshal(map[string]any{"fields": []any{}, "restricted_fields": comparison.RestrictedFields,
		"verification_status": result.VerificationStatus, "confirmed_by": current.ID,
		"confirmed_at": result.ComparisonConfirmedAt, "scope": result.ComparisonScope,
		"legacy_approval_basis": input.LegacyApprovalBasis})
	if err != nil {
		return ContractSigningRegistration{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO clm_contract_signing_registrations
		(tenant_id,contract_id,registration_id,contract_revision_id,signing_date,
		 signed_material_id,signed_material_version_id,signed_case_org_id,signed_case_id,signed_material_version,
		 signed_filename,signed_digest,parties,signature_evidence_status,signature_evidence_ref,
		 approval_basis,approval_evidence_status,approval_round_id,comparison_method,comparison_result,
		 verification_status,comparison_confirmed_by,comparison_confirmed_at,comparison_scope,
		 approval_basis_note,variance,signed_terms,request_digest,registered_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13::jsonb,$14,$15,$16,$17,$18,$19,'human_transcription_confirmed',
		'human_transcription_confirmed',$20,$21,$22,$23,$24::jsonb,$25::jsonb,$26,$27)`, accounts.Tenant(current), id, registrationID, input.BaselineRevisionID,
		input.SigningDate, evidence.MaterialID, evidence.DocumentID, evidence.CaseOrgID, evidence.CaseID,
		evidence.Version, evidence.Filename, evidence.Digest, string(partiesJSON), input.SignatureEvidenceStatus,
		nullableString(input.SignatureEvidenceRef), approvalBasis, approvalStatus, approvalRoundID,
		clmSigningComparisonMethod, current.ID, result.ComparisonConfirmedAt, clmSigningComparisonScope,
		input.LegacyApprovalBasis, string(varianceJSON), string(sealedTerms), digest, current.ID)
	if err != nil {
		return ContractSigningRegistration{}, clmUniqueViolation(err, "合同已登记过签署事实")
	}
	if err := insertCLMApprovalEvent(ctx, tx, accounts.Tenant(current), id, rowVersion, clmEventSigningRegistered,
		map[string]any{"contract_id": id, "registration_id": registrationID,
			"contract_revision_id": input.BaselineRevisionID, "signing_date": input.SigningDate,
			"signed_digest": evidence.Digest, "approval_evidence_status": approvalStatus,
			"signature_evidence_status": input.SignatureEvidenceStatus}); err != nil {
		return ContractSigningRegistration{}, err
	}
	response, err := json.Marshal(result)
	if err != nil {
		return ContractSigningRegistration{}, err
	}
	if err := insertCLMWriteReceipt(ctx, tx, accounts.Tenant(current), current.ID, clmRouteRegisterSigning,
		input.IdempotencyKey, digest, id, 201, response); err != nil {
		return ContractSigningRegistration{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ContractSigningRegistration{}, err
	}
	return result, nil
}
func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}
func (s *Store) ListContractSigningRegistrations(ctx context.Context, user accounts.User, contractID string) (ContractSigningRegistrationList, error) {
	ctx = commandContext(ctx, user)
	id, err := normalizeContractUUID(contractID)
	if err != nil {
		return ContractSigningRegistrationList{}, err
	}
	if !s.HasDatabase() {
		return ContractSigningRegistrationList{}, fault.New(503, "database_unavailable", "服务数据库不可用")
	}
	current, err := trustedUser(user)
	if err != nil {
		return ContractSigningRegistrationList{}, err
	}
	tx, err := s.beginContextTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted, AccessMode: pgx.ReadOnly})
	if err != nil {
		return ContractSigningRegistrationList{}, err
	}
	defer rollbackCLM(tx)
	if err := setLocalScope(ctx, tx, userScope(current)); err != nil {
		return ContractSigningRegistrationList{}, err
	}
	record, err := loadCLMContract(ctx, tx, accounts.Tenant(current), id)
	if err != nil {
		return ContractSigningRegistrationList{}, err
	}
	if !authorizeContractRead(ctx, tx, record, current) {
		return ContractSigningRegistrationList{}, fault.NotFound("没有找到对应记录")
	}
	rows, err := tx.Query(ctx, `SELECT registration_id,contract_revision_id,signing_date::text,
		signed_material_id,signed_material_version_id,signed_case_org_id,signed_case_id,
		signed_material_version,signed_filename,signed_digest,parties,
		signature_evidence_status,signature_evidence_ref,approval_basis,approval_evidence_status,
		approval_basis_note,approval_round_id,comparison_method,comparison_result,verification_status,
		comparison_confirmed_by,comparison_confirmed_at,comparison_scope,registered_by,registered_at
		FROM clm_contract_signing_registrations WHERE tenant_id=$1 AND contract_id=$2 ORDER BY registered_at DESC`,
		accounts.Tenant(current), id)
	if err != nil {
		return ContractSigningRegistrationList{}, err
	}
	defer rows.Close()
	result := ContractSigningRegistrationList{Items: []ContractSigningRegistration{}}
	for rows.Next() {
		var item ContractSigningRegistration
		var parties []byte
		var approvalID *string
		var signatureRef *string
		if err := rows.Scan(&item.RegistrationID, &item.ContractRevisionID, &item.SigningDate,
			&item.SignedMaterial.MaterialID, &item.SignedMaterial.MaterialVersionID, &item.SignedMaterial.CaseOrgID, &item.SignedMaterial.CaseID,
			&item.SignedMaterial.MaterialVersion, &item.SignedMaterial.Filename, &item.SignedMaterial.Digest, &parties,
			&item.SignatureEvidenceStatus, &signatureRef, &item.ApprovalBasis, &item.ApprovalEvidenceStatus,
			&item.ApprovalBasisNote, &approvalID, &item.ComparisonMethod, &item.ComparisonResult, &item.VerificationStatus,
			&item.ComparisonConfirmedBy, &item.ComparisonConfirmedAt, &item.ComparisonScope,
			&item.RegisteredBy, &item.RegisteredAt); err != nil {
			return ContractSigningRegistrationList{}, err
		}
		item.ContractID = id
		if signatureRef != nil {
			item.SignatureEvidenceRef = *signatureRef
		}
		item.SignedMaterial.Purpose = "signed_contract"
		item.ApprovalRoundID = approvalID
		if err := json.Unmarshal(parties, &item.Parties); err != nil {
			return ContractSigningRegistrationList{}, fault.Conflict("签署登记各方记录无法读取")
		}
		item.Warnings = registrationWarnings(item.ApprovalEvidenceStatus)
		result.Items = append(result.Items, item)
	}
	if err := rows.Err(); err != nil {
		return ContractSigningRegistrationList{}, err
	}
	rows.Close()
	for _, item := range result.Items {
		if err := requireSigningCaseRead(ctx, tx, current, item.SignedMaterial.CaseOrgID, item.SignedMaterial.CaseID); err != nil {
			return ContractSigningRegistrationList{Items: []ContractSigningRegistration{}}, nil
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return ContractSigningRegistrationList{}, err
	}
	return result, nil
}
func registrationWarnings(approvalStatus string) []string {
	warnings := []string{"source_content_not_machine_verified", "signature_authenticity_not_verified"}
	if approvalStatus == "legacy_unknown_with_manual_basis" {
		warnings = append(warnings, "approval_history_unknown")
	}
	return warnings
}
func requireSigningCaseRead(ctx context.Context, tx pgx.Tx, current accounts.User, orgID, caseID string) error {
	if _, err := loadCLMCase(ctx, tx, current, orgID, caseID); err != nil {
		return fault.NotFound("没有找到对应记录")
	}
	return nil
}
func (s *Store) loadContractSigningSummary(ctx context.Context, tx pgx.Tx, current accounts.User, record clmContractRecord) (*ContractSigningRegistration, error) {
	ctx = commandContext(ctx, current)
	var item ContractSigningRegistration
	var parties []byte
	var approvalID *string
	var signatureRef *string
	err := tx.QueryRow(ctx, `SELECT registration_id,contract_revision_id,signing_date::text,
		signed_material_id,signed_material_version_id,signed_case_org_id,signed_case_id,signed_material_version,
		signed_filename,signed_digest,parties,signature_evidence_status,signature_evidence_ref,
		approval_basis,approval_evidence_status,approval_basis_note,approval_round_id,comparison_method,comparison_result,
		verification_status,comparison_confirmed_by,comparison_confirmed_at,comparison_scope,registered_by,registered_at
		FROM clm_contract_signing_registrations WHERE tenant_id=$1 AND contract_id=$2`, record.TenantID, record.ContractID).Scan(
		&item.RegistrationID, &item.ContractRevisionID, &item.SigningDate, &item.SignedMaterial.MaterialID, &item.SignedMaterial.MaterialVersionID,
		&item.SignedMaterial.CaseOrgID, &item.SignedMaterial.CaseID, &item.SignedMaterial.MaterialVersion, &item.SignedMaterial.Filename,
		&item.SignedMaterial.Digest, &parties, &item.SignatureEvidenceStatus, &signatureRef, &item.ApprovalBasis,
		&item.ApprovalEvidenceStatus, &item.ApprovalBasisNote, &approvalID, &item.ComparisonMethod, &item.ComparisonResult,
		&item.VerificationStatus, &item.ComparisonConfirmedBy, &item.ComparisonConfirmedAt, &item.ComparisonScope,
		&item.RegisteredBy, &item.RegisteredAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := requireSigningCaseRead(ctx, tx, current, item.SignedMaterial.CaseOrgID, item.SignedMaterial.CaseID); err != nil {
		return nil, nil
	}
	item.ContractID = record.ContractID
	if signatureRef != nil {
		item.SignatureEvidenceRef = *signatureRef
	}
	item.SignedMaterial.Purpose = "signed_contract"
	item.ApprovalRoundID = approvalID
	if err := json.Unmarshal(parties, &item.Parties); err != nil {
		return nil, fault.Conflict("签署登记各方记录无法读取")
	}
	item.Warnings = registrationWarnings(item.ApprovalEvidenceStatus)
	return &item, nil
}
