// File metadata (manifest mirror):
// Purpose: EqualFold uses Unicode simple folds, so equivalent numbers must share a lock even where PostgreSQL lower() does not match Go's case folding. Related `store` operations include validTaskKind, validTaskStatus, validTaskPriority, UpdateCaseProfile.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-26
// Revision: r5
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"

	"github.com/jackc/pgx/v5"
)

func validTaskKind(kind string) bool {
	switch kind {
	case "review", "decision", "remediation", "general":
		return true
	default:
		return false
	}
}

func validTaskStatus(status string) bool {
	switch status {
	case "open", "in_progress", "completed":
		return true
	default:
		return false
	}
}

func validTaskPriority(priority string) bool {
	switch priority {
	case "high", "medium", "low":
		return true
	default:
		return false
	}
}

func (s *Store) UpdateCaseProfile(user accounts.User, caseID string, input CaseProfileInput) (CaseProfile, error) {
	if s.ReadOnly() {
		return CaseProfile{}, fault.New(503, "read_only", "只读模式下不能更新案件资料")
	}
	current, err := trustedUser(user)
	if err != nil {
		return CaseProfile{}, err
	}
	caseID = strings.TrimSpace(caseID)
	input.Number, input.Customer, input.Supplier = strings.TrimSpace(input.Number), strings.TrimSpace(input.Customer), strings.TrimSpace(input.Supplier)
	input.ContractCategory, input.OwnerID = strings.TrimSpace(input.ContractCategory), strings.TrimSpace(input.OwnerID)
	if caseID == "" || input.ExpectedVersion < 0 || input.Number == "" || runeCount(input.Number) > 64 ||
		!validBusinessText(input.Customer, 200) || !validBusinessText(input.Supplier, 200) ||
		!validBusinessText(input.ContractCategory, 120) || input.OwnerID == "" {
		return CaseProfile{}, fault.Invalid("案件资料字段无效")
	}
	dueAt, err := normalizeNullableRFC3339(input.DueAt)
	if err != nil {
		return CaseProfile{}, fault.Invalid("案件期限必须是RFC3339时间")
	}
	st, err := s.snapshotAs(current)
	if err != nil {
		return CaseProfile{}, err
	}
	item, err := s.visibleCase(&st, current, caseID)
	if err != nil {
		return CaseProfile{}, err
	}
	if err := businessWritable(item); err != nil {
		return CaseProfile{}, err
	}
	if err := requireCaseAction(item, current, access.Manage); err != nil {
		return CaseProfile{}, err
	}
	if !isCaseMember(item, input.OwnerID) || !enabledTenantUser(input.OwnerID, current.TenantID) {
		return CaseProfile{}, fault.Invalid("案件负责人必须是当前租户内已启用的案件成员")
	}
	prior, exists := profileFor(st, item)
	if exists && prior.Version != input.ExpectedVersion || !exists && input.ExpectedVersion != 0 {
		return CaseProfile{}, fault.Conflict("案件资料版本已变化，请刷新后重试")
	}
	for _, other := range st.Profiles {
		if other.Profile.CaseID != caseID && other.TenantID == item.TenantID && strings.EqualFold(other.Profile.Number, input.Number) {
			return CaseProfile{}, fault.Conflict("案件编号已被当前租户使用")
		}
	}
	now := stamp()
	version := 1
	if exists {
		version = prior.Version + 1
	}
	profile := CaseProfile{CaseID: caseID, Number: input.Number, Customer: input.Customer, Supplier: input.Supplier,
		ContractCategory: input.ContractCategory, OwnerID: input.OwnerID, DueAt: dueAt, Version: version, UpdatedAt: now}
	record := caseProfileRecord{Profile: profile, TenantID: item.TenantID, OrgID: item.OwnerOrgID}
	if err := s.scopedCaseWrite(context.Background(), current, caseID, "", "", true, false, func(tx pgx.Tx) error {
		ctx := commandContext(context.Background(), user)
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(current_schema() || ':profile-number:' || jsonb_build_array($1::text,$2::text)::text,0))`, current.TenantID, foldedProfileNumber(input.Number)); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT number FROM business_case_profiles WHERE tenant_id=$1 AND case_id<>$2`, current.TenantID, caseID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var number string
			if err := rows.Scan(&number); err != nil {
				return err
			}
			if strings.EqualFold(number, input.Number) {
				return fault.Conflict("案件编号已被当前租户使用")
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		return nil
	}, func(next *state) error {
		currentCase, err := s.requireBusinessWrite(next, current, caseID)
		if err != nil {
			return err
		}
		if err := requireCaseAction(currentCase, current, access.Manage); err != nil {
			return err
		}
		prior, exists := profileFor(*next, currentCase)
		if exists && prior.Version != input.ExpectedVersion || !exists && input.ExpectedVersion != 0 {
			return fault.Conflict("案件资料版本已变化，请刷新后重试")
		}
		if exists {
			for i := range next.Profiles {
				if next.Profiles[i].Profile.CaseID == caseID {
					next.Profiles[i] = record
					break
				}
			}
		} else {
			next.Profiles = append(next.Profiles, record)
		}
		if err := appendCaseWorkbenchActivity(next, current, currentCase, "更新了案件资料", "case.profile.updated", now); err != nil {
			return err
		}
		return nil
	}); err != nil {
		return CaseProfile{}, err
	}
	return profile, nil
}

// EqualFold uses Unicode simple folds, so equivalent numbers must share a lock
// even where PostgreSQL lower() does not match Go's case folding.
func foldedProfileNumber(number string) string {
	var folded strings.Builder
	folded.Grow(len(number))
	for _, r := range number {
		minimum := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			if next < minimum {
				minimum = next
			}
		}
		folded.WriteRune(minimum)
	}
	return folded.String()
}

func (s *Store) CreateWorkbenchTask(user accounts.User, caseID string, input WorkbenchTaskInput) (WorkbenchTask, error) {
	if s.ReadOnly() {
		return WorkbenchTask{}, fault.New(503, "read_only", "只读模式下不能创建任务")
	}
	current, err := trustedUser(user)
	if err != nil {
		return WorkbenchTask{}, err
	}
	caseID = strings.TrimSpace(caseID)
	task, err := normalizeWorkbenchTaskInput(input, current, caseID, false)
	if err != nil {
		return WorkbenchTask{}, err
	}
	st, err := s.snapshotAs(current)
	if err != nil {
		return WorkbenchTask{}, err
	}
	item, err := s.visibleCase(&st, current, caseID)
	if err != nil {
		return WorkbenchTask{}, err
	}
	if err := businessWritable(item); err != nil {
		return WorkbenchTask{}, err
	}
	if err := requireCaseAction(item, current, access.Manage); err != nil {
		return WorkbenchTask{}, err
	}
	if err := validateTaskReferences(st, item, task, current); err != nil {
		return WorkbenchTask{}, err
	}
	id, err := newID("task_")
	if err != nil {
		return WorkbenchTask{}, err
	}
	now := stamp()
	task.ID, task.CaseID, task.Version, task.CreatedAt, task.UpdatedAt, task.CreatedBy = id, caseID, 1, now, now, new(current.ID)
	record := workbenchTaskRecord{Task: task, TenantID: item.TenantID, OrgID: item.OwnerOrgID}
	if err := s.updateCaseAs(current, caseID, func(next *state) error {
		currentCase, err := s.requireBusinessWrite(next, current, caseID)
		if err != nil {
			return err
		}
		if err := requireCaseAction(currentCase, current, access.Manage); err != nil {
			return err
		}
		if err := validateTaskReferences(*next, currentCase, task, current); err != nil {
			return err
		}
		next.Tasks = append(next.Tasks, record)
		return appendCaseWorkbenchActivity(next, current, currentCase, "创建了任务："+task.Title, "case.task.created", now)
	}); err != nil {
		return WorkbenchTask{}, err
	}
	return task, nil
}

func (s *Store) UpdateWorkbenchTask(user accounts.User, caseID, taskID string, input WorkbenchTaskInput) (WorkbenchTask, error) {
	if s.ReadOnly() {
		return WorkbenchTask{}, fault.New(503, "read_only", "只读模式下不能更新任务")
	}
	current, err := trustedUser(user)
	if err != nil {
		return WorkbenchTask{}, err
	}
	caseID, taskID = strings.TrimSpace(caseID), strings.TrimSpace(taskID)
	task, err := normalizeWorkbenchTaskInput(input, current, caseID, true)
	if err != nil {
		return WorkbenchTask{}, err
	}
	if taskID == "" || input.ExpectedVersion < 1 {
		return WorkbenchTask{}, fault.Invalid("任务编号或预期版本无效")
	}
	st, err := s.snapshotAs(current)
	if err != nil {
		return WorkbenchTask{}, err
	}
	item, err := s.visibleCase(&st, current, caseID)
	if err != nil {
		return WorkbenchTask{}, err
	}
	if err := businessWritable(item); err != nil {
		return WorkbenchTask{}, err
	}
	if err := requireCaseAction(item, current, access.Manage); err != nil {
		return WorkbenchTask{}, err
	}
	prior, exists := taskFor(st, item, taskID)
	if !exists {
		return WorkbenchTask{}, fault.NotFound("没有找到对应任务")
	}
	if prior.Version != input.ExpectedVersion {
		return WorkbenchTask{}, fault.Conflict("任务版本已变化，请刷新后重试")
	}
	task.ID, task.CaseID, task.Version, task.CreatedAt, task.CreatedBy = prior.ID, caseID, prior.Version+1, prior.CreatedAt, prior.CreatedBy
	task.UpdatedAt = stamp()
	record := workbenchTaskRecord{Task: task, TenantID: item.TenantID, OrgID: item.OwnerOrgID}
	if err := s.updateCaseAs(current, caseID, func(next *state) error {
		currentCase, err := s.requireBusinessWrite(next, current, caseID)
		if err != nil {
			return err
		}
		if err := requireCaseAction(currentCase, current, access.Manage); err != nil {
			return err
		}
		index := taskRecordIndex(*next, currentCase, taskID)
		if index < 0 || next.Tasks[index].Task.Version != input.ExpectedVersion {
			return fault.Conflict("任务版本已变化，请刷新后重试")
		}
		if err := validateTaskReferences(*next, currentCase, task, current); err != nil {
			return err
		}
		next.Tasks[index] = record
		return appendCaseWorkbenchActivity(next, current, currentCase, "更新了任务："+task.Title, "case.task.updated", task.UpdatedAt)
	}); err != nil {
		return WorkbenchTask{}, err
	}
	return task, nil
}

func normalizeWorkbenchTaskInput(input WorkbenchTaskInput, user accounts.User, caseID string, update bool) (WorkbenchTask, error) {
	task := WorkbenchTask{Title: strings.TrimSpace(input.Title), Kind: strings.TrimSpace(input.Kind), AssigneeID: strings.TrimSpace(input.AssigneeID),
		Status: strings.TrimSpace(input.Status), Priority: strings.TrimSpace(input.Priority), FindingID: trimOptionalString(input.FindingID)}
	if !validBusinessText(task.Title, 200) || !validTaskKind(task.Kind) || !validTaskStatus(task.Status) || !validTaskPriority(task.Priority) || task.AssigneeID == "" {
		return WorkbenchTask{}, fault.Invalid("任务内容、类型、状态、优先级或责任人无效")
	}
	if update && input.ExpectedVersion < 1 {
		return WorkbenchTask{}, fault.Invalid("任务更新需要预期版本")
	}
	if !update && input.ExpectedVersion != 0 {
		return WorkbenchTask{}, fault.Invalid("新任务不能指定预期版本")
	}
	dueAt, err := normalizeNullableRFC3339(input.DueAt)
	if err != nil {
		return WorkbenchTask{}, fault.Invalid("任务期限必须是RFC3339时间")
	}
	task.DueAt = dueAt
	return task, nil
}

func trimOptionalString(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func validateTaskReferences(st state, item Case, task WorkbenchTask, user accounts.User) error {
	if !enabledTenantUser(task.AssigneeID, user.TenantID) || !isCaseMember(item, task.AssigneeID) {
		return fault.Invalid("任务责任人必须是当前租户内已启用的案件成员")
	}
	if task.FindingID == nil {
		return nil
	}
	for _, finding := range st.Findings {
		if finding.ID == *task.FindingID && finding.CaseID == item.ID {
			return nil
		}
	}
	return fault.Invalid("任务引用的风险不存在或不属于当前案件")
}

func (s *Store) CreateCaseRelation(user accounts.User, caseID string, input CaseRelationInput) (CaseRelation, error) {
	if s.ReadOnly() {
		return CaseRelation{}, fault.New(503, "read_only", "只读模式下不能关联案件")
	}
	current, err := trustedUser(user)
	if err != nil {
		return CaseRelation{}, err
	}
	caseID, input.RelatedCaseID = strings.TrimSpace(caseID), strings.TrimSpace(input.RelatedCaseID)
	input.Reason = strings.TrimSpace(input.Reason)
	if caseID == "" || input.RelatedCaseID == "" || caseID == input.RelatedCaseID || !validBusinessText(input.Reason, 1000) {
		return CaseRelation{}, fault.Invalid("关联案件或说明无效")
	}
	st, err := s.snapshotAs(current)
	if err != nil {
		return CaseRelation{}, err
	}
	item, err := s.visibleCase(&st, current, caseID)
	if err != nil {
		return CaseRelation{}, err
	}
	if err := businessWritable(item); err != nil {
		return CaseRelation{}, err
	}
	if err := requireCaseAction(item, current, access.Manage); err != nil {
		return CaseRelation{}, err
	}
	related, err := s.visibleCase(&st, current, input.RelatedCaseID)
	if err != nil {
		return CaseRelation{}, err
	}
	key := relationPairKey(item, related)
	for _, record := range st.Relations {
		if record.TenantID == item.TenantID && record.PairKey == key {
			return CaseRelation{}, fault.Conflict("案件关联已存在")
		}
	}
	id, err := newID("rel_")
	if err != nil {
		return CaseRelation{}, err
	}
	now := stamp()
	relation := CaseRelation{ID: id, CaseID: caseID, RelatedCaseID: related.ID, Reason: input.Reason, CreatedBy: current.ID, CreatedAt: now}
	record := caseRelationRecord{Relation: relation, TenantID: item.TenantID, OrgID: item.OwnerOrgID, RelatedOrgID: related.OwnerOrgID, PairKey: key}
	if err := s.updateSubjectCasesAs(context.Background(), current, nil, []string{caseID, related.ID}, func(next *state) error {
		currentCase, err := s.requireBusinessWrite(next, current, caseID)
		if err != nil {
			return err
		}
		if err := requireCaseAction(currentCase, current, access.Manage); err != nil {
			return err
		}
		currentRelated, err := s.visibleCase(next, current, related.ID)
		if err != nil {
			return err
		}
		for _, existing := range next.Relations {
			if existing.TenantID == currentCase.TenantID && existing.PairKey == key {
				return fault.Conflict("案件关联已存在")
			}
		}
		record.RelatedOrgID = currentRelated.OwnerOrgID
		next.Relations = append(next.Relations, record)
		return appendCaseWorkbenchActivity(next, current, currentCase, "关联了案件 "+related.Title, "case.relation.created", now)
	}); err != nil {
		return CaseRelation{}, err
	}
	return relation, nil
}

func (s *Store) DeleteCaseRelation(user accounts.User, caseID, relationID string) error {
	if s.ReadOnly() {
		return fault.New(503, "read_only", "只读模式下不能删除案件关联")
	}
	current, err := trustedUser(user)
	if err != nil {
		return err
	}
	caseID, relationID = strings.TrimSpace(caseID), strings.TrimSpace(relationID)
	if caseID == "" || relationID == "" {
		return fault.Invalid("案件或关联编号无效")
	}
	st, err := s.snapshotAs(current)
	if err != nil {
		return err
	}
	item, err := s.visibleCase(&st, current, caseID)
	if err != nil {
		return err
	}
	if err := businessWritable(item); err != nil {
		return err
	}
	if err := requireCaseAction(item, current, access.Manage); err != nil {
		return err
	}
	index := relationRecordIndex(st, item, relationID)
	if index < 0 {
		return fault.NotFound("没有找到对应案件关联")
	}
	related, err := s.visibleCase(&st, current, st.Relations[index].Relation.RelatedCaseID)
	if err != nil {
		return err
	}
	now := stamp()
	return s.updateSubjectCasesAs(context.Background(), current, nil, []string{caseID, related.ID}, func(next *state) error {
		currentCase, err := s.requireBusinessWrite(next, current, caseID)
		if err != nil {
			return err
		}
		if err := requireCaseAction(currentCase, current, access.Manage); err != nil {
			return err
		}
		currentRelated, err := s.visibleCase(next, current, related.ID)
		if err != nil {
			return err
		}
		currentIndex := relationRecordIndex(*next, currentCase, relationID)
		if currentIndex < 0 || next.Relations[currentIndex].RelatedOrgID != currentRelated.OwnerOrgID {
			return fault.Conflict("案件关联刚被修改，请刷新后重试")
		}
		next.Relations = append(next.Relations[:currentIndex], next.Relations[currentIndex+1:]...)
		return appendCaseWorkbenchActivity(next, current, currentCase, "取消了与案件 "+currentRelated.Title+" 的关联", "case.relation.deleted", now)
	})
}

func profileFor(st state, item Case) (CaseProfile, bool) {
	for _, profile := range st.Profiles {
		if profile.Profile.CaseID == item.ID && profile.TenantID == item.TenantID && profile.OrgID == item.OwnerOrgID {
			return profile.Profile, true
		}
	}
	return CaseProfile{}, false
}

func taskFor(st state, item Case, id string) (WorkbenchTask, bool) {
	for _, task := range st.Tasks {
		if task.Task.ID == id && task.Task.CaseID == item.ID && task.TenantID == item.TenantID && task.OrgID == item.OwnerOrgID {
			return task.Task, true
		}
	}
	return WorkbenchTask{}, false
}

func taskRecordIndex(st state, item Case, id string) int {
	for i := range st.Tasks {
		if st.Tasks[i].Task.ID == id && st.Tasks[i].Task.CaseID == item.ID && st.Tasks[i].TenantID == item.TenantID && st.Tasks[i].OrgID == item.OwnerOrgID {
			return i
		}
	}
	return -1
}

func relationRecordIndex(st state, item Case, id string) int {
	for i := range st.Relations {
		if st.Relations[i].Relation.ID == id && st.Relations[i].Relation.CaseID == item.ID && st.Relations[i].TenantID == item.TenantID && st.Relations[i].OrgID == item.OwnerOrgID {
			return i
		}
	}
	return -1
}

func enabledTenantUser(userID, tenantID string) bool {
	user, ok := accounts.ByID(userID)
	return ok && user.Enabled && accounts.Tenant(user) == tenantID
}

func isCaseMember(item Case, userID string) bool {
	if item.OwnerID == userID {
		return true
	}
	return slices.Contains(item.MemberIDs, userID)
}

func normalizeNullableRFC3339(value *string) (*string, error) {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(*value))
	if err != nil {
		return nil, err
	}
	canonical := parsed.UTC().Format(time.RFC3339Nano)
	return &canonical, nil
}

func appendCaseWorkbenchActivity(st *state, user accounts.User, item Case, summary, action, at string) error {
	activityID, err := newID("act_")
	if err != nil {
		return err
	}
	st.Activity = append(st.Activity, Activity{ID: activityID, CaseID: item.ID, At: at, Summary: summary})
	for i := range st.Cases {
		if st.Cases[i].ID == item.ID && st.Cases[i].TenantID == item.TenantID && st.Cases[i].OwnerOrgID == item.OwnerOrgID {
			st.Cases[i].UpdatedAt = at
		}
	}
	return appendWorkbenchAudit(st, user, &item, action, summary, at)
}

func appendWorkbenchAudit(st *state, user accounts.User, item *Case, action, summary, at string) error {
	id, err := newID("audit_")
	if err != nil {
		return err
	}
	event := WorkbenchAudit{ID: id, ActorID: user.ID, ActorName: user.DisplayName, Action: action, At: at, Summary: summary}
	if item != nil {
		caseID, title := item.ID, item.Title
		event.CaseID, event.CaseTitle = &caseID, &title
	}
	st.WorkbenchAudit = append(st.WorkbenchAudit, workbenchAuditRecord{Item: event, TenantID: user.TenantID, OrgID: user.OrgID})
	return nil
}

func relationPairKey(left, right Case) string {
	leftKey, rightKey := left.OwnerOrgID+"\x00"+left.ID, right.OwnerOrgID+"\x00"+right.ID
	if rightKey < leftKey {
		leftKey, rightKey = rightKey, leftKey
	}
	digest := sha256.Sum256([]byte(leftKey + "\x00" + rightKey))
	return hex.EncodeToString(digest[:])
}

func validResourceID(value string) bool {
	if value == "" || len(value) > 120 || !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if r <= 0x20 || r == 0x7f || r == '/' || r == '\\' {
			return false
		}
	}
	return true
}
