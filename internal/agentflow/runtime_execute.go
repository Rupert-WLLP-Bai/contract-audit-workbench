// File metadata (manifest mirror):
// Purpose: Executes planned tool calls and knowledge reads through the bounded tool node: begins, runs and finishes calls, records steps, events and findings, and reports gap outcomes.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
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
	"sort"
	"strings"
	"time"

	"contractaudit/internal/access"
	"contractaudit/internal/execution/steps"

	"github.com/cloudwego/eino/schema"
)

func (r *Runtime) execute(ctx context.Context, state *execution) (*execution, error) {
	if err := r.executeKnowledgeReads(ctx, state); err != nil {
		return state, err
	}
	for _, call := range state.report.Plan.Calls {
		stop, err := r.executeToolCall(ctx, state, call)
		if err != nil {
			return state, err
		}
		if stop {
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return state, err
	}
	return state, nil
}

func (r *Runtime) executeToolCall(ctx context.Context, state *execution, call Call) (bool, error) {
	callID := stableCallID(state.request.RequestID, state.round, call)
	input := state.toolInput(call)
	var identity steps.Identity
	var stepRecord steps.Record
	execute := true
	if r.config.StepJournal != nil {
		var err error
		identity, err = r.toolStepIdentity(state, call, callID, input)
		if err != nil {
			return false, err
		}
		stepRecord, execute, err = r.config.StepJournal.Begin(ctx, identity)
		if err != nil {
			return false, err
		}
		if err := stepRecord.Validate(); err != nil {
			return false, errors.Join(steps.ErrCorrupt, err)
		}
		switch stepRecord.Status {
		case steps.StatusSucceeded:
			if execute || stepRecord.ObservedAt == nil {
				return false, steps.ErrCorrupt
			}
			state.report.ToolCalls += stepRecord.CallsConsumed
			if !r.reviewAccessAllowed(state) {
				return false, ErrDenied
			}
			var findings []Finding
			if err := json.Unmarshal(stepRecord.Payload, &findings); err != nil || findings == nil {
				return false, errors.Join(steps.ErrCorrupt, err)
			}
			returnedBytes, err := r.validateToolResult(ctx, state, call, findings)
			if err != nil {
				return false, errors.Join(steps.ErrCorrupt, err)
			}
			if err := r.acceptToolResult(state, call, callID, findings, stepRecord.ElapsedMS, *stepRecord.ObservedAt, true); err != nil {
				return false, err
			}
			return false, r.finishToolSuccess(state, call, callID, stepRecord.ElapsedMS, *stepRecord.ObservedAt, findings, returnedBytes, true)
		case steps.StatusFailed:
			if execute || stepRecord.ObservedAt == nil || stepRecord.FailureCode == "authorization_revoked_after_tool" || stepRecord.FailureCode == "cancelled_or_deadline" {
				return false, steps.ErrCorrupt
			}
			state.report.ToolCalls += stepRecord.CallsConsumed
			state.termination = "step_result_failed"
			state.gapStates[call.GapID] = "unknown:" + stepRecord.FailureCode
			state.domain(call.Domain).Status = "partial"
			state.updatePlannedCall(callID, "failed", stepRecord.FailureCode, nil)
			pair := call.GapID + "\x00" + call.ToolID
			state.callEvidenceCounts[pair] = len(state.gapEvidenceIDs[call.GapID])
			state.previousCallByPair[pair] = PriorCall{ToolID: call.ToolID, GapID: call.GapID}
			if err := state.eventAt("step_failure_reused", call.ToolID, call.Domain, stepRecord.FailureCode, 0, callID, call.GapID, *stepRecord.ObservedAt); err != nil {
				return false, err
			}
			return false, errors.Join(steps.ErrPriorFailure, fmt.Errorf("previous tool step %s failed", callID))
		case steps.StatusAmbiguous:
			if execute {
				return false, steps.ErrCorrupt
			}
			state.report.ToolCalls += stepRecord.CallsConsumed
			state.termination = "step_result_ambiguous"
			state.gapStates[call.GapID] = "unknown:step_result_ambiguous"
			state.domain(call.Domain).Status = "partial"
			state.updatePlannedCall(callID, "failed", "step_result_ambiguous", nil)
			pair := call.GapID + "\x00" + call.ToolID
			state.callEvidenceCounts[pair] = len(state.gapEvidenceIDs[call.GapID])
			state.previousCallByPair[pair] = PriorCall{ToolID: call.ToolID, GapID: call.GapID}
			if err := state.eventCall("step_ambiguous", call.ToolID, call.Domain, stepRecord.FailureCode, 0, callID, call.GapID); err != nil {
				return false, err
			}
			return false, steps.ErrAmbiguous
		case steps.StatusStarted:
			if !execute {
				return false, steps.ErrAmbiguous
			}
		default:
			return false, steps.ErrCorrupt
		}
	}
	started, err := r.beginToolCall(ctx, state, call, callID)
	if err != nil {
		return false, err
	}
	findings, returnedBytes, err := r.runTool(ctx, state, call, callID, input)
	if err != nil {
		if r.config.StepJournal != nil && !errors.Is(err, ErrDenied) && !errors.Is(err, context.Canceled) &&
			!errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			status, code := toolFailureStatus(err, state.termination)
			if status != "cancelled" && status != "denied" {
				observedAt := r.config.Clock().UTC()
				outcome := steps.Outcome{Status: steps.StatusFailed, FailureCode: code, ObservedAt: observedAt,
					ElapsedMS: elapsedMS(started, observedAt), CallsConsumed: 1, Usage: steps.Usage{Status: steps.UsageNotApplicable}}
				if persistErr := r.finishStep(ctx, identity, outcome); persistErr != nil {
					return false, persistErr
				}
			}
		}
		stop, failureErr := r.finishToolFailure(ctx, state, call, callID, started, err)
		if failureErr != nil {
			return false, failureErr
		}
		if errors.Is(err, ErrDenied) {
			return false, err
		}
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return stop, nil
	}
	observedAt := r.config.Clock().UTC()
	elapsed := elapsedMS(started, observedAt)
	if r.config.StepJournal != nil {
		payload, err := json.Marshal(findings)
		if err != nil {
			return false, err
		}
		outcome := steps.Outcome{Status: steps.StatusSucceeded, Payload: payload, ObservedAt: observedAt,
			ElapsedMS: elapsed, CallsConsumed: 1, Usage: steps.Usage{Status: steps.UsageNotApplicable}}
		if err := r.finishStep(ctx, identity, outcome); err != nil {
			return false, err
		}
	}
	if err := r.acceptToolResult(state, call, callID, findings, elapsed, observedAt, false); err != nil {
		return false, err
	}
	return false, r.finishToolSuccess(state, call, callID, elapsed, observedAt, findings, returnedBytes, false)
}

func (state *execution) toolInput(call Call) ToolInput {
	return ToolInput{
		TenantID: state.request.Case.TenantID, CaseID: state.request.Case.CaseID, ActorID: state.request.Principal.UserID,
		Gap: state.gaps[call.GapID], Evidence: slices.Clone(state.request.Evidence), PriorFindings: cloneFindings(state.findingsByGap[call.GapID]),
	}
}

func (r *Runtime) beginToolCall(ctx context.Context, state *execution, call Call, callID string) (time.Time, error) {
	if ctx.Err() != nil {
		state.updatePlannedCall(callID, "cancelled", "cancelled_or_deadline", nil)
		return time.Time{}, ctx.Err()
	}
	if !r.reviewAccessAllowed(state) {
		state.updatePlannedCall(callID, "denied", "authorization_revoked", nil)
		if err := state.eventCall("authorization", call.ToolID, call.Domain, "grant_expired_before_tool", 0, callID, call.GapID); err != nil {
			return time.Time{}, err
		}
		return time.Time{}, ErrDenied
	}
	if err := state.eventCall("tool_started", call.ToolID, call.Domain, "read_action_started", 0, callID, call.GapID); err != nil {
		return time.Time{}, err
	}
	state.updatePlannedCall(callID, "running", "", nil)
	return r.config.Clock(), nil
}

func (r *Runtime) reviewAccessAllowed(state *execution) bool {
	return access.Check(access.Review, state.request.Principal, state.request.Case, r.config.Clock()).Allowed
}

func (r *Runtime) runTool(ctx context.Context, state *execution, call Call, callID string, input ToolInput) ([]Finding, int, error) {
	toolCtx, cancel := context.WithTimeout(ctx, r.config.ToolTimeout)
	state.report.ToolCalls++
	toolCtx = withEinoInvocation(toolCtx, einoInvocation{toolID: call.ToolID, input: input})
	toolMessages, err := r.toolsNode.Invoke(toolCtx, schema.AssistantMessage("", []schema.ToolCall{{
		ID: callID, Type: "function", Function: schema.FunctionCall{Name: call.ToolID, Arguments: "{}"},
	}}))
	var findings []Finding
	if err == nil {
		if len(toolMessages) != 1 || toolMessages[0] == nil || toolMessages[0].Role != schema.Tool ||
			toolMessages[0].ToolCallID != callID || toolMessages[0].ToolName != call.ToolID {
			err = errors.New("read-only tools node returned an unexpected result")
		} else {
			err = json.Unmarshal([]byte(toolMessages[0].Content), &findings)
		}
	}
	if toolCtx.Err() != nil {
		err = toolCtx.Err()
	}
	cancel()
	if err == nil && !r.reviewAccessAllowed(state) {
		err = ErrDenied
	}
	if err == nil {
		err = validateFindings(ctx, findings, call.Domain, state.gaps[call.GapID].Capability, state.request.Evidence)
	}
	returnedBytes, err := validateReturnedToolFindings(state, findings, err)
	if err == nil {
		clearUnverifiedLocations(findings)
		err = state.validateFactConsistency(findings)
	}
	return findings, returnedBytes, err
}

func (r *Runtime) validateToolResult(ctx context.Context, state *execution, call Call, findings []Finding) (int, error) {
	if err := validateFindings(ctx, findings, call.Domain, state.gaps[call.GapID].Capability, state.request.Evidence); err != nil {
		return 0, err
	}
	returnedBytes, err := validateReturnedToolFindings(state, findings, nil)
	if err != nil {
		return 0, err
	}
	clearUnverifiedLocations(findings)
	if err := state.validateFactConsistency(findings); err != nil {
		return 0, err
	}
	return returnedBytes, nil
}

func (r *Runtime) acceptToolResult(state *execution, call Call, callID string, findings []Finding, durationMS int64, observedAt time.Time, replayed bool) error {
	kind, code := "tool_observed", "validated_tool_observation"
	if replayed {
		kind, code, durationMS = "tool_reused", "persisted_tool_result_reused", 0
	}
	if err := state.eventAt(kind, call.ToolID, call.Domain, code, durationMS, callID, call.GapID, observedAt); err != nil {
		return err
	}
	state.recordToolObservations(call, callID, findings)
	if !verifiedComparator(r.tools[call.ToolID]) {
		markClaimsUnverified(findings)
	}
	return state.recordFindings(call.GapID, findings)
}

func validateReturnedToolFindings(state *execution, findings []Finding, err error) (int, error) {
	if err != nil {
		return 0, err
	}
	returnedBytes := returnedEvidenceBytes(findings)
	if returnedBytes > state.evidenceBytesLeft {
		state.termination = "evidence_budget_exhausted"
		return 0, ErrEvidence
	}
	return returnedBytes, nil
}

func (r *Runtime) finishToolFailure(ctx context.Context, state *execution, call Call, callID string, started time.Time, err error) (bool, error) {
	pair := call.GapID + "\x00" + call.ToolID
	state.callEvidenceCounts[pair] = len(state.gapEvidenceIDs[call.GapID])
	state.previousCallByPair[pair] = PriorCall{ToolID: call.ToolID, GapID: call.GapID}
	status, code := toolFailureStatus(err, state.termination)
	state.gapStates[call.GapID] = "unknown:" + code
	state.domain(call.Domain).Status = "partial"
	state.updatePlannedCall(callID, status, code, nil)
	observedAt := r.config.Clock().UTC()
	if sinkErr := state.eventAt("tool_failed", call.ToolID, call.Domain, code, elapsedMS(started, observedAt), callID, call.GapID, observedAt); sinkErr != nil {
		return false, sinkErr
	}
	if errors.Is(err, ErrDenied) {
		return false, nil
	}
	if ctx.Err() != nil {
		return false, nil
	}
	return state.termination == "evidence_budget_exhausted", nil
}

func toolFailureStatus(err error, termination string) (string, string) {
	status, code := "failed", "tool_error_or_unverified_result"
	if errors.Is(err, ErrDenied) {
		return "denied", "authorization_revoked_after_tool"
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "cancelled", "cancelled_or_deadline"
	}
	if termination == "evidence_budget_exhausted" {
		code = "evidence_budget_exhausted"
	}
	return status, code
}

func (r *Runtime) finishToolSuccess(state *execution, call Call, callID string, durationMS int64, observedAt time.Time, findings []Finding, returnedBytes int, replayed bool) error {
	state.evidenceBytesLeft -= returnedBytes
	newState, resolved := gapOutcome(findings)
	if state.gapStates[call.GapID] != newState {
		state.gapStates[call.GapID] = newState
		state.roundProgress = true
	}
	if !state.resolved[call.GapID] && resolved {
		state.roundResolvedIDs = append(state.roundResolvedIDs, call.GapID)
		state.roundProgress = true
	}
	state.resolved[call.GapID] = resolved
	evidenceIDs := state.findingIDs(findings)
	pair := call.GapID + "\x00" + call.ToolID
	state.callEvidenceCounts[pair] = len(state.gapEvidenceIDs[call.GapID])
	state.previousCallByPair[pair] = PriorCall{ToolID: call.ToolID, GapID: call.GapID}
	domain := state.domain(call.Domain)
	domain.Status = completedDomainStatus(newState)
	domain.Findings = append(domain.Findings, findings...)
	state.updatePlannedCall(callID, "completed", "", evidenceIDs)
	if replayed {
		return nil
	}
	completedAt := r.config.Clock().UTC()
	if err := state.eventAt("tool_completed", call.ToolID, call.Domain, "validated_tool_result", max(durationMS, elapsedMS(observedAt, completedAt)), callID, call.GapID, completedAt); err != nil {
		state.resolved[call.GapID] = false
		state.gapStates[call.GapID] = "unknown:event_sink_failed"
		state.domain(call.Domain).Status = "partial"
		state.updatePlannedCall(callID, "failed", "event_sink_failed", nil)
		return err
	}
	return nil
}

func completedDomainStatus(gapState string) string {
	switch gapState {
	case "resolved":
		return "completed"
	default:
		return "partial"
	}
}

func (state *execution) remainingGaps() []Gap {
	out := make([]Gap, 0, len(state.request.Gaps))
	for _, gap := range state.request.Gaps {
		if !state.resolved[gap.ID] && !strings.HasPrefix(state.gapStates[gap.ID], "unsupported:") {
			out = append(out, gap)
		}
	}
	return out
}

func (state *execution) eventCall(kind, tool string, domain Domain, code string, milliseconds int64, callID, gapID string) error {
	return state.eventAt(kind, tool, domain, code, milliseconds, callID, gapID, state.clock().UTC())
}

func (state *execution) eventAt(kind, tool string, domain Domain, code string, milliseconds int64, callID, gapID string, occurredAt time.Time) error {
	sequence := len(state.report.Events) + 1
	if state.request.PriorEventCount > 0 && state.request.PriorEventCount <= 1024 {
		sequence += state.request.PriorEventCount
	}
	event := Event{EventID: "event_" + TextHash(fmt.Sprintf("%s\x00%d\x00%d\x00%s\x00%s", state.request.RequestID, sequence, state.round, kind, callID))[:24],
		Sequence: sequence, Round: state.round, Kind: kind, ToolID: tool, CallID: callID, GapID: gapID,
		Domain: domain, Code: code, DurationMS: milliseconds, OccurredAt: occurredAt.UTC()}
	state.report.Events = append(state.report.Events, event)
	if state.sink != nil {
		if err := state.sink(state.sinkContext, event); err != nil {
			state.sinkErr = errors.Join(ErrEventSink, err)
			return state.sinkErr
		}
	}
	return nil
}
func (r *Runtime) plannedCalls(state *execution, calls []Call) []PlannedCall {
	out := make([]PlannedCall, 0, len(calls))
	for _, call := range calls {
		gap := state.gaps[call.GapID]
		spec := r.specByID[call.ToolID]
		out = append(out, PlannedCall{
			CallID: stableCallID(state.request.RequestID, state.round, call), ToolID: call.ToolID,
			ToolVersion: spec.Version, Domain: call.Domain, CapabilityID: gap.Capability, GapID: call.GapID,
			Status: "planned", ReasonCode: nil, EvidenceIDs: []string{},
		})
	}
	return out
}

func stableCallID(requestID string, round int, call Call) string {
	identity := fmt.Sprintf("%s\x00%d\x00%s\x00%s", requestID, round, call.ToolID, call.GapID)
	return "call_" + TextHash(identity)[:24]
}

func (state *execution) plannerHistory() []PriorCall {
	pairs := make([]string, 0, len(state.previousCallByPair))
	for pair := range state.previousCallByPair {
		pairs = append(pairs, pair)
	}
	sort.Strings(pairs)
	out := make([]PriorCall, 0, len(pairs))
	for _, pair := range pairs {
		prior := state.previousCallByPair[pair]
		prior.NewEvidenceAvailable = len(state.gapEvidenceIDs[prior.GapID]) > state.callEvidenceCounts[pair]
		out = append(out, prior)
	}
	return out
}

func (state *execution) validateFactConsistency(findings []Finding) error {
	seen := map[string]SemanticFact{}
	for _, finding := range findings {
		for _, fact := range finding.Facts {
			if prior, exists := state.factsByID[fact.ID]; exists && prior != fact {
				return ErrEvidence
			}
			if prior, exists := seen[fact.ID]; exists && prior != fact {
				return ErrEvidence
			}
			seen[fact.ID] = fact
		}
	}
	return nil
}

func (state *execution) recordFindings(gapID string, findings []Finding) error {
	for _, finding := range findings {
		for _, citation := range finding.Citations {
			state.recordEvidenceReference(gapID, citation.EvidenceID)
		}
		for _, fact := range finding.Facts {
			if _, exists := state.factsByID[fact.ID]; exists {
				continue
			}
			state.factsByID[fact.ID] = cloneFact(fact)
			state.verifiedFactsByID[fact.ID] = VerifiedFact{GapID: gapID, Domain: finding.Domain, Fact: cloneFact(fact)}
			state.evidenceIDs[fact.ID] = true
			if state.gapEvidenceIDs[gapID] == nil {
				state.gapEvidenceIDs[gapID] = map[string]bool{}
			}
			if !state.gapEvidenceIDs[gapID][fact.ID] {
				state.gapEvidenceIDs[gapID][fact.ID] = true
				state.roundEvidenceIDs = append(state.roundEvidenceIDs, fact.ID)
				state.roundProgress = true
			}
		}
		state.findingsByGap[gapID] = append(state.findingsByGap[gapID], cloneFinding(finding))
	}
	return nil
}

// Only the built-in deterministic comparators implement the finite semantic
// checks this runtime can attest. Other read-only tools can supply validated
// observations and typed facts, but a located quote cannot verify a claim.
func verifiedComparator(tool Tool) bool {
	switch tool.(type) {
	case baselineTool, sourceFactTool:
		return true
	default:
		return false
	}
}

func markClaimsUnverified(findings []Finding) {
	for i := range findings {
		switch findings[i].Relation {
		case "compatible", "conflict", "not_applicable":
			findings[i].Relation = "unknown"
			findings[i].ReasonCode = "claim_requires_semantic_verification"
		}
	}
}

// Count retained quote and typed-value bytes, including copies returned in later
// calls. The initial frozen source text and every accepted result share one limit.
func returnedEvidenceBytes(findings []Finding) int {
	total := 0
	for _, finding := range findings {
		for _, citation := range finding.Citations {
			total += len(citation.Quote)
		}
		for _, fact := range finding.Facts {
			total += len(fact.Value) + len(fact.Unit) + len(fact.Currency) + len(fact.Citation.Quote)
		}
	}
	return total
}

func (state *execution) recordEvidenceReference(gapID, evidenceID string) {
	if state.gapEvidenceIDs[gapID] == nil {
		state.gapEvidenceIDs[gapID] = map[string]bool{}
	}
	state.evidenceIDs[evidenceID] = true
	if state.gapEvidenceIDs[gapID][evidenceID] {
		return
	}
	state.gapEvidenceIDs[gapID][evidenceID] = true
	state.roundEvidenceIDs = append(state.roundEvidenceIDs, evidenceID)
	state.roundProgress = true
}
func (state *execution) findingIDs(findings []Finding) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, finding := range findings {
		for _, citation := range finding.Citations {
			if !seen[citation.EvidenceID] {
				seen[citation.EvidenceID] = true
				out = append(out, citation.EvidenceID)
			}
		}
		for _, fact := range finding.Facts {
			if !seen[fact.ID] {
				seen[fact.ID] = true
				out = append(out, fact.ID)
			}
		}
	}
	slices.Sort(out)
	return out
}

func (state *execution) updatePlannedCall(callID, status, reasonCode string, evidenceIDs []string) {
	index := len(state.report.Rounds) - 1
	if index < 0 {
		return
	}
	for i := range state.report.Rounds[index].Calls {
		call := &state.report.Rounds[index].Calls[i]
		if call.CallID != callID {
			continue
		}
		call.Status = status
		call.ReasonCode = nil
		if reasonCode != "" {
			call.ReasonCode = new(reasonCode)
		}
		if evidenceIDs != nil {
			call.EvidenceIDs = slices.Clone(evidenceIDs)
		}
		return
	}
}

func gapOutcome(findings []Finding) (string, bool) {
	state := collectGapOutcome(findings)
	if outcome, found := prioritizedGapReason(state.insufficient, state.unsupported, state.unknown); found {
		return outcome, false
	}
	if state.decision || state.notApplicable {
		return "resolved", true
	}
	return "insufficient:no_verified_result", false
}

type gapOutcomeState struct {
	insufficient  string
	unsupported   string
	unknown       string
	decision      bool
	notApplicable bool
}

func collectGapOutcome(findings []Finding) gapOutcomeState {
	var state gapOutcomeState
	for _, finding := range findings {
		switch finding.Relation {
		case "compatible", "conflict":
			state.decision = true
		case "not_applicable":
			state.notApplicable = true
		case "insufficient":
			state.insufficient = finding.ReasonCode
		case "unsupported":
			state.unsupported = finding.ReasonCode
		case "unknown":
			state.unknown = finding.ReasonCode
		}
	}
	return state
}

func prioritizedGapReason(insufficient, unsupported, unknown string) (string, bool) {
	if insufficient != "" {
		return "insufficient:" + insufficient, true
	}
	if unsupported != "" {
		return "unsupported:" + unsupported, true
	}
	if unknown != "" {
		return "unknown:" + unknown, true
	}
	return "", false
}

func cloneFindings(findings []Finding) []Finding {
	out := make([]Finding, len(findings))
	for i, finding := range findings {
		out[i] = cloneFinding(finding)
	}
	return out
}

func cloneFinding(finding Finding) Finding {
	facts := make([]SemanticFact, len(finding.Facts))
	for i, fact := range finding.Facts {
		facts[i] = cloneFact(fact)
	}
	finding.Facts = facts
	citations := make([]Citation, len(finding.Citations))
	for i, citation := range finding.Citations {
		citations[i] = cloneCitation(citation)
	}
	finding.Citations = citations
	return finding
}

func cloneFact(fact SemanticFact) SemanticFact {
	fact.Citation = cloneCitation(fact.Citation)
	return fact
}

func cloneCitation(citation Citation) Citation {
	// This runtime has no frozen IR page/element map with which to verify these.
	citation.Page = nil
	citation.ElementID = ""
	return citation
}

func (state *execution) event(kind, tool string, domain Domain, code string, milliseconds int64) error {
	return state.eventCall(kind, tool, domain, code, milliseconds, "", "")
}

func (state *execution) domain(want Domain) *DomainResult {
	for i := range state.report.Domains {
		if state.report.Domains[i].Domain == want {
			return &state.report.Domains[i]
		}
	}
	panic(fmt.Sprintf("validated domain missing: %s", want))
}
