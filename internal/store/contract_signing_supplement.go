// File metadata (manifest mirror):
// Purpose: Creates contract supplement agreements with idempotent replay and receipts, and queries supplement agreement lists.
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
	"contractaudit/internal/contractmoney"
	"contractaudit/internal/fault"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s *Store) CreateContractSupplement(ctx context.Context, user accounts.User, input CreateContractSupplementInput) (ContractSupplementResult, error) {
	ctx = commandContext(ctx, user)
	parentID, err := normalizeContractUUID(input.ParentContractID)
	if err != nil {
		return ContractSupplementResult{}, err
	}
	input.ParentContractID = parentID
	if input.ExpectedRowVersion < 1 {
		return ContractSupplementResult{}, fault.Invalid("创建补充协议必须携带主合同 row_version")
	}
	if err := normalizeContractUUIDField("parent_revision_id", &input.ParentRevisionID); err != nil {
		return ContractSupplementResult{}, err
	}
	if err := validateCLMIdempotencyKey(input.IdempotencyKey); err != nil {
		return ContractSupplementResult{}, err
	}
	if input.RelationType != "supplementary_agreement" && input.RelationType != "change_order" {
		return ContractSupplementResult{}, fault.Invalid("relation_type 必须为 supplementary_agreement 或 change_order")
	}
	input.Reason = strings.TrimSpace(input.Reason)
	if input.Reason == "" || runeCount(input.Reason) > 2000 {
		return ContractSupplementResult{}, fault.Invalid("reason 必须为 1 到 2000 个字符")
	}
	sanitizeDraftReferences(&input.Draft)
	if err := validateDraftContent(&input.Draft); err != nil {
		return ContractSupplementResult{}, err
	}
	if err := validateDraftAmounts(&input.Draft, contractmoney.StageDraft); err != nil {
		return ContractSupplementResult{}, err
	}
	digest, err := clmRequestDigest(clmRouteCreateSupplement, "POST", "/api/contracts/"+parentID+"/supplements", input.ExpectedRowVersion, input)
	if err != nil {
		return ContractSupplementResult{}, err
	}
	tx, current, err := s.beginCLMWrite(ctx, user, "只读模式下不能创建补充协议", nil)
	if err != nil {
		return ContractSupplementResult{}, err
	}
	defer rollbackCLM(tx)
	if err := lockWriteReceipt(ctx, tx, current, clmRouteCreateSupplement, input.IdempotencyKey); err != nil {
		return ContractSupplementResult{}, err
	}
	receipt, found, err := loadCLMWriteReceipt(ctx, tx, accounts.Tenant(current), current.ID, clmRouteCreateSupplement, input.IdempotencyKey)
	if err != nil {
		return ContractSupplementResult{}, err
	}
	if found {
		if receipt.RequestDigest != digest || receipt.ContractID != parentID {
			return ContractSupplementResult{}, fault.Conflict("Idempotency-Key已用于不同补充协议请求")
		}
		parent, err := loadCLMContract(ctx, tx, accounts.Tenant(current), parentID)
		if err != nil {
			return ContractSupplementResult{}, err
		}
		if !authorizeContract(parent, current, access.Read) {
			return ContractSupplementResult{}, fault.NotFound("没有找到对应记录")
		}
		if !authorizeContract(parent, current, access.Manage) {
			return ContractSupplementResult{}, fault.Forbidden("当前授权不能创建补充协议")
		}
		var result ContractSupplementResult
		if err := json.Unmarshal(receipt.Response, &result); err != nil {
			return ContractSupplementResult{}, err
		}
		child, err := loadCLMContract(ctx, tx, accounts.Tenant(current), result.Supplement.SupplementContractID)
		if err != nil {
			return ContractSupplementResult{}, err
		}
		if !authorizeContract(child, current, access.Read) {
			return ContractSupplementResult{}, fault.NotFound("没有找到对应记录")
		}
		if !authorizeContract(child, current, access.Manage) {
			return ContractSupplementResult{}, fault.Forbidden("当前授权不能读取补充协议草稿")
		}
		storedDetail, marshalErr := json.Marshal(result.Contract)
		if marshalErr != nil {
			return ContractSupplementResult{}, marshalErr
		}
		result.Contract, err = projectReceiptDetail(ctx, clmWriteReceipt{Response: storedDetail}, current, child)
		if err != nil {
			return ContractSupplementResult{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return ContractSupplementResult{}, err
		}
		return result, nil
	}
	if err := scopedContractLock(ctx, tx, parentID); err != nil {
		return ContractSupplementResult{}, err
	}
	parent, err := loadCLMContract(ctx, tx, accounts.Tenant(current), parentID)
	if err != nil {
		return ContractSupplementResult{}, err
	}
	if !authorizeContract(parent, current, access.Read) {
		return ContractSupplementResult{}, fault.NotFound("没有找到对应记录")
	}
	if !authorizeContract(parent, current, access.Manage) {
		return ContractSupplementResult{}, fault.Forbidden("当前授权不能创建补充协议")
	}
	if parent.AuthorityMode != "native" || parent.ValidityState != "active" || (parent.LifecycleState != "registered" && parent.LifecycleState != "performing") {
		return ContractSupplementResult{}, fault.Conflict("主合同必须是有效的本地已签合同")
	}
	if parent.RowVersion != input.ExpectedRowVersion {
		return ContractSupplementResult{}, fault.Conflict("主合同已被修改，请刷新后重试")
	}
	if parent.CurrentRevisionID == nil || *parent.CurrentRevisionID != input.ParentRevisionID {
		return ContractSupplementResult{}, fault.Conflict("请选择主合同当前的定稿版本作为补充协议关联版本")
	}
	if _, err := loadFrozenContractVersion(ctx, tx, accounts.Tenant(current), parentID, input.ParentRevisionID); err != nil {
		return ContractSupplementResult{}, err
	}
	var inReview bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM clm_approval_rounds WHERE tenant_id=$1 AND contract_id=$2 AND state='in_review')`, accounts.Tenant(current), parentID).Scan(&inReview); err != nil {
		return ContractSupplementResult{}, err
	}
	if inReview {
		return ContractSupplementResult{}, fault.Conflict("主合同存在进行中的会签，不能创建补充协议")
	}
	supplementID, err := newContractUUID()
	if err != nil {
		return ContractSupplementResult{}, err
	}
	_, sealedDraft, _, err := sealDraftContentBound(ctx, input.Draft, accounts.Tenant(current), supplementID)
	if err != nil {
		return ContractSupplementResult{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO clm_contracts (tenant_id,contract_id,owner_org_id,authority_mode,contract_number,lifecycle_state,row_version,created_by)
		VALUES ($1,$2,$3,'native',$4,'draft',1,$5)`, accounts.Tenant(current), supplementID, parent.OwnerOrgID,
		optionalTextOrPointer(input.Draft.Contract.Number), current.ID); err != nil {
		return ContractSupplementResult{}, clmUniqueViolation(err, "补充协议合同编号已被使用")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO clm_contract_drafts (tenant_id,contract_id,content,updated_by) VALUES ($1,$2,$3::jsonb,$4)`,
		accounts.Tenant(current), supplementID, string(sealedDraft), current.ID); err != nil {
		return ContractSupplementResult{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO clm_contract_supplements (tenant_id,parent_contract_id,supplement_contract_id,parent_revision_id,relation_type,reason,linked_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, accounts.Tenant(current), parentID, supplementID, input.ParentRevisionID, input.RelationType, input.Reason, current.ID); err != nil {
		return ContractSupplementResult{}, clmUniqueViolation(err, "该补充协议已关联主合同")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO clm_contract_cases (tenant_id,contract_id,case_org_id,case_id,linked_by)
		SELECT tenant_id,$3,case_org_id,case_id,$4 FROM clm_contract_cases WHERE tenant_id=$1 AND contract_id=$2
		ON CONFLICT (tenant_id,contract_id,case_org_id,case_id) DO NOTHING`, accounts.Tenant(current), parentID, supplementID, current.ID); err != nil {
		return ContractSupplementResult{}, err
	}
	if err := insertCLMApprovalEvent(ctx, tx, accounts.Tenant(current), supplementID, 1, clmEventSupplementCreated,
		map[string]any{"contract_id": supplementID, "parent_contract_id": parentID,
			"parent_revision_id": input.ParentRevisionID, "relation_type": input.RelationType}); err != nil {
		return ContractSupplementResult{}, err
	}
	var linkedAt time.Time
	if err := tx.QueryRow(ctx, `SELECT linked_at FROM clm_contract_supplements WHERE tenant_id=$1 AND parent_contract_id=$2 AND supplement_contract_id=$3`, accounts.Tenant(current), parentID, supplementID).Scan(&linkedAt); err != nil {
		return ContractSupplementResult{}, err
	}
	record := clmContractRecord{TenantID: accounts.Tenant(current), ContractID: supplementID, OwnerOrgID: parent.OwnerOrgID,
		AuthorityMode: "native", ContractNumber: optionalTextOrPointer(input.Draft.Contract.Number), LifecycleState: "draft",
		ValidityState: "active", RowVersion: 1, CreatedBy: current.ID, CreatedAt: linkedAt, UpdatedAt: linkedAt}
	name, amount, currency, err := draftContentSummaryFacts(sealedDraft)
	if err != nil {
		return ContractSupplementResult{}, err
	}
	detail := ContractDetail{Summary: clmSummary(record, name, amount, currency), AllowedCommands: clmDraftCommands(record, true), Warnings: []string{}}
	plaintext, err := unsealStoredDraftBound(ctx, sealedDraft, accounts.Tenant(current), supplementID)
	if err != nil {
		return ContractSupplementResult{}, err
	}
	detail.Draft = new(projectDraftForViewer(plaintext, true))
	item := ContractSupplement{ParentContractID: parentID, SupplementContractID: supplementID, ParentRevisionID: input.ParentRevisionID,
		RelationType: input.RelationType, Reason: input.Reason, LinkedBy: current.ID, LinkedAt: linkedAt, ContractState: "draft"}
	result := ContractSupplementResult{Supplement: item, Contract: detail}
	storedResult := result
	storedResult.Contract.Draft = sealedDraftOf(sealedDraft)
	response, err := json.Marshal(storedResult)
	if err != nil {
		return ContractSupplementResult{}, err
	}
	if err := insertCLMWriteReceipt(ctx, tx, accounts.Tenant(current), current.ID, clmRouteCreateSupplement,
		input.IdempotencyKey, digest, parentID, 201, response); err != nil {
		return ContractSupplementResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ContractSupplementResult{}, err
	}
	return result, nil
}
func (s *Store) ListContractSupplements(ctx context.Context, user accounts.User, contractID string) (ContractSupplementList, error) {
	ctx = commandContext(ctx, user)
	id, err := normalizeContractUUID(contractID)
	if err != nil {
		return ContractSupplementList{}, err
	}
	if !s.HasDatabase() {
		return ContractSupplementList{}, fault.New(503, "database_unavailable", "服务数据库不可用")
	}
	current, err := trustedUser(user)
	if err != nil {
		return ContractSupplementList{}, err
	}
	tx, err := s.beginContextTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted, AccessMode: pgx.ReadOnly})
	if err != nil {
		return ContractSupplementList{}, err
	}
	defer rollbackCLM(tx)
	if err := setLocalScope(ctx, tx, userScope(current)); err != nil {
		return ContractSupplementList{}, err
	}
	base, err := loadCLMContract(ctx, tx, accounts.Tenant(current), id)
	if err != nil {
		return ContractSupplementList{}, err
	}
	if !authorizeContract(base, current, access.Read) {
		return ContractSupplementList{}, fault.NotFound("没有找到对应记录")
	}
	result := ContractSupplementList{Items: []ContractSupplement{}}
	rows, err := tx.Query(ctx, `SELECT parent_contract_id,supplement_contract_id,parent_revision_id,relation_type,reason,linked_by,linked_at
		FROM clm_contract_supplements WHERE tenant_id=$1 AND (parent_contract_id=$2 OR supplement_contract_id=$2)
		ORDER BY linked_at DESC,supplement_contract_id`, accounts.Tenant(current), id)
	if err != nil {
		return ContractSupplementList{}, err
	}
	relations := []ContractSupplement{}
	for rows.Next() {
		var item ContractSupplement
		if err := rows.Scan(&item.ParentContractID, &item.SupplementContractID, &item.ParentRevisionID, &item.RelationType, &item.Reason, &item.LinkedBy, &item.LinkedAt); err != nil {
			rows.Close()
			return ContractSupplementList{}, err
		}
		relations = append(relations, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return ContractSupplementList{}, err
	}
	rows.Close()
	for _, item := range relations {
		if item.ParentContractID == id {
			child, err := loadCLMContract(ctx, tx, accounts.Tenant(current), item.SupplementContractID)
			if err != nil {
				return ContractSupplementList{}, err
			}
			if !authorizeContract(child, current, access.Read) {
				continue
			}
			item.ContractState = child.LifecycleState
			signErr := tx.QueryRow(ctx, `SELECT signing_date::text FROM clm_contract_signing_registrations WHERE tenant_id=$1 AND contract_id=$2`, accounts.Tenant(current), child.ContractID).Scan(&item.SigningDate)
			if signErr != nil && !errors.Is(signErr, pgx.ErrNoRows) {
				return ContractSupplementList{}, signErr
			}
			result.Items = append(result.Items, item)
		} else {
			parent, err := loadCLMContract(ctx, tx, accounts.Tenant(current), item.ParentContractID)
			if err != nil {
				return ContractSupplementList{}, err
			}
			if !authorizeContract(parent, current, access.Read) {
				continue
			}
			item.ContractState = base.LifecycleState
			result.Parent = &item
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return ContractSupplementList{}, err
	}
	return result, nil
}
