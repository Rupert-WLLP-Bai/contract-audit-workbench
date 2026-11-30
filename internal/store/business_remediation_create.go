// File metadata (manifest mirror):
// Purpose: Creates remediation records: entry commands, input and responsible-party validation, frozen execution context loading, and pre-write fact immutability checks.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"strings"

	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
)

const maxRemediationItems = 32

// CreateRemediation opens a versioned remediation against exact immutable
// finding identities from one frozen terminal attempt.
func (s *Store) CreateRemediation(user accounts.User, caseID string, input RemediationInput) (Remediation, error) {
	currentUser, err := s.remediationDecisionUser(user, "只读模式下不能创建整改", "当前角色不能创建整改")
	if err != nil {
		return Remediation{}, err
	}
	input, dueAt, err := validateCreateRemediationInput(input, currentUser.TenantID)
	if err != nil {
		return Remediation{}, err
	}
	st, caseItem, run, attempt, err := s.loadRemediationCreationContext(currentUser, caseID, input)
	if err != nil {
		return Remediation{}, err
	}
	if err := validateRemediationFindingSelection(st, caseID, input); err != nil {
		return Remediation{}, err
	}
	id, err := newID("rem_")
	if err != nil {
		return Remediation{}, err
	}
	now := stamp()
	record := Remediation{
		ID: id, CaseID: caseID, RunID: run.ID, AttemptID: attempt.ID,
		FindingIDs: append([]string(nil), input.FindingIDs...), AssigneeID: input.AssigneeID,
		DueAt: dueAt, Measure: input.Measure, Status: "open", Version: 1,
		DocumentIDs: []string{}, Reason: "", CreatedAt: now, UpdatedAt: now,
	}
	wrapper := remediationRecord{Record: cloneRemediation(record), TenantID: caseItem.TenantID, OrgID: caseItem.OwnerOrgID}
	wrapper.History = appendRemediationRevision(wrapper.History, record, now)
	if err := s.persistCreatedRemediation(currentUser, caseID, input, attempt, wrapper, now); err != nil {
		return Remediation{}, err
	}
	return cloneRemediation(record), nil
}

func (s *Store) remediationDecisionUser(user accounts.User, readOnlyMessage, forbiddenMessage string) (accounts.User, error) {
	if s.ReadOnly() {
		return accounts.User{}, fault.New(503, "read_only", readOnlyMessage)
	}
	current, err := trustedUser(user)
	if err != nil {
		return accounts.User{}, err
	}
	if !accounts.CanDecide(current.Role) {
		return accounts.User{}, fault.Forbidden(forbiddenMessage)
	}
	return current, nil
}

func validateCreateRemediationInput(input RemediationInput, tenantID string) (RemediationInput, string, error) {
	input.RunID, input.AttemptID = strings.TrimSpace(input.RunID), strings.TrimSpace(input.AttemptID)
	input.AssigneeID, input.Measure = strings.TrimSpace(input.AssigneeID), strings.TrimSpace(input.Measure)
	if !validCreateRemediationFields(input) {
		return RemediationInput{}, "", fault.Invalid("整改范围、措施或责任信息无效")
	}
	if err := validateRemediationAssignee(input.AssigneeID, tenantID); err != nil {
		return RemediationInput{}, "", err
	}
	dueAt, err := normalizeDueAt(input.DueAt)
	return input, dueAt, err
}

func validCreateRemediationFields(input RemediationInput) bool {
	return input.RunID != "" && input.AttemptID != "" && len(input.FindingIDs) != 0 &&
		len(input.FindingIDs) <= maxRemediationItems && uniqueNonempty(input.FindingIDs) && validBusinessText(input.Measure, 1000)
}

func validateRemediationAssignee(assigneeID, tenantID string) error {
	if assigneeID == "" {
		return nil
	}
	assignee, ok := accounts.ByID(assigneeID)
	if !ok || !assignee.Enabled || assignee.TenantID != tenantID {
		return fault.Invalid("整改责任人不存在或不属于当前租户")
	}
	return nil
}

func (s *Store) loadRemediationCreationContext(user accounts.User, caseID string, input RemediationInput) (state, Case, Run, Attempt, error) {
	st, err := s.snapshotAs(user)
	if err != nil {
		return state{}, Case{}, Run{}, Attempt{}, err
	}
	caseItem, err := s.visibleCase(&st, user, caseID)
	if err != nil {
		return state{}, Case{}, Run{}, Attempt{}, err
	}
	if err := businessWritable(caseItem); err != nil {
		return state{}, Case{}, Run{}, Attempt{}, err
	}
	if err := requireCaseAction(caseItem, user, access.Decide); err != nil {
		return state{}, Case{}, Run{}, Attempt{}, err
	}
	run, attempt, _, _, err := s.validateFrozenTerminalAttempt(st, caseItem, input.RunID, input.AttemptID)
	if err != nil {
		return state{}, Case{}, Run{}, Attempt{}, err
	}
	if run.CaseID != caseID {
		return state{}, Case{}, Run{}, Attempt{}, fault.NotFound("没有找到对应审查记录")
	}
	return st, caseItem, run, attempt, nil
}

func validateRemediationFindingSelection(st state, caseID string, input RemediationInput) error {
	findings := make(map[string]Finding, len(input.FindingIDs))
	for _, finding := range st.findingsForAttempt(input.RunID, input.AttemptID) {
		findings[finding.ID] = finding
	}
	for _, findingID := range input.FindingIDs {
		finding, ok := findings[findingID]
		if !ok || finding.CaseID != caseID || finding.RunID != input.RunID || finding.AttemptID != input.AttemptID {
			return fault.Invalid("整改只能关联所选执行记录中的风险")
		}
		if _, ok := evaluationsForFinding(st, input.RunID, input.AttemptID, findingID); !ok {
			return fault.Conflict("该风险缺少本次审查保存的规则检查证据，不能创建整改")
		}
	}
	return nil
}

func (s *Store) persistCreatedRemediation(user accounts.User, caseID string, input RemediationInput, attempt Attempt, wrapper remediationRecord, now string) error {
	return s.updateCaseAs(user, caseID, func(next *state) error {
		currentCase, err := s.requireBusinessWrite(next, user, caseID)
		if err != nil {
			return err
		}
		if err := requireCaseAction(currentCase, user, access.Decide); err != nil {
			return err
		}
		if err := remediationFactsUnchanged(next, caseID, input, attempt); err != nil {
			return err
		}
		next.Remediations = append(next.Remediations, wrapper)
		for i := range next.Cases {
			if next.Cases[i].ID == caseID {
				next.Cases[i].UpdatedAt = now
			}
		}
		return nil
	})
}

func remediationFactsUnchanged(next *state, caseID string, input RemediationInput, attempt Attempt) error {
	if err := currentRemediationRunUnchanged(next, caseID, input.RunID); err != nil {
		return err
	}
	if err := currentRemediationAttemptUnchanged(next, input, attempt); err != nil {
		return err
	}
	return currentRemediationFindingsUnchanged(next, caseID, input)
}

func currentRemediationRunUnchanged(next *state, caseID, runID string) error {
	if currentRun, ok := next.runByID(runID); !ok || currentRun.CaseID != caseID {
		return fault.Conflict("审查记录刚被更新，不能创建整改")
	}
	return nil
}

func currentRemediationAttemptUnchanged(next *state, input RemediationInput, attempt Attempt) error {
	currentAttempt, ok := next.attemptByID(input.AttemptID)
	if !ok || currentAttempt.RunID != input.RunID || currentAttempt.OutputHash == nil || attempt.OutputHash == nil ||
		*currentAttempt.OutputHash != *attempt.OutputHash {
		return fault.Conflict("审查结果刚被更新，不能创建整改")
	}
	return nil
}

func currentRemediationFindingsUnchanged(next *state, caseID string, input RemediationInput) error {
	findings := next.findingsForAttempt(input.RunID, input.AttemptID)
	for _, findingID := range input.FindingIDs {
		if !containsCaseFinding(findings, findingID, caseID) {
			return fault.Conflict("风险刚被更新，不能创建整改")
		}
	}
	return nil
}

func containsCaseFinding(findings []Finding, findingID, caseID string) bool {
	for _, finding := range findings {
		if finding.ID == findingID && finding.CaseID == caseID {
			return true
		}
	}
	return false
}
