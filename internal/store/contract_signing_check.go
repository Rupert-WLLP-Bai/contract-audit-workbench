// File metadata (manifest mirror):
// Purpose: Checks contract signing content: structured signing drafts versus immutable finalized versions, field and restricted-field comparisons, and authorization checks.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"context"
	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/contractmoney"
	"contractaudit/internal/fault"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
)

func validateManualSigningComparison(confirmation ManualSigningComparison, revisionID string) error {
	if !confirmation.Confirmed {
		return fault.Invalid("必须由授权人员确认已对照签署原件逐项核对结构化转录")
	}
	if err := normalizeContractUUIDField("manual_comparison.contract_revision_id", &confirmation.ContractRevisionID); err != nil {
		return err
	}
	if confirmation.ContractRevisionID != revisionID {
		return fault.Invalid("人工核对确认必须绑定同一不可变合同修订")
	}
	confirmation.SignedMaterialDigest = strings.ToLower(strings.TrimSpace(confirmation.SignedMaterialDigest))
	if len(confirmation.SignedMaterialDigest) != 64 || !lowerHexDigest(confirmation.SignedMaterialDigest) {
		return fault.Invalid("人工核对确认必须绑定签署原件 SHA-256")
	}
	if confirmation.Scope != clmSigningComparisonScope {
		return fault.Invalid("人工核对范围必须覆盖全部结构化业务字段及受限字段")
	}
	return nil
}
func lowerHexDigest(value string) bool {
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}
func contractmoneyStageForSigning() contractmoney.Stage {
	return contractmoney.StageFinal
}
func normalizeContractUUIDField(field string, value *string) error {
	normalized, err := normalizeContractUUID(*value)
	if err != nil {
		return fault.Invalid(field + " 必须是有效 UUID")
	}
	*value = normalized
	return nil
}
func signingComparableFields(draft DraftContent) map[string]any {
	// The same canonical flattener used by immutable-version diffing covers all
	// structured business fields, including performance, assets, funding,
	// guarantees, attachments and party details. Server-pinned snapshots and
	// restricted fields retain their existing dedicated handling.
	return flattenContractDraft(draft)
}
func compareSignedTerms(ctx context.Context, tx pgx.Tx, current accounts.User, record clmContractRecord,
	revisionID string, signed DraftContent) (ContractSigningCheckResult, error) {
	frozen, err := loadFrozenContractVersion(ctx, tx, accounts.Tenant(current), record.ContractID, revisionID)
	if err != nil {
		return ContractSigningCheckResult{}, err
	}
	seal, err := loadContractVersionSeal(ctx, tx, accounts.Tenant(current), record.ContractID, revisionID)
	if err != nil {
		return ContractSigningCheckResult{}, err
	}
	if seal == nil {
		return ContractSigningCheckResult{}, fault.Conflict("定稿版本缺少完整的校验记录，无法核对签署稿")
	}
	if sha256Bytes(frozen.Snapshot) != frozen.SnapshotDigest || seal.SnapshotDigest != frozen.SnapshotDigest {
		return ContractSigningCheckResult{}, fault.Conflict("定稿版本的内容与保存时的摘要不一致")
	}
	materials, err := loadContractVersionMaterials(ctx, tx, accounts.Tenant(current), record.ContractID, revisionID)
	if err != nil {
		return ContractSigningCheckResult{}, err
	}
	materialsDigest, err := canonicalHash(materials)
	if err != nil {
		return ContractSigningCheckResult{}, err
	}
	if seal.MaterialsDigest != materialsDigest {
		return ContractSigningCheckResult{}, fault.Conflict("定稿版本的材料与保存时的摘要不一致")
	}
	var baseline DraftContent
	if err := unmarshalStoredDraft(frozen.Snapshot, &baseline); err != nil {
		return ContractSigningCheckResult{}, err
	}
	fields := diffFrozenFields(signingComparableFields(baseline), signingComparableFields(signed))
	signedFingerprints, err := computeRestrictedFingerprintsBound(ctx, &signed, clmFieldBinding(record.TenantID, record.ContractID, "supplier.payee_name"), &seal.RestrictedFingerprints)
	if err != nil {
		return ContractSigningCheckResult{}, err
	}
	signedSeal := &contractVersionSeal{RestrictedFingerprints: signedFingerprints}
	restricted := diffRestrictedFields(true, seal, signedSeal)
	result := ContractSigningCheckResult{
		ContractID: record.ContractID, BaselineRevisionID: revisionID,
		ComparisonMethod: clmSigningComparisonMethod, ComparisonResult: "transcription_matches_revision", CanRegister: true,
		VerificationStatus: "not_verified_against_source",
		Fields:             fields, RestrictedFields: restricted, Warnings: []string{},
	}
	for _, change := range restricted {
		if change.Changed == nil {
			result.ComparisonResult = "comparison_unavailable"
			result.CanRegister = false
			break
		}
		if *change.Changed {
			result.ComparisonResult = "material_difference"
			result.CanRegister = false
		}
	}
	if len(fields) > 0 && result.CanRegister {
		result.ComparisonResult = "material_difference"
		result.CanRegister = false
	}
	return result, nil
}
func (s *Store) CheckContractSigning(ctx context.Context, user accounts.User, input ContractSigningCheckInput) (ContractSigningCheckResult, error) {
	ctx = commandContext(ctx, user)
	id, err := normalizeContractUUID(input.ContractID)
	if err != nil {
		return ContractSigningCheckResult{}, err
	}
	if err := normalizeContractUUIDField("baseline_revision_id", &input.BaselineRevisionID); err != nil {
		return ContractSigningCheckResult{}, err
	}
	if err := validateMaterialRef(&input.SignedEvidence); err != nil {
		return ContractSigningCheckResult{}, err
	}
	if input.SignedEvidence.Purpose != "signed_contract" {
		return ContractSigningCheckResult{}, fault.Invalid("签署原件材料 purpose 必须为 signed_contract")
	}
	if err := validateManualSigningComparison(input.ManualComparison, input.BaselineRevisionID); err != nil {
		return ContractSigningCheckResult{}, err
	}
	input.LegacyApprovalBasis = strings.TrimSpace(input.LegacyApprovalBasis)
	if runeCount(input.LegacyApprovalBasis) > 2000 {
		return ContractSigningCheckResult{}, fault.Invalid("legacy_approval_basis 最多 2000 个字符")
	}
	sanitizeDraftReferences(&input.SignedContent)
	if err := validateDraftContent(&input.SignedContent); err != nil {
		return ContractSigningCheckResult{}, err
	}
	if err := validateDraftAmounts(&input.SignedContent, contractmoneyStageForSigning()); err != nil {
		return ContractSigningCheckResult{}, err
	}
	if !s.HasDatabase() {
		return ContractSigningCheckResult{}, fault.New(503, "database_unavailable", "服务数据库不可用")
	}
	current, err := trustedUser(user)
	if err != nil {
		return ContractSigningCheckResult{}, err
	}
	tx, err := s.beginContextTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted, AccessMode: pgx.ReadOnly})
	if err != nil {
		return ContractSigningCheckResult{}, err
	}
	defer rollbackCLM(tx)
	if err := setLocalScope(ctx, tx, userScope(current)); err != nil {
		return ContractSigningCheckResult{}, err
	}
	record, err := loadCLMContract(ctx, tx, accounts.Tenant(current), id)
	if err != nil {
		return ContractSigningCheckResult{}, err
	}
	if !authorizeContractRead(ctx, tx, record, current) {
		return ContractSigningCheckResult{}, fault.NotFound("没有找到对应记录")
	}
	if !authorizeContract(record, current, access.Manage) {
		return ContractSigningCheckResult{}, fault.Forbidden("当前授权不能核对合同签署内容")
	}
	if record.AuthorityMode != "native" {
		return ContractSigningCheckResult{}, fault.Forbidden("外部权威合同不能在本地核对签署内容")
	}
	if record.CurrentRevisionID == nil || *record.CurrentRevisionID != input.BaselineRevisionID {
		return ContractSigningCheckResult{}, fault.Conflict("请选择当前定稿版本核对签署稿")
	}
	evidence, err := resolveMaterialVersion(ctx, tx, accounts.Tenant(current), input.SignedEvidence)
	if err != nil {
		return ContractSigningCheckResult{}, err
	}
	if err := requireSigningCaseRead(ctx, tx, current, evidence.CaseOrgID, evidence.CaseID); err != nil {
		return ContractSigningCheckResult{}, err
	}
	if input.ManualComparison.SignedMaterialDigest != evidence.Digest {
		return ContractSigningCheckResult{}, fault.Conflict("人工核对确认中的原件摘要与授权材料版本不一致")
	}
	result, err := compareSignedTerms(ctx, tx, current, record, input.BaselineRevisionID, input.SignedContent)
	if err != nil {
		return ContractSigningCheckResult{}, err
	}
	if record.ValidityState != "active" || (record.LifecycleState != "draft" && record.LifecycleState != "ready_to_sign" && record.LifecycleState != "registered") {
		result.CanRegister = false
		result.Warnings = append(result.Warnings, "contract_state_not_registerable")
	}
	var inReview bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM clm_approval_rounds
		WHERE tenant_id=$1 AND contract_id=$2 AND state='in_review')`, accounts.Tenant(current), id).Scan(&inReview); err != nil {
		return ContractSigningCheckResult{}, err
	}
	if inReview {
		result.CanRegister = false
		result.Warnings = append(result.Warnings, "approval_round_in_review")
	}
	var latestState string
	approvalErr := tx.QueryRow(ctx, `SELECT state FROM clm_approval_rounds WHERE tenant_id=$1 AND contract_id=$2
		AND contract_revision_id=$3 ORDER BY round_number DESC LIMIT 1`, accounts.Tenant(current), id, input.BaselineRevisionID).Scan(&latestState)
	switch {
	case approvalErr == nil && latestState == "approved":
		result.ApprovalStatus = "approved"
	case approvalErr == nil:
		result.ApprovalStatus = "negative_history"
		result.CanRegister = false
		result.Warnings = append(result.Warnings, "approval_negative_history")
	case errors.Is(approvalErr, pgx.ErrNoRows):
		var legacyExists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM clm_legacy_imports WHERE tenant_id=$1 AND contract_id=$2
			AND contract_revision_id=$3 AND approval_history_status='unknown')`, accounts.Tenant(current), id,
			input.BaselineRevisionID).Scan(&legacyExists); err != nil {
			return ContractSigningCheckResult{}, err
		}
		if legacyExists && strings.TrimSpace(input.LegacyApprovalBasis) != "" {
			result.ApprovalStatus = "legacy_history_unknown_with_basis"
		} else {
			result.ApprovalStatus = "no_history"
			result.CanRegister = false
			result.Warnings = append(result.Warnings, "approval_history_required")
		}
	default:
		return ContractSigningCheckResult{}, approvalErr
	}
	if record.LifecycleState == "registered" && result.ApprovalStatus != "legacy_history_unknown_with_basis" {
		result.CanRegister = false
		result.Warnings = append(result.Warnings, "registered_state_requires_legacy_import")
	}
	if result.CanRegister {
		result.VerificationStatus = "human_transcription_confirmed"
		result.Warnings = append(result.Warnings, "source_content_not_machine_verified", "signature_authenticity_not_verified")
	} else {
		result.VerificationStatus = "not_verified_against_source"
		result.Warnings = append(result.Warnings, "manual_source_comparison_required")
	}
	if err := tx.Commit(ctx); err != nil {
		return ContractSigningCheckResult{}, err
	}
	return result, nil
}
