// File metadata (manifest mirror):
// Purpose: Plans the scoped agent run: builds planner input, requests and validates the planner output, guards it against scope, capability and mandatory-gap constraints, and falls back when no planner is available.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-26
// Updated: 2026-11-26
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package agentflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"contractaudit/internal/execution/steps"
)

func (r *Runtime) plan(ctx context.Context, state *execution) (*execution, error) {
	input, err := r.plannerInputForRun(ctx, state)
	if err != nil {
		return state, err
	}
	var plan Plan
	var observation PlannerObservation
	var plannerErr error
	started := r.config.Clock()
	observedPlanner := false
	_, observedPlanner = r.config.Planner.(ObservedPlanner)
	modelPlanner := r.config.PlannerConfiguration.Mode == ModeModelFixture || r.config.PlannerConfiguration.Mode == ModeModelLive
	var identity steps.Identity
	if r.config.StepJournal != nil {
		identity, err = r.plannerStepIdentity(state, input)
		if err != nil {
			return state, err
		}
		record, execute, beginErr := r.config.StepJournal.Begin(ctx, identity)
		if beginErr != nil {
			return state, beginErr
		}
		if err := record.Validate(); err != nil {
			return state, errors.Join(steps.ErrCorrupt, err)
		}
		switch record.Status {
		case steps.StatusSucceeded:
			if execute || record.ObservedAt == nil || json.Unmarshal(record.Payload, &plan) != nil || plan.Calls == nil {
				return state, steps.ErrCorrupt
			}
			state.recordRestoredPlannerUsage(record)
			if err := state.eventAt("planner_reused", "", "", "persisted_plan_reused", 0, "", "", *record.ObservedAt); err != nil {
				return state, err
			}
		case steps.StatusFailed:
			if execute || record.ObservedAt == nil {
				return state, steps.ErrCorrupt
			}
			state.recordRestoredPlannerUsage(record)
			plannerErr = plannerErrorFromStepFailure(record.FailureCode)
			if err := state.eventAt("planner_failure_reused", "", "", record.FailureCode, 0, "", "", *record.ObservedAt); err != nil {
				return state, err
			}
		case steps.StatusAmbiguous:
			if execute {
				return state, steps.ErrCorrupt
			}
			state.recordRestoredPlannerUsage(record)
			state.termination = "step_result_ambiguous"
			if err := state.event("step_ambiguous", "", "", record.FailureCode, 0); err != nil {
				return state, err
			}
			return state, steps.ErrAmbiguous
		case steps.StatusStarted:
			if !execute {
				return state, steps.ErrAmbiguous
			}
			plan, observation, plannerErr = r.requestPlan(ctx, state, input)
			if ctx.Err() != nil {
				return state, ctx.Err()
			}
			usage := plannerStepUsage(observation, observedPlanner, modelPlanner)
			observedAt := r.config.Clock().UTC()
			outcome := steps.Outcome{ObservedAt: observedAt, ElapsedMS: elapsedMS(started, observedAt), CallsConsumed: 1, Usage: usage}
			if plannerErr != nil {
				failureCode, persist := plannerStepFailureCode(plannerErr)
				if !persist {
					return state, plannerErr
				}
				outcome.Status, outcome.FailureCode = steps.StatusFailed, failureCode
			} else {
				outcome.Status = steps.StatusSucceeded
				outcome.Payload, err = json.Marshal(plan)
				if err != nil {
					return state, err
				}
			}
			if err := r.finishStep(ctx, identity, outcome); err != nil {
				return state, err
			}
			state.recordPlannerStepUsage(usage, outcome.CallsConsumed)
		default:
			return state, steps.ErrCorrupt
		}
	} else {
		plan, observation, plannerErr = r.requestPlan(ctx, state, input)
		state.recordPlannerStepUsage(plannerStepUsage(observation, observedPlanner, modelPlanner), 1)
	}
	err = plannerErr
	recordKnowledgePlanningRound(state, input, err)
	if ctx.Err() != nil {
		return state, ctx.Err()
	}
	if err != nil {
		plan, err = r.fallbackPlan(ctx, state, input, err)
		if err != nil {
			return state, err
		}
	}
	state.report.Plan = plan
	if err := state.event("plan", "", "", "candidate_plan", 0); err != nil {
		return state, err
	}
	return state, nil
}

func (r *Runtime) finishStep(ctx context.Context, identity steps.Identity, outcome steps.Outcome) error {
	if r.config.StepJournal == nil {
		return nil
	}
	if err := r.config.StepJournal.Finish(ctx, identity, outcome); err != nil {
		return errors.Join(steps.ErrPersistence, err)
	}
	return nil
}

func plannerStepFailureCode(err error) (string, bool) {
	if errors.Is(err, ErrPlan) {
		return "invalid_model_plan", true
	}
	if errors.Is(err, ErrDenied) || errors.Is(err, ErrPlanningAuthorization) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "", false
	}
	return "planner_unavailable", true
}

func plannerErrorFromStepFailure(code string) error {
	switch code {
	case "invalid_model_plan":
		return ErrPlan
	case "planner_unavailable":
		return errPlannerUnavailable
	default:
		return steps.ErrCorrupt
	}
}

func (r *Runtime) plannerInputForRun(ctx context.Context, state *execution) (PlanInput, error) {
	if r.config.AuthorizePlanning != nil {
		if err := r.config.AuthorizePlanning(ctx); err != nil {
			return PlanInput{}, fmt.Errorf("%w: %w", ErrPlanningAuthorization, err)
		}
	}
	input := state.plannerInput(r.config.MaxCalls - state.report.ToolCalls)
	state.plannerKnowledge = make(map[KnowledgeIdentity]bool, len(input.Knowledge))
	for _, ref := range input.Knowledge {
		state.plannerKnowledge[KnowledgeIdentity{KnowledgeID: ref.KnowledgeID, VersionID: ref.VersionID, ContentSHA256: ref.ContentSHA256}] = true
	}
	for _, spec := range r.specs {
		if slices.Contains(input.Scope, spec.Domain) {
			spec.Capabilities = slices.Clone(spec.Capabilities)
			input.Tools = append(input.Tools, spec)
		}
	}
	return input, nil
}

func (r *Runtime) requestPlan(ctx context.Context, _ *execution, input PlanInput) (Plan, PlannerObservation, error) {
	if observedPlanner, ok := r.config.Planner.(ObservedPlanner); ok {
		return observedPlanner.PlanObserved(ctx, input)
	}
	plan, err := r.config.Planner.Plan(ctx, input)
	return plan, PlannerObservation{}, err
}

func recordKnowledgePlanningRound(state *execution, input PlanInput, err error) {
	selection := state.request.KnowledgeSelection
	if selection == nil {
		return
	}
	round := KnowledgePlanningRound{Round: state.round, ReferencesProvided: []KnowledgeIdentity{}, ReadObservationsProvided: []KnowledgeReadIdentity{}, Outcome: "returned"}
	if err != nil {
		round.Outcome = "failed"
	}
	for _, ref := range input.Knowledge {
		round.ReferencesProvided = append(round.ReferencesProvided, KnowledgeIdentity{KnowledgeID: ref.KnowledgeID, VersionID: ref.VersionID, ContentSHA256: ref.ContentSHA256})
	}
	for _, observation := range input.KnowledgeObservations {
		round.ReadObservationsProvided = append(round.ReadObservationsProvided, observation.KnowledgeReadIdentity)
	}
	selection.PlannerRounds = append(selection.PlannerRounds, round)
}

func (r *Runtime) fallbackPlan(ctx context.Context, state *execution, input PlanInput, plannerErr error) (Plan, error) {
	if errors.Is(plannerErr, ErrPlan) {
		state.termination = "guard_rejected"
		if err := state.event("plan_rejected", "", "", "invalid_model_plan", 0); err != nil {
			return Plan{}, err
		}
		return Plan{}, ErrPlan
	}
	state.report.FallbackUsed = true
	if err := state.event("planner_fallback", "", "", "planner_unavailable", 0); err != nil {
		return Plan{}, err
	}
	plan, _ := (ScopePlanner{}).Plan(ctx, input)
	return plan, nil
}

func (r *Runtime) guard(_ context.Context, state *execution) (*execution, error) {
	calls := state.report.Plan.Calls
	r.recordCurrentRoundCalls(state, calls)
	active := activeGapIDs(state.activeGaps)
	if !validPlanGuardEnvelope(r, state, calls) {
		return rejectGuardPlan(state, "", "", "", "allowlist_scope_or_budget")
	}
	seen := make(map[string]bool, len(calls))
	for _, call := range calls {
		if !validGuardedCall(r, state, call, active, seen) {
			return rejectGuardPlan(state, call.ToolID, call.Domain, call.GapID, "allowlist_scope_or_budget")
		}
		seen[call.GapID] = true
	}
	if mandatoryGapPriorityViolation(r, state, calls, seen) {
		return rejectGuardPlan(state, "", "", "", "mandatory_gap_not_prioritized")
	}
	if err := state.event("plan_accepted", "", "", "all_calls_validated_before_execution", 0); err != nil {
		return state, err
	}
	return state, nil
}

func (r *Runtime) recordCurrentRoundCalls(state *execution, calls []Call) {
	index := len(state.report.Rounds) - 1
	if index >= 0 {
		state.report.Rounds[index].Calls = r.plannedCalls(state, calls)
	}
}

func activeGapIDs(gaps []Gap) map[string]bool {
	active := make(map[string]bool, len(gaps))
	for _, gap := range gaps {
		active[gap.ID] = true
	}
	return active
}

func validPlanGuardEnvelope(runtime *Runtime, state *execution, calls []Call) bool {
	return calls != nil && state.report.ToolCalls+len(calls)+len(state.report.Plan.KnowledgeReads) <= runtime.config.MaxCalls && runtime.validateKnowledgeReads(state) == nil
}

func validGuardedCall(runtime *Runtime, state *execution, call Call, active, seen map[string]bool) bool {
	spec, exists := runtime.specByID[call.ToolID]
	gap, known := state.gaps[call.GapID]
	return exists && known && active[call.GapID] && !seen[call.GapID] && validCallRetryEvidence(state, call, gap) &&
		validCallScope(spec, gap, call, state.request.Scope) && validCallReason(call.Reason)
}

func validCallRetryEvidence(state *execution, call Call, gap Gap) bool {
	priorEvidenceCount, wasCalled := state.callEvidenceCounts[call.GapID+"\x00"+call.ToolID]
	return !wasCalled || len(state.gapEvidenceIDs[gap.ID]) > priorEvidenceCount
}

func validCallScope(spec ToolSpec, gap Gap, call Call, scope []Domain) bool {
	return slices.Contains(scope, call.Domain) && spec.Domain == call.Domain &&
		slices.Contains(spec.Capabilities, gap.Capability) && gap.Domain == call.Domain
}

func validCallReason(reason string) bool {
	return strings.TrimSpace(reason) != "" && len(reason) <= 1024
}

func mandatoryGapPriorityViolation(runtime *Runtime, state *execution, calls []Call, seen map[string]bool) bool {
	for _, gap := range state.activeGaps {
		if !mandatoryGapNeedsCall(runtime, state, gap, seen) {
			continue
		}
		for _, call := range calls {
			if !state.gaps[call.GapID].Mandatory {
				return true
			}
		}
	}
	return false
}

func mandatoryGapNeedsCall(runtime *Runtime, state *execution, gap Gap, seen map[string]bool) bool {
	if !gap.Mandatory || seen[gap.ID] {
		return false
	}
	for _, spec := range runtime.specs {
		priorEvidenceCount, wasCalled := state.callEvidenceCounts[gap.ID+"\x00"+spec.ID]
		newEvidence := len(state.gapEvidenceIDs[gap.ID]) > priorEvidenceCount
		if spec.Domain == gap.Domain && slices.Contains(spec.Capabilities, gap.Capability) && (!wasCalled || newEvidence) {
			return true
		}
	}
	return false
}

func rejectGuardPlan(state *execution, tool string, domain Domain, gapID, code string) (*execution, error) {
	state.termination = "guard_rejected"
	var err error
	if tool == "" {
		err = state.event("plan_rejected", "", "", code, 0)
	} else {
		err = state.eventCall("plan_rejected", tool, domain, code, 0, "", gapID)
	}
	if err != nil {
		return state, err
	}
	return state, ErrPlan
}
