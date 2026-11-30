// File metadata (manifest mirror):
// Purpose: Validation and acceptance of prior-round tool results into the execution state.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package agentflow

import (
	"context"
	"slices"
)

// Revalidate earlier outputs and account for every prior call. The execution
// owner supplies the complete earlier-round list and its original order.
func (r *Runtime) validatePriorToolResults(ctx context.Context, request Request) error {
	if !validPriorObservationSummary(request, r.config.MaxCalls) {
		return ErrInput
	}
	if len(request.PriorObservations) == 0 {
		return nil
	}
	gaps := make(map[string]Gap, len(request.Gaps))
	for _, gap := range request.Gaps {
		gaps[gap.ID] = gap
	}
	lastRound := 0
	minimumEvents := 0
	seen := map[string]bool{}
	for _, result := range request.PriorObservations {
		previousRound, eventCount, err := r.validateOnePriorObservation(ctx, request, result, gaps, lastRound, seen)
		if err != nil {
			return err
		}
		lastRound = previousRound
		minimumEvents += eventCount
	}
	if request.PriorEventCount < minimumEvents {
		return ErrInput
	}
	return nil
}

func validPriorObservationSummary(request Request, maxCalls int) bool {
	if len(request.PriorObservations) > maxCalls {
		return false
	}
	if len(request.PriorObservations) == 0 {
		return request.PriorEventCount >= 0 && request.PriorEventCount <= 1024 &&
			(request.PriorElapsedMS == nil || *request.PriorElapsedMS >= 0)
	}
	return request.PriorEventCount > 0 && request.PriorEventCount <= 1024 && request.PriorElapsedMS != nil && *request.PriorElapsedMS >= 0
}

func (r *Runtime) validateOnePriorObservation(ctx context.Context, request Request, result PriorToolResult, gaps map[string]Gap, lastRound int, seen map[string]bool) (int, int, error) {
	if err := ctx.Err(); err != nil {
		return lastRound, 0, err
	}
	gap, exists := gaps[result.GapID]
	if !validPriorObservationIdentity(r, result, gap, exists, lastRound) {
		return lastRound, 0, ErrInput
	}
	call := Call{ToolID: result.ToolID, GapID: result.GapID}
	id := stableCallID(request.RequestID, result.Round, call)
	if seen[id] {
		return lastRound, 0, ErrInput
	}
	seen[id] = true
	events := 2 // tool_started and a terminal event
	if result.Round != lastRound {
		events += 2
	}
	observationEvents, err := validatePriorObservationOutcome(ctx, request, result, gap)
	if err != nil {
		return lastRound, 0, err
	}
	return result.Round, events + observationEvents, nil
}

func validatePriorObservationOutcome(ctx context.Context, request Request, result PriorToolResult, gap Gap) (int, error) {
	if result.FailureCode != "" {
		if !capabilityID.MatchString(result.FailureCode) || len(result.Findings) != 0 {
			return 0, ErrInput
		}
		return 0, nil
	}
	if err := validateFindings(ctx, result.Findings, gap.Domain, gap.Capability, request.Evidence); err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, ErrInput
	}
	return 1, nil // successful calls also emit tool_observed
}

func validPriorObservationIdentity(runtime *Runtime, result PriorToolResult, gap Gap, exists bool, lastRound int) bool {
	spec, registered := runtime.specByID[result.ToolID]
	return exists && registered && result.ToolVersion == spec.Version && spec.Domain == gap.Domain &&
		slices.Contains(spec.Capabilities, gap.Capability) && result.Round >= 1 && result.Round <= runtime.config.MaxRounds &&
		result.Round >= lastRound && result.Round <= lastRound+1
}

func (state *execution) acceptPriorToolResults() (int, error) {
	lastRound := 0
	for _, result := range state.request.PriorObservations {
		lastRound = result.Round
		state.round = result.Round
		gap := state.gaps[result.GapID]
		call := Call{ToolID: result.ToolID, GapID: result.GapID, Domain: gap.Domain}
		callID := stableCallID(state.request.RequestID, result.Round, call)
		pair := result.GapID + "\x00" + result.ToolID
		if result.FailureCode != "" {
			state.gapStates[result.GapID] = "unknown:" + result.FailureCode
		} else {
			findings := cloneFindings(result.Findings)
			clearUnverifiedLocations(findings)
			if err := state.validateFactConsistency(findings); err != nil {
				return 0, ErrInput
			}
			state.recordToolObservations(call, callID, findings)
			// A supplied result has no fresh comparator execution in this runtime.
			markClaimsUnverified(findings)
			if err := state.recordFindings(result.GapID, findings); err != nil {
				return 0, err
			}
			state.gapStates[result.GapID], _ = gapOutcome(findings)
		}
		state.callEvidenceCounts[pair] = len(state.gapEvidenceIDs[result.GapID])
		state.previousCallByPair[pair] = PriorCall{ToolID: result.ToolID, GapID: result.GapID}
	}
	state.report.ToolCalls = len(state.request.PriorObservations)
	state.round = 0
	return lastRound, nil
}
