// File metadata (manifest mirror):
// Purpose: Validates frozen terminal execution records for completeness, inputs and outputs, and rule-pack conformance.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	executionModel "contractaudit/internal/execution/model"
	"contractaudit/internal/fault"
	"contractaudit/internal/rulepack"
)

func (s *Store) validateFrozenTerminalAttempt(st state, caseItem Case, runID, attemptID string) (Run, Attempt, AttemptInput, rulepack.Manifest, error) {
	run, attempt, err := terminalRunAndAttempt(st, caseItem, runID, attemptID)
	if err != nil {
		return Run{}, Attempt{}, AttemptInput{}, rulepack.Manifest{}, err
	}
	if err := requireFrozenAttemptHashes(attempt); err != nil {
		return Run{}, Attempt{}, AttemptInput{}, rulepack.Manifest{}, err
	}
	input, ok := st.attemptInput(attemptID)
	if !ok || input.RunID != runID || input.AttemptID != attemptID || input.InputHash != *attempt.InputHash {
		return Run{}, Attempt{}, AttemptInput{}, rulepack.Manifest{}, fault.Conflict("这次执行保存的输入不存在或编号不匹配")
	}
	if !frozenAttemptInputMatches(st, runID, attemptID, input) {
		return Run{}, Attempt{}, AttemptInput{}, rulepack.Manifest{}, fault.Conflict("这次执行保存的输入未通过完整性校验")
	}
	manifest, err := s.validateFrozenAttemptOutput(st, caseItem, runID, attemptID, attempt, input)
	if err != nil {
		return Run{}, Attempt{}, AttemptInput{}, rulepack.Manifest{}, err
	}
	return run, attempt, input, manifest, nil
}

func (s *Store) validateFrozenAttemptOutput(st state, caseItem Case, runID, attemptID string, attempt Attempt, input AttemptInput) (rulepack.Manifest, error) {
	if err := s.verifyFrozenDocuments(st, input.Documents); err != nil {
		return rulepack.Manifest{}, fault.Conflict("这次执行使用的原件或解析结果编号未通过校验")
	}
	reviewDigest, err := s.agentReviewDigestFor(caseItem.TenantID, caseItem.OwnerOrgID, attemptID)
	if err != nil {
		return rulepack.Manifest{}, fault.Conflict("这次执行的智能审查记录未通过校验")
	}
	if !frozenAttemptOutputMatches(st, runID, attemptID, attempt, reviewDigest) {
		return rulepack.Manifest{}, fault.Conflict("这次执行的规则结果摘要未通过校验")
	}
	manifest, err := validateRemediationRulePack(attempt, caseItem)
	if err != nil {
		return rulepack.Manifest{}, fault.Conflict("之前的执行记录缺少有效的规则包记录")
	}
	return manifest, nil
}

func frozenAttemptOutputMatches(st state, runID, attemptID string, attempt Attempt, reviewDigest string) bool {
	outputHash, err := attemptOutputHash(st, runID, attemptID, reviewDigest)
	return err == nil && outputHash == *attempt.OutputHash
}

func terminalRunAndAttempt(st state, caseItem Case, runID, attemptID string) (Run, Attempt, error) {
	run, ok := st.runByID(runID)
	if !ok || !executionModel.RunMatchesCase(run, caseItem.ID) {
		return Run{}, Attempt{}, fault.Conflict("执行记录不存在，或不属于当前案件")
	}
	attempt, ok := st.attemptByID(attemptID)
	if !ok || !executionModel.AttemptTerminalForRun(attempt, runID) {
		return Run{}, Attempt{}, fault.Conflict("这次执行尚未形成可比较的最终证据")
	}
	return run, attempt, nil
}

func requireFrozenAttemptHashes(attempt Attempt) error {
	if !executionModel.HasFrozenAttemptHashes(attempt) {
		return fault.Conflict("之前的执行记录缺少保存的输入或输出编号")
	}
	return nil
}

func frozenAttemptInputMatches(st state, runID, attemptID string, input AttemptInput) bool {
	snapshot := st.snapshotOf(runID)
	inputHash, err := frozenInputHash(snapshot, input.Documents)
	return err == nil && inputHash == input.InputHash && frozenInputMatchesSnapshot(snapshot, input.Documents) &&
		attemptSelectionsMatchFrozen(st.parseSelectionsForAttempt(attemptID), input.Documents)
}

func validateRemediationRulePack(attempt Attempt, caseItem Case) (rulepack.Manifest, error) {
	return executionModel.FrozenRulePack(attempt, executionModel.FrozenRulePackScope{TenantID: caseItem.TenantID, BusinessLine: caseItem.BusinessLine, Scenario: caseItem.Scenario, ContractType: caseItem.ContractType})
}

func ruleCapabilities(manifest rulepack.Manifest) map[string]string {
	out := make(map[string]string, len(manifest.Rules))
	for _, rule := range manifest.Rules {
		out[rule.RuleID] = rule.CapabilityID
	}
	return out
}

func evaluationsForFinding(st state, runID, attemptID, findingID string) ([]ConstraintEval, bool) {
	var found []ConstraintEval
	for _, evaluation := range st.evaluationsForAttempt(runID, attemptID) {
		if evaluation.FindingID == findingID {
			found = append(found, evaluation)
		}
	}
	return found, len(found) != 0
}
