// File metadata (manifest mirror):
// Purpose: Verifies remediation by comparing old and new frozen executions, checking rule-pack and object compatibility, and validating uniquely matched evidence.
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
	"contractaudit/internal/rulepack"
)

// VerifyRemediation closes only when the new frozen terminal attempt compares
// every selected capability and object as compatible. Incomparable evidence
// is persisted as reopened and returned as a conflict for human follow-up.
func (s *Store) VerifyRemediation(user accounts.User, caseID, itemID string, input RemediationVerifyInput) (Remediation, error) {
	if s.ReadOnly() {
		return Remediation{}, fault.New(503, "read_only", "只读模式下不能复核整改")
	}
	currentUser, err := trustedUser(user)
	if err != nil {
		return Remediation{}, err
	}
	if !accounts.CanDecide(currentUser.Role) {
		return Remediation{}, fault.Forbidden("当前角色不能复核整改")
	}
	itemID, input.RunID, input.AttemptID = strings.TrimSpace(itemID), strings.TrimSpace(input.RunID), strings.TrimSpace(input.AttemptID)
	input.Reason = strings.TrimSpace(input.Reason)
	if itemID == "" || input.ExpectedVersion < 1 || input.RunID == "" || input.AttemptID == "" || !validBusinessText(input.Reason, 2000) {
		return Remediation{}, fault.Invalid("复核需要新的审查执行记录、理由和预期版本")
	}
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
	index := remediationIndex(st, currentUser, caseItem, itemID)
	if index < 0 {
		return Remediation{}, fault.NotFound("没有找到对应整改")
	}
	current := cloneRemediation(st.Remediations[index].Record)
	if current.Version != input.ExpectedVersion {
		return Remediation{}, fault.Conflict("整改版本已变化，请刷新后重试")
	}
	if current.Status != "submitted" {
		return Remediation{}, fault.Conflict("当前整改状态不能复核")
	}
	compatible, recordVerification, reason := s.assessRemediationVerification(st, caseItem, current, input)
	now := stamp()
	current.Version++
	current.UpdatedAt = now
	current.Reason = input.Reason
	if recordVerification {
		runID, attemptID := input.RunID, input.AttemptID
		current.VerificationRunID = &runID
		current.VerificationAttemptID = &attemptID
	}
	if compatible {
		current.Status = "closed"
	} else {
		current.Status = "reopened"
	}
	if err := s.updateCaseAs(currentUser, caseID, func(next *state) error {
		currentCase, err := s.requireBusinessWrite(next, currentUser, caseID)
		if err != nil {
			return err
		}
		if err := requireCaseAction(currentCase, currentUser, access.Decide); err != nil {
			return err
		}
		currentIndex := remediationIndex(*next, currentUser, currentCase, itemID)
		if currentIndex < 0 {
			return fault.NotFound("没有找到对应整改")
		}
		stored := &next.Remediations[currentIndex]
		if stored.Record.Version != input.ExpectedVersion || stored.Record.Status != "submitted" {
			return fault.Conflict("整改状态或版本已变化，请刷新后重试")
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
	if !compatible {
		if reason == "" {
			reason = "复核证据不足或不可比较"
		}
		return Remediation{}, fault.Conflict(reason + "；整改已重新打开")
	}
	return cloneRemediation(current), nil
}

func (s *Store) assessRemediationVerification(st state, caseItem Case, remediation Remediation, input RemediationVerifyInput) (bool, bool, string) {
	comparison, recordVerification, reason := s.loadRemediationComparison(st, caseItem, remediation, input)
	if reason != "" {
		return false, recordVerification, reason
	}
	if !remediationComparisonCompatible(st, comparison) {
		return false, true, "原审查与复核的规则包或执行配置无法比较，不能关闭"
	}
	if !sameRemediationSources(comparison.originalInput, comparison.verifyInput, remediation.DocumentIDs) {
		return false, true, "提交的修改稿或原始证据缺失、已变化，不能关闭"
	}
	if err := s.verifyFrozenDocuments(st, comparison.verifyInput.Documents); err != nil {
		return false, true, "复核所用的材料或解析证据无效，不能关闭"
	}
	if reason := s.remediationFindingsCompatible(st, comparison, remediation.FindingIDs, input); reason != "" {
		return false, true, reason
	}
	return true, true, ""
}

type remediationComparison struct {
	originalRun, verifyRun           Run
	originalAttempt, verifyAttempt   Attempt
	originalInput, verifyInput       AttemptInput
	originalManifest, verifyManifest rulepack.Manifest
}

func (s *Store) loadRemediationComparison(st state, caseItem Case, remediation Remediation, input RemediationVerifyInput) (remediationComparison, bool, string) {
	originalRun, originalAttempt, originalInput, originalManifest, err := s.validateFrozenTerminalAttempt(st, caseItem, remediation.RunID, remediation.AttemptID)
	if err != nil || originalRun.CaseID != caseItem.ID {
		return remediationComparison{}, false, "整改关联的原审查记录不完整，不能关闭"
	}
	verifyRun, verifyAttempt, verifyInput, verifyManifest, err := s.validateFrozenTerminalAttempt(st, caseItem, input.RunID, input.AttemptID)
	if err != nil || verifyRun.CaseID != caseItem.ID || verifyAttempt.ID == originalAttempt.ID {
		return remediationComparison{}, false, "需要同一案件中已完成或部分完成的新审查执行记录，不能关闭"
	}
	return remediationComparison{
		originalRun: originalRun, verifyRun: verifyRun, originalAttempt: originalAttempt, verifyAttempt: verifyAttempt,
		originalInput: originalInput, verifyInput: verifyInput,
		originalManifest: originalManifest, verifyManifest: verifyManifest,
	}, true, ""
}

func remediationComparisonCompatible(st state, comparison remediationComparison) bool {
	originalAttempt, verifyAttempt := comparison.originalAttempt, comparison.verifyAttempt
	originalManifest, verifyManifest := comparison.originalManifest, comparison.verifyManifest
	return verifyAttempt.HistoryKind == "frozen" && originalAttempt.HistoryKind == "frozen" &&
		verifyAttempt.RulePackHash == originalAttempt.RulePackHash && verifyAttempt.RulePackSnapshotDigest == originalAttempt.RulePackSnapshotDigest &&
		verifyAttempt.RulePackCompilerRef == originalAttempt.RulePackCompilerRef &&
		sameRunConfiguration(st.snapshotOf(comparison.originalRun.ID), st.snapshotOf(comparison.verifyRun.ID)) &&
		verifyManifest.ID == originalManifest.ID && verifyManifest.Version == originalManifest.Version && verifyManifest.TenantID == originalManifest.TenantID
}

func (s *Store) remediationFindingsCompatible(st state, comparison remediationComparison, findingIDs []string, input RemediationVerifyInput) string {
	originalRules := ruleCapabilities(comparison.originalManifest)
	verifyRules := ruleCapabilities(comparison.verifyManifest)
	verifyEvals := st.evaluationsForAttempt(input.RunID, input.AttemptID)
	for _, findingID := range findingIDs {
		reason := remediationFindingComparisonFailure(st, comparison, findingID, originalRules, verifyRules, verifyEvals)
		if reason != "" {
			return reason
		}
	}
	return ""
}

func remediationFindingComparisonFailure(st state, comparison remediationComparison, findingID string, originalRules, verifyRules map[string]string, verifyEvals []ConstraintEval) string {
	selected, ok := evaluationsForFinding(st, comparison.originalRun.ID, comparison.originalAttempt.ID, findingID)
	if !ok || len(selected) != 1 {
		return "原风险缺少唯一对应的检查项目和对象证据，不能关闭"
	}
	before := selected[0]
	if !validOriginalRemediationEvaluation(before, originalRules) {
		return "原风险缺少当时保存的规则包检查项目或对象编号，不能关闭"
	}
	if verifyRules[before.RuleID] != before.CapabilityID {
		return "复核使用的规则包没有保留原风险的检查项目，不能关闭"
	}
	return matchingVerificationEvaluation(before, verifyEvals)
}

func validOriginalRemediationEvaluation(before ConstraintEval, originalRules map[string]string) bool {
	capability, ruleOK := originalRules[before.RuleID]
	return ruleOK && remediationEvaluationRuleMatches(before, capability) && remediationEvaluationObjectsValid(before.ObjectRefs)
}

func remediationEvaluationRuleMatches(before ConstraintEval, capability string) bool {
	return before.RuleID != "" && before.CapabilityID != "" && capability == before.CapabilityID
}

func remediationEvaluationObjectsValid(objectRefs []string) bool {
	return len(objectRefs) != 0 && uniqueNonempty(objectRefs)
}

func matchingVerificationEvaluation(before ConstraintEval, verifyEvals []ConstraintEval) string {
	matched := 0
	for _, after := range verifyEvals {
		if !sameVerificationRuleAndObjects(before, after) {
			continue
		}
		matched++
		if after.Relation != "compatible" {
			return "相同规则包检查项目和对象的结果仍不一致，不能关闭"
		}
	}
	if matched != 1 {
		return "复核结果没有唯一匹配原风险的规则包检查项目和对象，不能关闭"
	}
	return ""
}

func sameVerificationRuleAndObjects(before, after ConstraintEval) bool {
	return after.RuleID == before.RuleID && after.RuleVersion == before.RuleVersion &&
		after.CapabilityID == before.CapabilityID && sameStringSet(before.ObjectRefs, after.ObjectRefs)
}
