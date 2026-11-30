// File metadata (manifest mirror):
// Purpose: Registers cases and manages members: creates cases, reads model projections, and adds or updates members.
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
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
)

func (s *Store) CreateCase(user accounts.User, title, contractType string) (string, error) {
	if s.ReadOnly() {
		return "", fault.New(503, "read_only", "只读模式下不能创建案件")
	}
	current, err := trustedUser(user)
	if err != nil {
		return "", err
	}
	if !accounts.CanCreate(current.Role) {
		return "", fault.Forbidden("当前角色不能创建案件")
	}
	title = strings.TrimSpace(title)
	if title == "" || runeCount(title) > 120 {
		return "", fault.Invalid("案件标题需要 1 到 120 个字")
	}
	switch contractType {
	case "procurement_ict", "network_engineering", "unspecified":
	default:
		return "", fault.Invalid("合同类型不在本版范围内")
	}
	id, err := newID("case_")
	if err != nil {
		return "", err
	}
	now := stamp()
	item := Case{
		ID: id, TenantID: current.TenantID, OwnerOrgID: current.OrgID,
		BusinessLine: "unspecified", Scenario: "unspecified", BusinessStatus: "active",
		Title: title, ContractType: contractType, OwnerID: current.ID,
		MemberIDs: []string{current.ID}, CreatedAt: now, UpdatedAt: now,
	}
	if !authorizeCase(item, current, access.Manage) {
		return "", fault.Forbidden("当前授权不能创建案件")
	}
	// Creating a case is a narrow two-row write: the case row and its activity
	// projection, keyed by the case id, with the identity authority taken from the
	// trusted account and the activity table routed by the service owner. No other
	// entity is touched, so the global state writer is not involved.
	if s.serviceOwner != "" && !ownedTable(s.serviceOwner, "cases") {
		return "", fault.Forbidden("当前服务不能创建案件")
	}
	act, err := newID("act_")
	if err != nil {
		return "", err
	}
	activity := Activity{ID: act, CaseID: id, At: now, Summary: "创建了案件"}
	ctx := commandContext(context.Background(), user)
	tx, err := s.beginContextTx(ctx, pgx.TxOptions{})
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if err := setLocalScope(ctx, tx, dbScope{ActorID: current.ID, TenantID: current.TenantID, OrgID: current.OrgID, Role: "api"}); err != nil {
		return "", err
	}
	// Same case key as the general case-scoped writer, so a later archive/member
	// transition cannot interleave with this insert.
	if err := scopedCaseLock(ctx, tx, item.ID); err != nil {
		return "", err
	}
	members, err := jsonText(item.MemberIDs)
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO cases (id, tenant_id, org_id, business_line, scenario, business_status, archived_at, title, contract_type, owner_id, member_ids, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) ON CONFLICT (id) DO NOTHING`,
		item.ID, item.TenantID, item.OwnerOrgID, item.BusinessLine, item.Scenario, item.BusinessStatus, item.ArchivedAt,
		item.Title, item.ContractType, item.OwnerID, members, item.CreatedAt, item.UpdatedAt); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO `+activityTableFor(s.serviceOwner)+` (id, case_id, occurred_at, summary) VALUES ($1,$2,$3,$4)`,
		activity.ID, activity.CaseID, activity.At, activity.Summary); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	s.patchCaseProjection(item, activity)
	return id, nil
}

// patchCaseProjection publishes a newly created case and its activity row to the
// read model. Only those two slices are touched under the state lock: the case
// write above is authoritative in PostgreSQL, so no whole-state clone is needed.
func (s *Store) patchCaseProjection(item Case, activity Activity) {
	s.mu.Lock()
	defer s.mu.Unlock()
	replaced := false
	for i := range s.st.Cases {
		if s.st.Cases[i].ID == item.ID {
			s.st.Cases[i] = item
			replaced = true
			break
		}
	}
	if !replaced {
		s.st.Cases = append(s.st.Cases, item)
	}
	for _, existing := range s.st.Activity {
		if existing.ID == activity.ID {
			return
		}
	}
	s.st.Activity = append(s.st.Activity, activity)
}

func (s *Store) AddMember(user accounts.User, caseID, memberID string) error {
	if s.ReadOnly() {
		return fault.New(503, "read_only", "只读模式下不能更改成员")
	}
	current, err := trustedUser(user)
	if err != nil {
		return err
	}
	member, ok := accounts.ByID(strings.TrimSpace(memberID))
	if !ok || member.TenantID != current.TenantID {
		return fault.Invalid("没有这个账号")
	}
	return s.scopedCaseMutation(context.Background(), current, caseID, func(st *state) error {
		idx := -1
		for i := range st.Cases {
			if st.Cases[i].ID == caseID {
				idx = i
				break
			}
		}
		if idx < 0 || !st.Cases[idx].allows(current) {
			return fault.NotFound("没有找到对应记录")
		}
		if !authorizeCase(st.Cases[idx], current, access.Manage) {
			return fault.Forbidden("当前身份不能更改案件成员")
		}
		if err := businessWritable(st.Cases[idx]); err != nil {
			return err
		}
		if slices.Contains(st.Cases[idx].MemberIDs, member.ID) {
			return nil
		}
		st.Cases[idx].MemberIDs = append(append([]string{}, st.Cases[idx].MemberIDs...), member.ID)
		st.Cases[idx].UpdatedAt = stamp()
		return nil
	})
}
