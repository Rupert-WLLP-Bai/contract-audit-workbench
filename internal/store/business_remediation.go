// File metadata (manifest mirror):
// Purpose: Preserves remediation commands, frozen row selection and error mapping while delegating pure terminal and rule-pack rules to Execution.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-27
// Revision: r3
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"sort"
	"strings"
	"time"

	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
)

// SubmitRemediation fixes the exact current draft IDs for this submission.
func (s *Store) SubmitRemediation(user accounts.User, caseID, itemID string, input RemediationSubmitInput) (Remediation, error) {
	if s.ReadOnly() {
		return Remediation{}, fault.New(503, "read_only", "只读模式下不能提交整改")
	}
	currentUser, err := trustedUser(user)
	if err != nil {
		return Remediation{}, err
	}
	if !accounts.CanDecide(currentUser.Role) {
		return Remediation{}, fault.Forbidden("当前角色不能提交整改")
	}
	itemID = strings.TrimSpace(itemID)
	input.Reason = strings.TrimSpace(input.Reason)
	if itemID == "" || input.ExpectedVersion < 1 || !validBusinessText(input.Reason, 2000) ||
		len(input.DocumentIDs) != 1 || !uniqueNonempty(input.DocumentIDs) {
		return Remediation{}, fault.Invalid("提交整改需要理由、版本和一个明确的修改稿")
	}
	input.DocumentIDs = append([]string(nil), input.DocumentIDs...)
	st, err := s.snapshotAs(currentUser)
	if err != nil {
		return Remediation{}, err
	}
	caseItem, err := s.visibleCase(&st, currentUser, caseID)
	if err != nil {
		return Remediation{}, err
	}
	if err := businessWritable(caseItem); err != nil {
		return Remediation{}, err
	}
	if err := requireCaseAction(caseItem, currentUser, access.Decide); err != nil {
		return Remediation{}, err
	}
	wrapperIndex := remediationIndex(st, currentUser, caseItem, itemID)
	if wrapperIndex < 0 {
		return Remediation{}, fault.NotFound("没有找到对应整改")
	}
	current := cloneRemediation(st.Remediations[wrapperIndex].Record)
	if current.Version != input.ExpectedVersion {
		return Remediation{}, fault.Conflict("整改版本已变化，请刷新后重试")
	}
	if current.Status != "open" && current.Status != "reopened" {
		return Remediation{}, fault.Conflict("当前整改状态不能提交")
	}
	if err := submittedDraftMatches(st, caseID, input.DocumentIDs); err != nil {
		return Remediation{}, err
	}
	now := stamp()
	current.Status = "submitted"
	current.DocumentIDs = append([]string(nil), input.DocumentIDs...)
	current.Reason = input.Reason
	current.VerificationRunID = nil
	current.VerificationAttemptID = nil
	current.Version++
	current.UpdatedAt = now
	if err := s.updateCaseAs(currentUser, caseID, func(next *state) error {
		currentCase, err := s.requireBusinessWrite(next, currentUser, caseID)
		if err != nil {
			return err
		}
		if err := requireCaseAction(currentCase, currentUser, access.Decide); err != nil {
			return err
		}
		index := remediationIndex(*next, currentUser, currentCase, itemID)
		if index < 0 {
			return fault.NotFound("没有找到对应整改")
		}
		stored := &next.Remediations[index]
		if stored.Record.Version != input.ExpectedVersion || stored.Record.Status != "open" && stored.Record.Status != "reopened" {
			return fault.Conflict("整改状态或版本已变化，请刷新后重试")
		}
		if err := submittedDraftMatches(*next, caseID, input.DocumentIDs); err != nil {
			return err
		}
		stored.Record = cloneRemediation(current)
		stored.History = appendRemediationRevision(stored.History, current, now)
		for i := range next.Cases {
			if next.Cases[i].ID == caseID {
				next.Cases[i].UpdatedAt = now
			}
		}
		return nil
	}); err != nil {
		return Remediation{}, err
	}
	return current, nil
}

func remediationIndex(st state, user accounts.User, caseItem Case, itemID string) int {
	for i := range st.Remediations {
		item := st.Remediations[i]
		if item.Record.ID == itemID && item.Record.CaseID == caseItem.ID && item.TenantID == caseItem.TenantID && item.OrgID == caseItem.OwnerOrgID {
			if caseReadAllowed(caseItem, user) {
				return i
			}
		}
	}
	return -1
}

func submittedDraftMatches(st state, caseID string, ids []string) error {
	if !oneSubmittedDraftID(ids) {
		return fault.Invalid("整改提交必须绑定一个修改稿版本")
	}
	currentDraft := currentPrimaryDraftID(st, caseID)
	if currentDraft == "" || ids[0] != currentDraft {
		return fault.Conflict("提交的修改稿不是案件当前版本")
	}
	if !storedDraftExists(st.documents(caseID), ids[0]) {
		return fault.Invalid("修改稿版本不存在或角色无效")
	}
	return nil
}

func oneSubmittedDraftID(ids []string) bool {
	return len(ids) == 1 && uniqueNonempty(ids)
}

func currentPrimaryDraftID(st state, caseID string) string {
	if materialSelectionPending(st, caseID) {
		return ""
	}
	if materialID := casePrimaryMaterialID(st, caseID); materialID != "" {
		for _, material := range st.Materials {
			if material.CaseID == caseID && material.ID == materialID && material.Role == "draft_contract" {
				return material.CurrentDocumentID
			}
		}
		return ""
	}
	for _, doc := range selectedMaterialDocuments(st, caseID) {
		if doc.Role == "draft_contract" {
			return doc.ID
		}
	}
	return ""
}

func storedDraftExists(documents []Document, id string) bool {
	for _, doc := range documents {
		if doc.ID == id && doc.Role == "draft_contract" && doc.Digest != "" {
			return true
		}
	}
	return false
}

func appendRemediationRevision(history []remediationRevision, record Remediation, at string) []remediationRevision {
	return append(history, remediationRevision{Record: cloneRemediation(record), RecordedAt: at})
}

func cloneRemediation(record Remediation) Remediation {
	// History revisions are compared to the current projection with
	// reflect.DeepEqual, so an absent (nil) reference set must not become an
	// empty one and vice versa. Only a present set is copied.
	if record.FindingIDs != nil {
		record.FindingIDs = append([]string{}, record.FindingIDs...)
	}
	if record.DocumentIDs != nil {
		record.DocumentIDs = append([]string{}, record.DocumentIDs...)
	}
	if record.VerificationRunID != nil {
		value := *record.VerificationRunID
		record.VerificationRunID = &value
	}
	if record.VerificationAttemptID != nil {
		value := *record.VerificationAttemptID
		record.VerificationAttemptID = &value
	}
	return record
}

func normalizeDueAt(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	dueAt, err := time.Parse(time.RFC3339, value)
	if err != nil || !dueAt.After(time.Now().UTC()) {
		return "", fault.Invalid("整改期限必须是未来的 RFC3339 时间")
	}
	return dueAt.UTC().Format(timeLayout), nil
}

func validBusinessText(value string, maxRunes int) bool {
	return strings.TrimSpace(value) != "" && runeCount(strings.TrimSpace(value)) <= maxRunes
}

// uniqueNonempty reports whether values is a non-empty set of distinct,
// non-blank references. An absent reference set is never a match.
func uniqueNonempty(values []string) bool {
	if len(values) == 0 {
		return false
	}
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			return false
		}
		if _, exists := seen[value]; exists {
			return false
		}
		seen[value] = struct{}{}
	}
	return true
}

func sameStringSet(left, right []string) bool {
	if len(left) != len(right) || !uniqueNonempty(left) || !uniqueNonempty(right) {
		return false
	}
	leftCopy, rightCopy := append([]string(nil), left...), append([]string(nil), right...)
	sort.Strings(leftCopy)
	sort.Strings(rightCopy)
	for i := range len(leftCopy) {
		if leftCopy[i] != rightCopy[i] {
			return false
		}
	}
	return true
}
