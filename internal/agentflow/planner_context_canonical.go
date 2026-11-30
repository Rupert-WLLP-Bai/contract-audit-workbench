// File metadata (manifest mirror):
// Purpose: Canonical evaluation status projection, evidence availability and check reuse/reconciliation.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package agentflow

func (state *execution) canonicalEvaluationStatus(evaluation CanonicalEvaluation) (string, string) {
	status := canonicalProjectionStatus(evaluation.Relation)
	if canonicalResultNeedsEvidence(status) && !state.canonicalEvidenceAvailable(evaluation.EvidenceIDs) {
		return "unknown", "canonical_evidence_unavailable"
	}
	if status != "completed" && status != "not_applicable" && evaluation.ReasonCode == "" {
		return status, "canonical_result_incomplete"
	}
	return status, evaluation.ReasonCode
}

func canonicalResultNeedsEvidence(status string) bool {
	return status == "completed" || status == "not_applicable"
}

func (state *execution) canonicalEvidenceAvailable(ids []string) bool {
	if len(ids) == 0 {
		return false
	}
	for _, id := range ids {
		found := false
		for _, evidence := range state.request.Evidence {
			if evidence.ID == id {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// Only an unambiguous canonical result with frozen source identities can
// discharge an exactly matching gap without a duplicate read-only tool call.
func (state *execution) reuseCanonicalChecks() {
	for _, gap := range state.request.Gaps {
		var selected *CanonicalEvaluation
		matches := 0
		for i := range state.request.CanonicalEvaluations {
			evaluation := &state.request.CanonicalEvaluations[i]
			if evaluation.Domain == gap.Domain && evaluation.CapabilityID == gap.Capability {
				matches++
				selected = evaluation
			}
		}
		if matches != 1 {
			continue
		}
		status, _ := state.canonicalEvaluationStatus(*selected)
		if status != "completed" && status != "not_applicable" {
			continue
		}
		state.gapStates[gap.ID] = "resolved"
		state.resolved[gap.ID] = true
	}
}

func (state *execution) reconcileCanonicalChecks() {
	for _, gap := range state.request.Gaps {
		var selected *CanonicalEvaluation
		matches := 0
		for i := range state.request.CanonicalEvaluations {
			evaluation := &state.request.CanonicalEvaluations[i]
			if evaluation.Domain == gap.Domain && evaluation.CapabilityID == gap.Capability {
				matches++
				selected = evaluation
			}
		}
		if matches == 0 {
			continue
		}
		if matches > 1 {
			state.resolved[gap.ID] = false
			state.gapStates[gap.ID] = "unknown:multiple_canonical_results_require_review"
			continue
		}
		status, reason := state.canonicalEvaluationStatus(*selected)
		if status != "completed" && status != "not_applicable" {
			state.resolved[gap.ID] = false
			state.gapStates[gap.ID] = status + ":" + reason
		}
	}
}
