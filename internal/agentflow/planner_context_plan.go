// File metadata (manifest mirror):
// Purpose: Planner input construction: gaps, mandatory checks, knowledge references, facts, observations and field clipping.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package agentflow

import (
	"slices"
	"unicode/utf8"
)

func clipPlannerField(value string, limit int) (string, bool) {
	if len(value) <= limit {
		return value, false
	}
	end := limit
	for end > 0 && !utf8.ValidString(value[:end]) {
		end--
	}
	return value[:end], true
}

func (state *execution) planningGaps() []Gap {
	remaining := state.remainingGaps()
	out := make([]Gap, 0, min(len(remaining), maxPlanningGaps))
	for _, mandatory := range []bool{true, false} {
		for _, gap := range remaining {
			if gap.Mandatory == mandatory && len(out) < maxPlanningGaps {
				out = append(out, gap)
			}
		}
	}
	return out
}

func (state *execution) plannerInput(remainingCalls int) PlanInput {
	input := basePlannerInput(state, remainingCalls)
	appendPlannerGaps(&input, state)
	appendMandatoryChecks(&input, state)
	appendPlannerKnowledgeReferences(&input, state)
	appendPlannerFacts(&input, state)
	appendPlannerObservations(&input, state)
	return input
}

func basePlannerInput(state *execution, remainingCalls int) PlanInput {
	input := PlanInput{Scope: slices.Clone(state.request.Scope), Gaps: slices.Clone(state.activeGaps),
		PreviouslyCalled: state.plannerHistory(), RemainingCalls: remainingCalls,
		Knowledge: []KnowledgeReference{}, VerifiedFacts: []PlannerFact{}, MandatoryChecks: []MandatoryCheck{}, Observations: []ToolObservation{}}
	if selection := state.request.KnowledgeSelection; selection != nil {
		input.KnowledgePolicyStatus = selection.PolicyStatus
		input.KnowledgePolicyReason = selection.PolicyReason
		input.Truncation.KnowledgeOmitted = selection.Budget.OptionalOmitted + selection.Budget.AcceptanceOmitted
	}
	if state.knowledgeReaderEnabled && state.request.KnowledgeSelection != nil && state.request.KnowledgeSelection.SnapshotSHA256 != "" {
		input.KnowledgeReadBudget = &KnowledgeReadBudget{Remaining: min(remainingCalls, KnowledgeReadMaxCalls-state.knowledgeReadCalls),
			MaxRunes: KnowledgeReadMaxRunes, MaxBytes: KnowledgeReadMaxBytes}
		input.KnowledgeObservations = slices.Clone(state.knowledgeObservations)
	}
	return input
}

func appendPlannerGaps(input *PlanInput, state *execution) {
	for i := range input.Gaps {
		question, truncated := clipPlannerField(input.Gaps[i].Question, maxPlannerFieldBytes)
		input.Gaps[i].Question = question
		input.Gaps[i].QuestionTruncated = truncated
		input.Truncation.FieldsTruncated = input.Truncation.FieldsTruncated || truncated
	}
}

func appendMandatoryChecks(input *PlanInput, state *execution) {
	for _, gap := range state.request.Gaps {
		if !gap.Mandatory {
			continue
		}
		status, reason := projectedGapState(state.gapStates[gap.ID])
		input.MandatoryChecks = append(input.MandatoryChecks, MandatoryCheck{
			GapID: gap.ID, Domain: gap.Domain, Capability: gap.Capability, Status: status, Reason: reason,
		})
	}
	for _, evaluation := range state.request.CanonicalEvaluations {
		if !evaluation.Mandatory || !slices.Contains(state.request.Scope, evaluation.Domain) {
			continue
		}
		status, reason := state.canonicalEvaluationStatus(evaluation)
		input.MandatoryChecks = append(input.MandatoryChecks, MandatoryCheck{GapID: evaluation.ID, Domain: evaluation.Domain,
			Capability: evaluation.CapabilityID, Status: status, Reason: reason})
	}
	if slices.Contains(state.request.Scope, Compliance) {
		input.MandatoryChecks = append(input.MandatoryChecks, knowledgePolicyChecks(state.request.KnowledgeSelection)...)
	}
}

func appendPlannerKnowledgeReferences(input *PlanInput, state *execution) {
	// Required references precede optional ones; the input order within each
	// group is frozen and therefore provides a deterministic tie-break.
	for _, required := range []bool{true, false} {
		for _, ref := range state.request.Knowledge {
			if ref.Required != required {
				continue
			}
			if omitOptionalReference(input, required) {
				continue
			}
			input.Knowledge = append(input.Knowledge, clipKnowledgeReference(ref, &input.Truncation))
		}
	}
}

func omitOptionalReference(input *PlanInput, required bool) bool {
	if required || len(input.Knowledge) < maxPlannerReferences {
		return false
	}
	input.Truncation.KnowledgeOmitted++
	return true
}

func clipKnowledgeReference(ref KnowledgeReference, truncation *PlannerContextTruncation) KnowledgeReference {
	fields := []*string{&ref.Applicability, &ref.Exclusions, &ref.CheckAction, &ref.MinimumEvidence,
		&ref.Counterexamples, &ref.SemanticChecks, &ref.SourceSpans}
	if ref.Kind != "playbook" || !ref.Required {
		fields = append([]*string{&ref.Summary}, fields...)
	}
	ref.Truncated = clipPlannerReferenceFields(fields) || ref.Truncated
	truncation.FieldsTruncated = truncation.FieldsTruncated || ref.Truncated
	return ref
}

func clipPlannerReferenceFields(fields []*string) bool {
	truncated := false
	for _, field := range fields {
		value, clipped := clipPlannerField(*field, maxPlannerFieldBytes)
		*field = value
		truncated = truncated || clipped
	}
	return truncated
}

func appendPlannerFacts(input *PlanInput, state *execution) {
	factIDs := make([]string, 0, len(state.verifiedFactsByID))
	for id := range state.verifiedFactsByID {
		factIDs = append(factIDs, id)
	}
	slices.Sort(factIDs)
	for _, id := range factIDs {
		if len(input.VerifiedFacts) == maxPlannerFacts {
			input.Truncation.FactsOmitted++
			continue
		}
		verified := state.verifiedFactsByID[id]
		fact, citation := verified.Fact, verified.Fact.Citation
		value, clipped := clipPlannerField(fact.Value, maxPlannerValueBytes)
		input.Truncation.FieldsTruncated = input.Truncation.FieldsTruncated || clipped
		input.VerifiedFacts = append(input.VerifiedFacts, PlannerFact{GapID: verified.GapID, Domain: verified.Domain,
			FactID: fact.ID, Type: fact.Type, Value: value, Unit: fact.Unit, Currency: fact.Currency,
			EvidenceID: citation.EvidenceID, Version: citation.Version, Start: citation.Start, End: citation.End, Truncated: clipped})
	}
}

func appendPlannerObservations(input *PlanInput, state *execution) {
	for _, observation := range state.toolObservations {
		observation.FactIDs = slices.Clone(observation.FactIDs)
		observation.EvidenceIDs = slices.Clone(observation.EvidenceIDs)
		input.Observations = append(input.Observations, observation)
	}
	input.Truncation.ObservationsOmitted = state.omittedObservations
	for _, observation := range input.Observations {
		input.Truncation.FieldsTruncated = input.Truncation.FieldsTruncated || observation.Truncated
	}
}
