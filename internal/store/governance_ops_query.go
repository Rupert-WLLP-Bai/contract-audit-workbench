// File metadata (manifest mirror):
// Purpose: Rule-pack read operations: tenant version list, exact version get, append-only history and single active published pack selection for an acceptance time.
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
	"sort"
	"strings"
	"time"

	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
	"contractaudit/internal/rulepack"

	"github.com/jackc/pgx/v5"
)

// ListRulePackVersions returns the tenant's persisted versions with pointer state.
func (s *Store) ListRulePackVersions(user accounts.User) (RulePackList, error) {
	admin, err := trustedAdmin(user)
	if err != nil {
		return RulePackList{}, err
	}
	var list RulePackList
	err = s.updateAdminAs(admin, func(tx pgx.Tx) error {
		rows, err := tx.Query(context.Background(), `SELECT v.tenant_id, v.pack_id, v.version, v.org_id, v.status, v.revision, v.manifest,
			v.content_hash, v.snapshot_digest, v.effective_from, v.effective_until, v.authority_sources,
			COALESCE(p.version,''), COALESCE(p.active,false), COALESCE(p.pointer_revision,0)
			FROM rule_pack_versions v
			LEFT JOIN rule_pack_pointers p ON p.tenant_id=v.tenant_id AND p.pack_id=v.pack_id
			WHERE v.tenant_id=$1 ORDER BY v.pack_id, v.version`, accounts.Tenant(admin))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			row := governanceRow{}
			var authority []string
			if err := rows.Scan(&row.Version.TenantID, &row.Version.ID, &row.Version.Version, &row.Version.OrgID,
				&row.Version.Status, &row.Version.Revision, &row.Version.Manifest, &row.Version.ContentHash,
				&row.Version.SnapshotDigest, &row.Version.EffectiveFrom, &row.Version.EffectiveUntil, &authority,
				&row.PointerVersion, &row.pointerActive, &row.PointerRevision); err != nil {
				return err
			}
			row.Version.AuthoritySources = authority
			row.pointerExists = row.PointerVersion != ""
			// is_active must reflect the pointer's active flag, so a disabled
			// tombstone is never reported active in the list while Get and
			// acceptance correctly treat it as inactive.
			row.Active = row.pointerExists && row.pointerActive && row.PointerVersion == row.Version.Version && row.Version.Status == GovernancePublished
			list.Items = append(list.Items, row.summary())
		}
		return rows.Err()
	})
	if err != nil {
		return RulePackList{}, err
	}
	if len(list.Items) > maxGovernancePackVersions {
		return RulePackList{}, fault.Invalid(fmt.Sprintf("规则包版本数量超过上限 %d", maxGovernancePackVersions))
	}
	sortSummaries(list.Items)
	if list.Items == nil {
		list.Items = []RulePackSummary{}
	}
	return list, nil
}

// GetRulePackVersion returns one exact persisted version and manifest.
func (s *Store) GetRulePackVersion(user accounts.User, packID, version string) (RulePackDetail, error) {
	admin, err := trustedAdmin(user)
	if err != nil {
		return RulePackDetail{}, err
	}
	var detail RulePackDetail
	err = s.updateAdminAs(admin, func(tx pgx.Tx) error {
		row, err := loadGovernanceRow(context.Background(), tx, accounts.Tenant(admin), packID, version)
		if err != nil {
			if errors.Is(err, errGovernanceVersionMissing) {
				return fault.NotFound("没有找到对应规则包版本")
			}
			return err
		}
		detail = RulePackDetail{Pack: row.summary(), Manifest: append([]byte(nil), row.Version.Manifest...)}
		return nil
	})
	if err != nil {
		return RulePackDetail{}, err
	}
	return detail, nil
}

// RulePackHistory returns the bounded append-only governance history.
func (s *Store) RulePackHistory(user accounts.User, packID string) (RulePackHistory, error) {
	admin, err := trustedAdmin(user)
	if err != nil {
		return RulePackHistory{}, err
	}
	var history RulePackHistory
	err = s.updateAdminAs(admin, func(tx pgx.Tx) error {
		rows, err := tx.Query(context.Background(), `SELECT seq, tenant_id, pack_id, version, action, actor_id, content_hash, pointer_revision, created_at,
			previous_version, previous_active, resulting_version, resulting_active
			FROM rule_pack_history WHERE tenant_id=$1 AND pack_id=$2 ORDER BY seq DESC LIMIT $3`,
			accounts.Tenant(admin), packID, maxGovernanceHistoryEntries)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var entry RulePackHistoryEntry
			if err := rows.Scan(&entry.Sequence, &entry.TenantID, &entry.PackID, &entry.Version, &entry.Action,
				&entry.ActorID, &entry.ContentHash, &entry.PointerRevision, &entry.CreatedAt,
				&entry.PreviousVersion, &entry.PreviousActive, &entry.ResultingVersion, &entry.ResultingActive); err != nil {
				return err
			}
			history.Items = append(history.Items, entry)
		}
		return rows.Err()
	})
	if err != nil {
		return RulePackHistory{}, err
	}
	if history.Items == nil {
		history.Items = []RulePackHistoryEntry{}
	}
	sort.Slice(history.Items, func(i, j int) bool { return history.Items[i].Sequence < history.Items[j].Sequence })
	return history, nil
}

// selectActiveRulePackTx resolves the single effective active published pack
// inside the caller's transaction. The acceptance writer uses it so the pack it
// freezes is read under the same transaction and locks as the run/attempt write.
func selectActiveRulePackTx(ctx context.Context, tx pgx.Tx, tenantID, businessLine, scenario, contractType string, acceptanceTime time.Time) (*ActiveRulePack, error) {
	rows, err := tx.Query(ctx, `SELECT p.pack_id, p.version, p.pointer_revision, v.manifest, v.content_hash, v.snapshot_digest
		FROM rule_pack_pointers p
		JOIN rule_pack_versions v ON v.tenant_id=p.tenant_id AND v.pack_id=p.pack_id AND v.version=p.version
		WHERE p.tenant_id=$1 AND v.status=$2 AND p.active
			AND (convert_from(v.manifest,'UTF8')::jsonb->>'effective_from')::timestamptz <= $3::timestamptz
			AND $3::timestamptz < (convert_from(v.manifest,'UTF8')::jsonb->>'effective_until')::timestamptz
		ORDER BY p.pack_id`, tenantID, GovernancePublished, acceptanceTime)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var candidates []ActiveRulePack
	for rows.Next() {
		var candidate ActiveRulePack
		var manifest []byte
		var storedContentHash, storedSnapshotDigest string
		if err := rows.Scan(&candidate.PackID, &candidate.Version, &candidate.PointerRevision, &manifest, &storedContentHash, &storedSnapshotDigest); err != nil {
			return nil, err
		}
		candidate.Snapshot = append([]byte(nil), manifest...)
		pack, err := rulepack.Parse(candidate.Snapshot)
		if err != nil {
			return nil, fault.Conflict("已发布规则包内容损坏，不能用于审查")
		}
		content := pack.Manifest()
		if content.ID != candidate.PackID || content.Version != candidate.Version || content.TenantID != tenantID {
			return nil, fault.Conflict("已发布规则包身份与记录不一致，不能用于审查")
		}
		if content.Lifecycle.State != rulepack.StatePublished {
			continue
		}
		if pack.Hash() != storedContentHash || sha256Bytes(candidate.Snapshot) != storedSnapshotDigest {
			return nil, fault.Conflict("已发布规则包内容摘要与记录不一致，不能用于审查")
		}
		from, err := time.Parse(time.RFC3339Nano, content.EffectiveFrom)
		if err != nil {
			return nil, fault.Conflict("已发布规则包生效时间不合法")
		}
		until, err := time.Parse(time.RFC3339Nano, content.EffectiveUntil)
		if err != nil {
			return nil, fault.Conflict("已发布规则包失效时间不合法")
		}
		if acceptanceTime.Before(from.UTC()) || !acceptanceTime.Before(until.UTC()) {
			continue
		}
		matched := false
		for _, rule := range content.Rules {
			if rule.BusinessScope.BusinessLine == businessLine && rule.BusinessScope.Scenario == scenario && rule.BusinessScope.ContractType == contractType {
				matched = true
				break
			}
		}
		if matched {
			candidate.ContentHash = storedContentHash
			candidate.SnapshotDigest = storedSnapshotDigest
			candidate.CompilerMarker = governedCompilerMarker
			candidates = append(candidates, candidate)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	if len(candidates) > 1 {
		return nil, fault.Conflict("存在多个适用的已发布规则包，请先停用多余的启用指针")
	}
	return &candidates[0], nil
}

// SelectActiveRulePack resolves the single effective active published pack for
// one trusted case scope and acceptance time. No match is not an error: the
// caller keeps the synthetic baseline adapter. Multiple matches fail closed.
func (s *Store) SelectActiveRulePack(ctx context.Context, tenantID, businessLine, scenario, contractType, at string) (*ActiveRulePack, error) {
	if ctx == nil {
		return nil, errors.New("nil context")
	}
	if !validIdentifier(businessLine) || !validIdentifier(scenario) || !validIdentifier(contractType) || at == "" {
		return nil, fault.Invalid("案件业务范围不完整，不能选择规则包")
	}
	acceptanceTime, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(at))
	if err != nil {
		return nil, fault.Invalid("受理时间格式不正确，不能选择规则包")
	}
	acceptanceTime = acceptanceTime.UTC()
	var candidates []ActiveRulePack
	err = s.updateAdminAs(accounts.User{ID: "system", Role: "admin", TenantID: tenantID}, func(tx pgx.Tx) error {
		// The SQL window filter is only a coarse prefilter: PostgreSQL compares the
		// timestamptz form, which is correct for any zone or fractional-second
		// spelling. The authoritative comparison is the typed one below.
		rows, err := tx.Query(ctx, `SELECT p.pack_id, p.version, p.pointer_revision, v.manifest, v.content_hash, v.snapshot_digest
			FROM rule_pack_pointers p
			JOIN rule_pack_versions v ON v.tenant_id=p.tenant_id AND v.pack_id=p.pack_id AND v.version=p.version
			WHERE p.tenant_id=$1 AND v.status=$2 AND p.active
				AND (convert_from(v.manifest,'UTF8')::jsonb->>'effective_from')::timestamptz <= $3::timestamptz
				AND $3::timestamptz < (convert_from(v.manifest,'UTF8')::jsonb->>'effective_until')::timestamptz
			ORDER BY p.pack_id`, tenantID, GovernancePublished, acceptanceTime)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var candidate ActiveRulePack
			var manifest []byte
			var storedContentHash, storedSnapshotDigest string
			if err := rows.Scan(&candidate.PackID, &candidate.Version, &candidate.PointerRevision, &manifest, &storedContentHash, &storedSnapshotDigest); err != nil {
				return err
			}
			candidate.Snapshot = append([]byte(nil), manifest...)
			pack, err := rulepack.Parse(candidate.Snapshot)
			if err != nil {
				return fault.Conflict("已发布规则包内容损坏，不能用于审查")
			}
			content := pack.Manifest()
			if content.ID != candidate.PackID || content.Version != candidate.Version || content.TenantID != tenantID {
				return fault.Conflict("已发布规则包身份与记录不一致，不能用于审查")
			}
			if content.Lifecycle.State != rulepack.StatePublished {
				continue
			}
			// The stored identity must match the stored bytes exactly. A mismatch is
			// a corrupted row and is refused, never silently rewritten into a new
			// identity.
			actualDigest := sha256Bytes(candidate.Snapshot)
			if pack.Hash() != storedContentHash || actualDigest != storedSnapshotDigest {
				return fault.Conflict("已发布规则包内容摘要与记录不一致，不能用于审查")
			}
			candidate.ContentHash = storedContentHash
			candidate.SnapshotDigest = storedSnapshotDigest
			// Typed effective-window comparison so a non-UTC or fractional-second
			// policy is accepted exactly as written.
			from, err := time.Parse(time.RFC3339Nano, content.EffectiveFrom)
			if err != nil {
				return fault.Conflict("已发布规则包生效时间不合法")
			}
			until, err := time.Parse(time.RFC3339Nano, content.EffectiveUntil)
			if err != nil {
				return fault.Conflict("已发布规则包失效时间不合法")
			}
			if acceptanceTime.Before(from.UTC()) || !acceptanceTime.Before(until.UTC()) {
				continue
			}
			matched := false
			for _, rule := range content.Rules {
				if rule.BusinessScope.BusinessLine == businessLine && rule.BusinessScope.Scenario == scenario && rule.BusinessScope.ContractType == contractType {
					matched = true
					break
				}
			}
			if matched {
				candidate.CompilerMarker = governedCompilerMarker
				candidates = append(candidates, candidate)
			}
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	if len(candidates) > 1 {
		return nil, fault.Conflict("存在多个适用的已发布规则包，请先停用多余的启用指针")
	}
	return &candidates[0], nil
}
