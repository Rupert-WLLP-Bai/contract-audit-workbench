// File metadata (manifest mirror):
// Purpose: Trusted-admin rule-pack lifecycle mutations: create, edit, validate, approve, publish, disable, rollback and synthetic test. Every transition is CAS-guarded and appends governance history.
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
	"errors"
	"fmt"
	"strings"

	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
	"contractaudit/internal/rulepack"

	"github.com/jackc/pgx/v5"
)

// CreateRulePack stores a new draft version. The manifest tenant must equal the
// trusted admin tenant, and a duplicate version is refused.
func (s *Store) CreateRulePack(user accounts.User, manifest []byte) (RulePackDetail, error) {
	admin, err := trustedAdmin(user)
	if err != nil {
		return RulePackDetail{}, err
	}
	pack, err := parseGovernedManifest(manifest)
	if err != nil {
		return RulePackDetail{}, err
	}
	content := pack.Manifest()
	if content.TenantID != accounts.Tenant(admin) {
		return RulePackDetail{}, fault.Invalid("规则包租户与当前登录租户不一致")
	}
	if !validIdentifier(content.ID) {
		return RulePackDetail{}, fault.Invalid("规则包 ID 不合法")
	}
	if _, err := governanceVersionNumber(content.Version); err != nil {
		return RulePackDetail{}, err
	}
	// The stored snapshot digest is the digest of the exact draft manifest bytes
	// a validation must re-derive. Lifecycle transitions then replace both the
	// stored manifest and its digest together.
	draftSnapshot, err := pack.Snapshot()
	if err != nil {
		return RulePackDetail{}, err
	}
	digest := sha256Bytes(draftSnapshot)
	var detail RulePackDetail
	err = s.updateAdminAs(admin, func(tx pgx.Tx) error {
		if err := lockGovernancePack(context.Background(), tx, accounts.Tenant(admin), content.ID); err != nil {
			return err
		}
		count, err := countGovernanceVersions(context.Background(), tx, accounts.Tenant(admin), content.ID)
		if err != nil {
			return err
		}
		if count >= maxGovernancePackVersions {
			return fault.Invalid(fmt.Sprintf("规则包版本数量超过上限 %d", maxGovernancePackVersions))
		}
		if _, err := loadGovernanceRow(context.Background(), tx, accounts.Tenant(admin), content.ID, content.Version); err == nil {
			return fault.Conflict("该规则包版本已存在")
		} else if !errors.Is(err, errGovernanceVersionMissing) {
			return err
		}
		now := nowUTC()
		if _, err := tx.Exec(context.Background(), `INSERT INTO rule_pack_versions
			(tenant_id, pack_id, version, org_id, status, revision, manifest, content_hash, snapshot_digest,
			 effective_from, effective_until, authority_sources, approval_actor_id, approved_at, published_at, published_by, created_at, updated_at)
			VALUES ($1,$2,$3,$4,$5,1,$6,$7,$8,$9,$10,$11,'','','','',$12,$12)`,
			accounts.Tenant(admin), content.ID, content.Version, admin.OrgID, GovernanceDraft,
			draftSnapshot, pack.Hash(), digest, content.EffectiveFrom, content.EffectiveUntil, authorityList(content), now); err != nil {
			return err
		}
		pointerRevision, err := currentGovernancePointerRevision(context.Background(), tx, accounts.Tenant(admin), content.ID)
		if err != nil {
			return err
		}
		if err := insertGovernanceHistory(context.Background(), tx, RulePackHistoryEntry{
			TenantID: accounts.Tenant(admin), PackID: content.ID, Version: content.Version,
			Action: GovernanceActionCreate, ActorID: admin.ID, ContentHash: pack.Hash(),
			PointerRevision: pointerRevision, CreatedAt: now,
		}); err != nil {
			return err
		}
		created, err := loadGovernanceRow(context.Background(), tx, accounts.Tenant(admin), content.ID, content.Version)
		if err != nil {
			return err
		}
		detail = RulePackDetail{Pack: created.summary(), Manifest: append([]byte(nil), created.Version.Manifest...)}
		return nil
	})
	if err != nil {
		return RulePackDetail{}, err
	}
	return detail, nil
}

// EditRulePackVersion replaces draft content. Any edit resets validation and
// approval, because the new content hash differs from the attested hash.
func (s *Store) EditRulePackVersion(user accounts.User, input GovernanceInput) (RulePackDetail, error) {
	admin, err := trustedAdmin(user)
	if err != nil {
		return RulePackDetail{}, err
	}
	pack, err := parseGovernedManifest(input.Manifest)
	if err != nil {
		return RulePackDetail{}, err
	}
	content := pack.Manifest()
	if content.TenantID != accounts.Tenant(admin) {
		return RulePackDetail{}, fault.Invalid("规则包租户与当前登录租户不一致")
	}
	if !validIdentifier(content.ID) || content.ID != input.PackID {
		return RulePackDetail{}, fault.Invalid("规则包 ID 与请求路径不一致")
	}
	if content.Version != input.Version {
		return RulePackDetail{}, fault.Invalid("规则包版本与请求路径不一致")
	}
	if _, err := governanceVersionNumber(content.Version); err != nil {
		return RulePackDetail{}, err
	}
	draftSnapshot, err := pack.Snapshot()
	if err != nil {
		return RulePackDetail{}, err
	}
	digest := sha256Bytes(draftSnapshot)
	var detail RulePackDetail
	err = s.updateAdminAs(admin, func(tx pgx.Tx) error {
		if err := lockGovernancePack(context.Background(), tx, accounts.Tenant(admin), content.ID); err != nil {
			return err
		}
		row, err := loadGovernanceRow(context.Background(), tx, accounts.Tenant(admin), content.ID, content.Version)
		if err != nil {
			if errors.Is(err, errGovernanceVersionMissing) {
				return fault.NotFound("没有找到对应规则包版本")
			}
			return err
		}
		if row.Version.Status != GovernanceDraft {
			return fault.Conflict("只有 draft 状态的规则包版本可以编辑内容")
		}
		if row.Version.Revision != input.ExpectedRevision {
			return fault.Conflict("规则包版本已被其他操作修改，请刷新后重试")
		}
		now := nowUTC()
		if _, err := tx.Exec(context.Background(), `UPDATE rule_pack_versions SET manifest=$1, content_hash=$2, snapshot_digest=$3,
			effective_from=$4, effective_until=$5, authority_sources=$6, approval_actor_id='', approved_at='', revision=revision+1, updated_at=$7
			WHERE tenant_id=$8 AND pack_id=$9 AND version=$10 AND revision=$11`,
			draftSnapshot, pack.Hash(), digest, content.EffectiveFrom, content.EffectiveUntil, authorityList(content), now,
			accounts.Tenant(admin), content.ID, content.Version, input.ExpectedRevision); err != nil {
			return err
		}
		pointerRevision, err := currentGovernancePointerRevision(context.Background(), tx, accounts.Tenant(admin), content.ID)
		if err != nil {
			return err
		}
		if err := insertGovernanceHistory(context.Background(), tx, RulePackHistoryEntry{
			TenantID: accounts.Tenant(admin), PackID: content.ID, Version: content.Version,
			Action: GovernanceActionEdit, ActorID: admin.ID, ContentHash: pack.Hash(),
			PointerRevision: pointerRevision, CreatedAt: now,
		}); err != nil {
			return err
		}
		updated, err := loadGovernanceRow(context.Background(), tx, accounts.Tenant(admin), content.ID, content.Version)
		if err != nil {
			return err
		}
		detail = RulePackDetail{Pack: updated.summary(), Manifest: append([]byte(nil), updated.Version.Manifest...)}
		return nil
	})
	if err != nil {
		return RulePackDetail{}, err
	}
	return detail, nil
}

// ValidateRulePackVersion records the deterministic verifier record bound to the
// current content hash.
func (s *Store) ValidateRulePackVersion(user accounts.User, input GovernanceInput) (RulePackDetail, error) {
	admin, err := trustedAdmin(user)
	if err != nil {
		return RulePackDetail{}, err
	}
	var detail RulePackDetail
	err = s.updateAdminAs(admin, func(tx pgx.Tx) error {
		if err := lockGovernancePack(context.Background(), tx, accounts.Tenant(admin), input.PackID); err != nil {
			return err
		}
		row, err := loadGovernanceRow(context.Background(), tx, accounts.Tenant(admin), input.PackID, input.Version)
		if err != nil {
			if errors.Is(err, errGovernanceVersionMissing) {
				return fault.NotFound("没有找到对应规则包版本")
			}
			return err
		}
		if row.Version.Status != GovernanceDraft {
			return fault.Conflict("只有 draft 状态的规则包版本可以校验")
		}
		if row.Version.Revision != input.ExpectedRevision {
			return fault.Conflict("规则包版本已被其他操作修改，请刷新后重试")
		}
		// Re-parse the stored bytes so a corrupted row can never be validated.
		pack, err := rulepack.Parse(row.Version.Manifest)
		if err != nil {
			return fault.Conflict("规则包内容已损坏，不能校验")
		}
		if err := validatePackLegalSources(context.Background(), tx, accounts.Tenant(admin), row, pack); err != nil {
			return err
		}
		validated, err := pack.Validate()
		if err != nil {
			return fault.Conflict("规则包校验失败")
		}
		if validated.Hash() != row.Version.ContentHash {
			return fault.Conflict("规则包内容摘要与记录不一致，不能校验")
		}
		// The stored digest is the draft snapshot digest; the validated snapshot
		// legitimately adds the verifier record. Both must parse to the same
		// content hash, which is what binds the lifecycle to the content.
		draftSnapshot, err := pack.Snapshot()
		if err != nil {
			return err
		}
		if sha256Bytes(draftSnapshot) != row.Version.SnapshotDigest {
			return fault.Conflict("保存的规则包摘要与记录不一致，无法校验")
		}
		if pack.Manifest().FixtureSuite != nil {
			suite, err := rulepack.RunFixtureSuite(context.Background(), pack)
			if err != nil {
				return fault.Conflict("规则包样本套件无法执行：" + err.Error())
			}
			if !suite.Passed {
				for _, sample := range suite.Cases {
					if !sample.Passed {
						return fault.Conflict("规则包样本套件未通过：" + sample.ID + "：" + strings.Join(sample.Failures, "; "))
					}
				}
				return fault.Conflict("规则包样本套件未通过")
			}
		}
		snapshot, err := validated.Snapshot()
		if err != nil {
			return err
		}
		now := nowUTC()
		if _, err := tx.Exec(context.Background(), `UPDATE rule_pack_versions SET status=$1, manifest=$2, snapshot_digest=$3, revision=revision+1, updated_at=$4
			WHERE tenant_id=$5 AND pack_id=$6 AND version=$7 AND revision=$8`,
			GovernanceValidated, snapshot, sha256Bytes(snapshot), now,
			accounts.Tenant(admin), input.PackID, input.Version, input.ExpectedRevision); err != nil {
			return err
		}
		pointerRevision, err := currentGovernancePointerRevision(context.Background(), tx, accounts.Tenant(admin), input.PackID)
		if err != nil {
			return err
		}
		if err := insertGovernanceHistory(context.Background(), tx, RulePackHistoryEntry{
			TenantID: accounts.Tenant(admin), PackID: input.PackID, Version: input.Version,
			Action: GovernanceActionValidate, ActorID: admin.ID, ContentHash: row.Version.ContentHash,
			PointerRevision: pointerRevision, CreatedAt: now,
		}); err != nil {
			return err
		}
		updated, err := loadGovernanceRow(context.Background(), tx, accounts.Tenant(admin), input.PackID, input.Version)
		if err != nil {
			return err
		}
		detail = RulePackDetail{Pack: updated.summary(), Manifest: append([]byte(nil), updated.Version.Manifest...)}
		return nil
	})
	if err != nil {
		return RulePackDetail{}, err
	}
	return detail, nil
}

// ApproveRulePackVersion binds the trusted admin identity to the exact content
// hash. A content edit invalidates this approval because the hash changes.
func (s *Store) ApproveRulePackVersion(user accounts.User, input GovernanceInput) (RulePackDetail, error) {
	admin, err := trustedAdmin(user)
	if err != nil {
		return RulePackDetail{}, err
	}
	var detail RulePackDetail
	err = s.updateAdminAs(admin, func(tx pgx.Tx) error {
		if err := lockGovernancePack(context.Background(), tx, accounts.Tenant(admin), input.PackID); err != nil {
			return err
		}
		row, err := loadGovernanceRow(context.Background(), tx, accounts.Tenant(admin), input.PackID, input.Version)
		if err != nil {
			if errors.Is(err, errGovernanceVersionMissing) {
				return fault.NotFound("没有找到对应规则包版本")
			}
			return err
		}
		if row.Version.Status != GovernanceValidated {
			return fault.Conflict("只有 validated 状态的规则包版本可以批准")
		}
		if row.Version.Revision != input.ExpectedRevision {
			return fault.Conflict("规则包版本已被其他操作修改，请刷新后重试")
		}
		if input.ExpectedContentHash != row.Version.ContentHash {
			return fault.Conflict("规则包内容已变化，原批准失效，请重新校验后再批准")
		}
		pack, err := rulepack.Parse(row.Version.Manifest)
		if err != nil {
			return fault.Conflict("规则包内容已损坏，不能批准")
		}
		approved, err := pack.Approve(admin.ID, row.Version.ContentHash)
		if err != nil {
			return fault.Conflict("规则包批准失败")
		}
		snapshot, err := approved.Snapshot()
		if err != nil {
			return err
		}
		now := nowUTC()
		if _, err := tx.Exec(context.Background(), `UPDATE rule_pack_versions SET status=$1, manifest=$2, snapshot_digest=$3, approval_actor_id=$4, approved_at=$5, revision=revision+1, updated_at=$6
			WHERE tenant_id=$7 AND pack_id=$8 AND version=$9 AND revision=$10`,
			GovernanceApproved, snapshot, sha256Bytes(snapshot), admin.ID, now, now,
			accounts.Tenant(admin), input.PackID, input.Version, input.ExpectedRevision); err != nil {
			return err
		}
		pointerRevision, err := currentGovernancePointerRevision(context.Background(), tx, accounts.Tenant(admin), input.PackID)
		if err != nil {
			return err
		}
		if err := insertGovernanceHistory(context.Background(), tx, RulePackHistoryEntry{
			TenantID: accounts.Tenant(admin), PackID: input.PackID, Version: input.Version,
			Action: GovernanceActionApprove, ActorID: admin.ID, ContentHash: row.Version.ContentHash,
			PointerRevision: pointerRevision, CreatedAt: now,
		}); err != nil {
			return err
		}
		updated, err := loadGovernanceRow(context.Background(), tx, accounts.Tenant(admin), input.PackID, input.Version)
		if err != nil {
			return err
		}
		detail = RulePackDetail{Pack: updated.summary(), Manifest: append([]byte(nil), updated.Version.Manifest...)}
		return nil
	})
	if err != nil {
		return RulePackDetail{}, err
	}
	return detail, nil
}

// PublishRulePackVersion makes an approved version immutable and moves the
// per-pack active pointer. The pointer CAS and pack revision CAS both apply.
func (s *Store) PublishRulePackVersion(user accounts.User, input GovernanceInput) (RulePackDetail, error) {
	admin, err := trustedAdmin(user)
	if err != nil {
		return RulePackDetail{}, err
	}
	return s.governanceIdempotentReplay(admin, input, map[string]any{"action": "publish", "pack": input.PackID, "version": input.Version, "expected_revision": input.ExpectedRevision, "expected_pointer_revision": input.ExpectedPointerRevision}, func(tx pgx.Tx) (RulePackDetail, error) {
		row, err := loadGovernanceRow(context.Background(), tx, accounts.Tenant(admin), input.PackID, input.Version)
		if err != nil {
			if errors.Is(err, errGovernanceVersionMissing) {
				return RulePackDetail{}, fault.NotFound("没有找到对应规则包版本")
			}
			return RulePackDetail{}, err
		}
		if row.Version.Status != GovernanceApproved {
			return RulePackDetail{}, fault.Conflict("只有 approved 状态的规则包版本可以发布")
		}
		if row.Version.Revision != input.ExpectedRevision {
			return RulePackDetail{}, fault.Conflict("规则包版本已被其他操作修改，请刷新后重试")
		}
		currentPointer, err := currentGovernancePointerRevision(context.Background(), tx, accounts.Tenant(admin), input.PackID)
		if err != nil {
			return RulePackDetail{}, err
		}
		if currentPointer != input.ExpectedPointerRevision {
			return RulePackDetail{}, fault.Conflict("规则包启用指针已被其他操作修改，请刷新后重试")
		}
		// Version rollback guard: the published version must be the greatest
		// persisted version of this pack unless it is already the active one.
		if row.PointerVersion != "" && row.PointerVersion != input.Version {
			pointerNumber, err := governanceVersionNumber(row.PointerVersion)
			if err != nil {
				return RulePackDetail{}, err
			}
			targetNumber, err := governanceVersionNumber(input.Version)
			if err != nil {
				return RulePackDetail{}, err
			}
			if targetNumber < pointerNumber {
				return RulePackDetail{}, fault.Conflict("不能通过发布操作回退到旧版本，请使用回滚操作")
			}
		}
		pack, err := rulepack.Parse(row.Version.Manifest)
		if err != nil {
			return RulePackDetail{}, fault.Conflict("规则包内容已损坏，不能发布")
		}
		if err := validatePackLegalSources(context.Background(), tx, accounts.Tenant(admin), row, pack); err != nil {
			return RulePackDetail{}, err
		}
		published, err := pack.Publish()
		if err != nil {
			return RulePackDetail{}, fault.Conflict("规则包发布失败")
		}
		snapshot, err := published.Snapshot()
		if err != nil {
			return RulePackDetail{}, err
		}
		now := nowUTC()
		if _, err := tx.Exec(context.Background(), `UPDATE rule_pack_versions SET status=$1, manifest=$2, snapshot_digest=$3, published_at=$4, published_by=$5, revision=revision+1, updated_at=$4
			WHERE tenant_id=$6 AND pack_id=$7 AND version=$8 AND revision=$9`,
			GovernancePublished, snapshot, sha256Bytes(snapshot), now, admin.ID,
			accounts.Tenant(admin), input.PackID, input.Version, input.ExpectedRevision); err != nil {
			return RulePackDetail{}, err
		}
		pointerRevision := currentPointer + 1
		transition, err := moveRulePackPointer(context.Background(), tx, accounts.Tenant(admin), input.PackID, input.Version, true, pointerRevision, now, admin.ID, currentPointer, false)
		if err != nil {
			return RulePackDetail{}, err
		}
		historyEntry := RulePackHistoryEntry{
			TenantID: accounts.Tenant(admin), PackID: input.PackID, Version: input.Version,
			Action: GovernanceActionPublish, ActorID: admin.ID, ContentHash: row.Version.ContentHash,
			PointerRevision: pointerRevision, CreatedAt: now,
		}
		historyEntry.recordPointerTransition(transition)
		if err := insertGovernanceHistory(context.Background(), tx, historyEntry); err != nil {
			return RulePackDetail{}, err
		}
		updated, err := loadGovernanceRow(context.Background(), tx, accounts.Tenant(admin), input.PackID, input.Version)
		if err != nil {
			return RulePackDetail{}, err
		}
		return RulePackDetail{Pack: updated.summary(), Manifest: append([]byte(nil), updated.Version.Manifest...)}, nil
	})
}

// DisableRulePackVersion clears the active pointer without deleting the
// published version or changing its bytes.
func (s *Store) DisableRulePackVersion(user accounts.User, input GovernanceInput) (RulePackDetail, error) {
	admin, err := trustedAdmin(user)
	if err != nil {
		return RulePackDetail{}, err
	}
	var detail RulePackDetail
	err = s.updateAdminAs(admin, func(tx pgx.Tx) error {
		if err := lockGovernancePack(context.Background(), tx, accounts.Tenant(admin), input.PackID); err != nil {
			return err
		}
		row, err := loadGovernanceRow(context.Background(), tx, accounts.Tenant(admin), input.PackID, input.Version)
		if err != nil {
			if errors.Is(err, errGovernanceVersionMissing) {
				return fault.NotFound("没有找到对应规则包版本")
			}
			return err
		}
		if row.Version.Status != GovernancePublished {
			return fault.Conflict("只有 published 状态的规则包版本可以停用")
		}
		if row.Version.Revision != input.ExpectedRevision {
			return fault.Conflict("规则包版本已被其他操作修改，请刷新后重试")
		}
		// Only the currently active version may be disabled: disabling an older
		// published version must never clear the pointer of the live one.
		if !row.pointerExists || !row.pointerActive || row.PointerVersion != input.Version {
			return fault.Conflict("该规则包版本不是当前启用版本，不能停用")
		}
		currentPointer, err := currentGovernancePointerRevision(context.Background(), tx, accounts.Tenant(admin), input.PackID)
		if err != nil {
			return err
		}
		if currentPointer != input.ExpectedPointerRevision {
			return fault.Conflict("规则包启用指针已被其他操作修改，请刷新后重试")
		}
		now := nowUTC()
		pointerRevision := currentPointer + 1
		// Tombstone, never delete: the revision keeps increasing so a stale CAS
		// captured before this disable can never match again.
		transition, err := moveRulePackPointer(context.Background(), tx, accounts.Tenant(admin), input.PackID, input.Version, false, pointerRevision, now, admin.ID, currentPointer, true)
		if err != nil {
			return err
		}
		historyEntry := RulePackHistoryEntry{
			TenantID: accounts.Tenant(admin), PackID: input.PackID, Version: input.Version,
			Action: GovernanceActionDisable, ActorID: admin.ID, ContentHash: row.Version.ContentHash,
			PointerRevision: pointerRevision, CreatedAt: now,
		}
		historyEntry.recordPointerTransition(transition)
		if err := insertGovernanceHistory(context.Background(), tx, historyEntry); err != nil {
			return err
		}
		updated, err := loadGovernanceRow(context.Background(), tx, accounts.Tenant(admin), input.PackID, input.Version)
		if err != nil {
			return err
		}
		detail = RulePackDetail{Pack: updated.summary(), Manifest: append([]byte(nil), updated.Version.Manifest...)}
		return nil
	})
	if err != nil {
		return RulePackDetail{}, err
	}
	return detail, nil
}

// RollbackRulePackVersion moves the pointer to an exact already published
// version. Published bytes and history are never edited.
func (s *Store) RollbackRulePackVersion(user accounts.User, input GovernanceInput) (RulePackDetail, error) {
	admin, err := trustedAdmin(user)
	if err != nil {
		return RulePackDetail{}, err
	}
	return s.governanceIdempotentReplay(admin, input, map[string]any{"action": "rollback", "pack": input.PackID, "version": input.Version, "expected_pointer_revision": input.ExpectedPointerRevision}, func(tx pgx.Tx) (RulePackDetail, error) {
		row, err := loadGovernanceRow(context.Background(), tx, accounts.Tenant(admin), input.PackID, input.Version)
		if err != nil {
			if errors.Is(err, errGovernanceVersionMissing) {
				return RulePackDetail{}, fault.NotFound("没有找到对应规则包版本")
			}
			return RulePackDetail{}, err
		}
		if row.Version.Status != GovernancePublished {
			return RulePackDetail{}, fault.Conflict("只能回滚到已发布的规则包版本")
		}
		if row.pointerExists && row.pointerActive && row.PointerVersion == input.Version {
			return RulePackDetail{}, fault.Conflict("该规则包版本已是当前启用版本")
		}
		currentPointer, err := currentGovernancePointerRevision(context.Background(), tx, accounts.Tenant(admin), input.PackID)
		if err != nil {
			return RulePackDetail{}, err
		}
		if currentPointer != input.ExpectedPointerRevision {
			return RulePackDetail{}, fault.Conflict("规则包启用指针已被其他操作修改，请刷新后重试")
		}
		now := nowUTC()
		pointerRevision := currentPointer + 1
		transition, err := moveRulePackPointer(context.Background(), tx, accounts.Tenant(admin), input.PackID, input.Version, true, pointerRevision, now, admin.ID, currentPointer, false)
		if err != nil {
			return RulePackDetail{}, err
		}
		historyEntry := RulePackHistoryEntry{
			TenantID: accounts.Tenant(admin), PackID: input.PackID, Version: input.Version,
			Action: GovernanceActionRollback, ActorID: admin.ID, ContentHash: row.Version.ContentHash,
			PointerRevision: pointerRevision, CreatedAt: now,
		}
		historyEntry.recordPointerTransition(transition)
		if err := insertGovernanceHistory(context.Background(), tx, historyEntry); err != nil {
			return RulePackDetail{}, err
		}
		updated, err := loadGovernanceRow(context.Background(), tx, accounts.Tenant(admin), input.PackID, input.Version)
		if err != nil {
			return RulePackDetail{}, err
		}
		return RulePackDetail{Pack: updated.summary(), Manifest: append([]byte(nil), updated.Version.Manifest...)}, nil
	})
}

// TestRulePackVersion executes one bounded synthetic sample against a temporary
// in-memory published copy of the exact requested revision. No persisted
// lifecycle transition happens and no case or document is read.
func (s *Store) TestRulePackVersion(user accounts.User, input RulePackTestInput) (RulePackTestResult, error) {
	admin, err := trustedAdmin(user)
	if err != nil {
		return RulePackTestResult{}, err
	}
	if err := validateRulePackTestInput(input); err != nil {
		return RulePackTestResult{}, fault.Invalid(err.Error())
	}
	var result RulePackTestResult
	err = s.updateAdminAs(admin, func(tx pgx.Tx) error {
		row, err := loadGovernanceRow(context.Background(), tx, accounts.Tenant(admin), input.PackID, input.Version)
		if err != nil {
			if errors.Is(err, errGovernanceVersionMissing) {
				return fault.NotFound("没有找到对应规则包版本")
			}
			return err
		}
		if row.Version.Revision != input.ExpectedRevision {
			return fault.Conflict("规则包版本已被其他操作修改，请刷新后重试")
		}
		// Editing, testing, then approving is the intended workflow, so a draft,
		// validated or approved version can be tested. The lifecycle transitions
		// needed to execute are applied to a temporary in-memory copy under a
		// test-only actor; nothing is persisted and no real approval is implied.
		pack, err := rulepack.Parse(row.Version.Manifest)
		if err != nil {
			return fault.Conflict("规则包内容已损坏，不能试算")
		}
		if row.Version.Status == GovernanceDraft {
			if pack, err = pack.Validate(); err != nil {
				return fault.Conflict("规则包内容不能通过校验，无法试算")
			}
		}
		if pack.Manifest().Lifecycle.State == rulepack.StateValidated {
			if pack, err = pack.Approve("rulepack-sample-test", pack.Hash()); err != nil {
				return fault.Conflict("规则包试算副本创建失败")
			}
		}
		if pack.Manifest().Lifecycle.State != rulepack.StatePublished {
			if pack, err = pack.Publish(); err != nil {
				return fault.Conflict("规则包试算副本创建失败")
			}
		}
		request, err := buildRulePackTestRequest(accounts.Tenant(admin), input)
		if err != nil {
			return err
		}
		report, err := pack.Execute(context.Background(), request)
		if err != nil {
			return fault.Invalid("规则包试算失败：" + err.Error())
		}
		pointerRevision, err := currentGovernancePointerRevision(context.Background(), tx, accounts.Tenant(admin), input.PackID)
		if err != nil {
			return err
		}
		if err := insertGovernanceHistory(context.Background(), tx, RulePackHistoryEntry{
			TenantID: accounts.Tenant(admin), PackID: input.PackID, Version: input.Version,
			Action: GovernanceActionTest, ActorID: admin.ID, ContentHash: row.Version.ContentHash,
			PointerRevision: pointerRevision, CreatedAt: nowUTC(),
		}); err != nil {
			return err
		}
		result = RulePackTestResult{Revision: row.Version.Revision, ContentHash: row.Version.ContentHash, Report: report}
		return nil
	})
	if err != nil {
		return RulePackTestResult{}, err
	}
	return result, nil
}
