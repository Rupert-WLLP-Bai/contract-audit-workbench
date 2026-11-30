// File metadata (manifest mirror):
// Purpose: Validates requests, findings and advisory traces and builds the AgentReview projection from an executed run before the report is returned.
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
	"math/big"
	"slices"
	"strings"
	"unicode/utf8"

	"contractaudit/internal/docir"
)

func validateRequest(request Request) error {
	if !validRequestShape(request) || !validRequestScope(request.Scope) || !validRequestGaps(request.Scope, request.Gaps) || !validRequestEvidence(request) {
		return ErrInput
	}
	return nil
}

func validRequestShape(request Request) bool {
	return validRequestIdentityAndBounds(request) && validRequestHistoryBounds(request)
}

func validRequestIdentityAndBounds(request Request) bool {
	return boundedIdentity(request.RequestID) && len(request.Scope) > 0 && len(request.Scope) <= 5 &&
		len(request.Gaps) > 0 && len(request.Gaps) <= maxReviewGaps && len(request.Evidence) <= 40 &&
		len(request.Knowledge) <= MaxKnowledgeRecords && len(request.VerifiedFacts) <= maxContextReferences &&
		len(request.CanonicalEvaluations) <= maxContextReferences
}

func validRequestHistoryBounds(request Request) bool {
	return len(request.PriorObservations) <= DefaultPlannerCalls && request.PriorKnowledgeReadCount >= 0 &&
		request.PriorKnowledgeReadCount <= KnowledgeReadMaxCalls &&
		(request.PriorKnowledgeReadCount == 0 || request.KnowledgeSelection != nil)
}

func validRequestScope(scope []Domain) bool {
	seen := make(map[Domain]bool, len(scope))
	for _, domain := range scope {
		if !validDomain(domain) || seen[domain] {
			return false
		}
		seen[domain] = true
	}
	return true
}

func validRequestGaps(scope []Domain, gaps []Gap) bool {
	scopes := make(map[Domain]bool, len(scope))
	for _, domain := range scope {
		scopes[domain] = true
	}
	seen := make(map[string]bool, len(gaps))
	for _, gap := range gaps {
		if !validRequestGap(gap, scopes, seen) {
			return false
		}
		seen[gap.ID] = true
	}
	return true
}

func validRequestGap(gap Gap, scopes map[Domain]bool, seen map[string]bool) bool {
	return validRequestGapIdentity(gap, scopes, seen) && validRequestGapQuestion(gap) && validRequestGapReason(gap.IncompleteReason) && !gap.QuestionTruncated
}

func validRequestGapIdentity(gap Gap, scopes map[Domain]bool, seen map[string]bool) bool {
	return boundedIdentity(gap.ID) && capabilityID.MatchString(gap.Capability) && !seen[gap.ID] && scopes[gap.Domain]
}

func validRequestGapQuestion(gap Gap) bool {
	return len(strings.TrimSpace(gap.Question)) > 0 && len(gap.Question) <= 4096 && utf8.ValidString(gap.Question)
}

func validRequestGapReason(reason string) bool {
	return reason == "" || capabilityID.MatchString(reason)
}

func validRequestEvidence(request Request) bool {
	ids := make(map[string]bool, len(request.Evidence))
	total := 0
	for _, evidence := range request.Evidence {
		total += len(evidence.Text)
		// Reject the size before hashing or normalizing attacker-controlled text.
		if total > maxEvidenceBytes || !validEvidenceIdentity(evidence, request, ids) || !validEvidenceText(evidence) {
			return false
		}
		ids[evidence.ID] = true
	}
	return true
}

func validEvidenceIdentity(evidence Evidence, request Request, seen map[string]bool) bool {
	return evidence.ID != "" && len(evidence.ID) <= 128 && evidence.Version != "" && len(evidence.Version) <= 128 &&
		len(evidence.Role) <= 64 && !seen[evidence.ID] && evidence.TenantID == request.Case.TenantID &&
		evidence.CaseID == request.Case.CaseID && utf8.ValidString(evidence.Text)
}

func validEvidenceText(evidence Evidence) bool {
	return evidence.SHA256 == TextHash(evidence.Text) && docir.Build(evidence.Text).NormalizedText == evidence.Text
}

func buildAgentReview(state *execution, config Config) *AgentReview {
	projection := newReviewProjection(state, config.PlannerConfiguration)
	appendProjectedCalls(projection, state)
	projectReviewScope(projection, state)
	projectReviewDomains(projection, state)
	applyKnowledgePolicyProjection(projection)
	projectVerifiedFacts(projection, state)
	projectReviewEvents(projection, state)
	projectToolObservations(projection, state)
	return projection
}

func projectToolObservations(projection *AgentReview, state *execution) {
	for _, observation := range state.toolObservations {
		observation.FactIDs = slices.Clone(observation.FactIDs)
		observation.EvidenceIDs = slices.Clone(observation.EvidenceIDs)
		projection.Observations = append(projection.Observations, observation)
	}
	for _, observation := range state.knowledgeObservations {
		projection.KnowledgeReads = append(projection.KnowledgeReads, observation)
	}
}

func newReviewProjection(state *execution, configuration PlannerConfiguration) *AgentReview {
	mode := plannerProjectionMode(configuration.Mode)
	fallbackCode := plannerFallbackCode(state.report.FallbackUsed)
	modelID := optionalString(configuration.ModelConfigurationID)
	rejectionCode := planRejectionCode(state.termination)
	return &AgentReview{
		SchemaVersion: AgentReviewSchemaVersion, AttemptID: state.request.AttemptID,
		Status: state.report.Status, Mode: mode, SourceSnapshot: cloneSourceSnapshot(state.request.SourceSnapshot),
		RulePack: cloneRulePackIdentity(state.request.RulePack), KnowledgeSelection: state.request.KnowledgeSelection,
		Planner: PlannerReport{Identity: state.report.Planner, ConfigurationID: configuration.ConfigurationID,
			ModelConfigurationID: modelID, PromptVersion: configuration.PromptVersion, PromptSHA256: configuration.PromptSHA256,
			SchemaVersion: configuration.SchemaVersion, RuntimeVersion: configuration.RuntimeVersion,
			ToolCatalogVersion: configuration.ToolCatalogVersion, FallbackUsed: state.report.FallbackUsed,
			FallbackCode: fallbackCode, Limits: configuration.Limits},
		Scope: []DomainScope{}, Domains: []DomainCoverage{}, Gaps: []GapReport{},
		Plan: AgentPlan{Status: planProjectionStatus(state.report.Status, state.report.Rounds, state.report.FallbackUsed, rejectionCode != nil),
			RejectionCode: rejectionCode, Calls: []PlannedCall{}, Rounds: cloneRounds(state.report.Rounds)},
		Evidence: []VerifiedEvidence{}, Usage: state.projectedUsage(),
		UnresolvedGapIDs: slices.Clone(state.report.UnresolvedGapIDs), Events: []AgentReviewEvent{},
	}
}

func plannerProjectionMode(mode string) string {
	if mode == "" {
		return ModeDeterministic
	}
	return mode
}

func plannerFallbackCode(fallbackUsed bool) *string {
	if fallbackUsed {
		return new("planner_unavailable_used_deterministic_fallback")
	}
	return nil
}

func planRejectionCode(termination string) *string {
	if termination == "guard_rejected" {
		return new("invalid_or_unauthorized_plan")
	}
	return nil
}

func appendProjectedCalls(projection *AgentReview, state *execution) {
	if state.report.Plan.Calls == nil {
		projection.Plan.Calls = []PlannedCall{}
	}
	for _, round := range state.report.Rounds {
		for _, call := range round.Calls {
			projection.Plan.Calls = append(projection.Plan.Calls, clonePlannedCall(call))
		}
	}
}

func projectReviewScope(projection *AgentReview, state *execution) {
	sourceIDs := make([]string, 0, len(state.request.Evidence))
	for _, evidence := range state.request.Evidence {
		sourceIDs = append(sourceIDs, evidence.ID)
	}
	slices.Sort(sourceIDs)
	sourceIDs = slices.Compact(sourceIDs)
	for _, domain := range state.request.Scope {
		capabilityIDs := make([]string, 0)
		for _, gap := range state.request.Gaps {
			if gap.Domain == domain {
				capabilityIDs = append(capabilityIDs, gap.Capability)
			}
		}
		for _, evaluation := range state.request.CanonicalEvaluations {
			if evaluation.Domain == domain {
				capabilityIDs = append(capabilityIDs, evaluation.CapabilityID)
			}
		}
		slices.Sort(capabilityIDs)
		capabilityIDs = slices.Compact(capabilityIDs)
		projection.Scope = append(projection.Scope, DomainScope{Domain: domain, CapabilityIDs: capabilityIDs, SourceIDs: slices.Clone(sourceIDs)})
	}
}

func applyKnowledgePolicyProjection(projection *AgentReview) {
	if projection.KnowledgeSelection == nil || projection.KnowledgeSelection.PolicyStatus == "available" {
		return
	}
	if projection.Status == "completed" {
		projection.Status = "partial"
	}
	for i := range projection.Domains {
		if projection.Domains[i].Domain == Compliance && projection.Domains[i].Status == "completed" {
			projection.Domains[i].Status = "partial"
		}
	}
}

func projectVerifiedFacts(projection *AgentReview, state *execution) {
	factIDs := make([]string, 0, len(state.factsByID))
	for id := range state.factsByID {
		factIDs = append(factIDs, id)
	}
	slices.Sort(factIDs)
	for _, id := range factIDs {
		fact := state.factsByID[id]
		citation := fact.Citation
		projection.Evidence = append(projection.Evidence, VerifiedEvidence{EvidenceID: fact.ID,
			SemanticType: fact.Type, Value: fact.Value, Unit: optionalString(fact.Unit), Currency: optionalString(fact.Currency),
			Verification: "typed_semantic_and_frozen_quote_verified",
			Anchor: EvidenceAnchor{ID: fact.ID, DocumentID: citation.DocumentID, ParsedDocumentID: citation.ParsedDocumentID,
				NormalizedDigest: citation.NormalizedDigest, Quote: citation.Quote, Status: "located", Start: citation.Start,
				End: citation.End, Page: cloneIntPointer(citation.Page), ElementID: optionalString(citation.ElementID)}})
	}
}

func projectReviewEvents(projection *AgentReview, state *execution) {
	for _, event := range state.report.Events {
		projection.Events = append(projection.Events, projectedReviewEvent(event))
	}
}

func projectedReviewEvent(event Event) AgentReviewEvent {
	var callID *string
	if event.CallID != "" {
		callID = new(event.CallID)
	}
	var eventDomain *Domain
	if event.Domain != "" {
		eventDomain = new(event.Domain)
	}
	return AgentReviewEvent{EventID: event.EventID, Sequence: event.Sequence, Round: event.Round, Kind: event.Kind,
		ToolID: event.ToolID, GapID: event.GapID, CallID: callID, Domain: eventDomain, Code: event.Code,
		OccurredAt: new(event.OccurredAt), DurationMS: event.DurationMS}
}

func projectReviewDomains(projection *AgentReview, state *execution) {
	for _, domain := range state.report.Domains {
		coverage := projectReviewDomain(domain, projection, state)
		projection.Domains = append(projection.Domains, coverage)
		if coverage.Status == "partial" && projection.Status == "completed" {
			projection.Status = "partial"
		}
	}
}

func projectReviewDomain(domain DomainResult, projection *AgentReview, state *execution) DomainCoverage {
	coverage := DomainCoverage{Domain: domain.Domain, Status: domain.Status, Capabilities: []CapabilityResult{}}
	if !slices.Contains(state.request.Scope, domain.Domain) {
		return coverage
	}
	appendProjectedGaps(&coverage, projection, domain.Domain, state)
	appendProjectedCanonicalEvaluations(&coverage, domain.Domain, state)
	appendProjectedKnowledgeChecks(&coverage, projection, domain.Domain, state)
	finalizeDomainCoverage(&coverage)
	return coverage
}

func appendProjectedGaps(coverage *DomainCoverage, projection *AgentReview, domain Domain, state *execution) {
	for _, gap := range state.request.Gaps {
		if gap.Domain != domain {
			continue
		}
		result := projectedGapCapability(gap, state)
		coverage.Capabilities = append(coverage.Capabilities, result)
		projection.Gaps = append(projection.Gaps, GapReport{GapID: gap.ID, Domain: gap.Domain, Capability: gap.Capability,
			Mandatory: result.Mandatory, Status: capabilityGapStatus(result.Status), ReasonCode: result.ReasonCode,
			EvidenceIDs: slices.Clone(result.EvidenceIDs)})
	}
}

func projectedGapCapability(gap Gap, state *execution) CapabilityResult {
	status, reason := projectedGapState(state.gapStates[gap.ID])
	result := CapabilityResult{CapabilityID: gap.Capability, Mandatory: gap.Mandatory, Status: status,
		ReasonCode: reason, EvidenceIDs: []string{}, CanonicalEvaluationIDs: []string{}}
	if status == "resolved" {
		result.Status = "completed"
	}
	for _, finding := range state.findingsByGap[gap.ID] {
		if result.Relation == nil && (finding.Relation == "compatible" || finding.Relation == "conflict") {
			result.Relation = new(finding.Relation)
		}
		if finding.ReasonCode != "" {
			result.ReasonCode = finding.ReasonCode
		}
		result.EvidenceIDs = append(result.EvidenceIDs, state.findingIDs([]Finding{finding})...)
	}
	appendProjectedGapEvaluations(&result, gap, state)
	return result
}

func appendProjectedGapEvaluations(result *CapabilityResult, gap Gap, state *execution) {
	for _, evaluation := range state.request.CanonicalEvaluations {
		if evaluation.Domain != gap.Domain || evaluation.CapabilityID != gap.Capability {
			continue
		}
		result.CanonicalEvaluationIDs = append(result.CanonicalEvaluationIDs, evaluation.ID)
		result.Mandatory = result.Mandatory || evaluation.Mandatory
		result.Status, result.ReasonCode = state.canonicalEvaluationStatus(evaluation)
		if result.Status == "completed" || result.Status == evaluation.Relation {
			result.Relation = new(evaluation.Relation)
		} else {
			result.Relation = nil
		}
		result.EvidenceIDs = append(result.EvidenceIDs, evaluation.EvidenceIDs...)
	}
	if len(result.CanonicalEvaluationIDs) > 1 {
		result.Status, result.ReasonCode, result.Relation = "unknown", "multiple_canonical_results_require_review", nil
	}
	result.EvidenceIDs = sortedUnique(result.EvidenceIDs)
	result.CanonicalEvaluationIDs = sortedUnique(result.CanonicalEvaluationIDs)
}

func sortedUnique(values []string) []string {
	slices.Sort(values)
	return slices.Compact(values)
}

func capabilityGapStatus(status string) string {
	if status == "completed" || status == "not_applicable" {
		return "resolved"
	}
	return status
}

func appendProjectedCanonicalEvaluations(coverage *DomainCoverage, domain Domain, state *execution) {
	for _, evaluation := range state.request.CanonicalEvaluations {
		if evaluation.Domain != domain || hasProjectionGap(state.request.Gaps, domain, evaluation.CapabilityID) {
			continue
		}
		coverage.Capabilities = append(coverage.Capabilities, projectedCanonicalCapability(evaluation, state))
	}
}

func hasProjectionGap(gaps []Gap, domain Domain, capability string) bool {
	for _, gap := range gaps {
		if gap.Domain == domain && gap.Capability == capability {
			return true
		}
	}
	return false
}

func projectedCanonicalCapability(evaluation CanonicalEvaluation, state *execution) CapabilityResult {
	status, reason := state.canonicalEvaluationStatus(evaluation)
	var relation *string
	if status == "completed" || status == evaluation.Relation {
		relation = new(evaluation.Relation)
	}
	return CapabilityResult{CapabilityID: evaluation.CapabilityID, Mandatory: evaluation.Mandatory, Status: status, Relation: relation,
		ReasonCode: reason, EvidenceIDs: sortedUnique(append([]string{}, evaluation.EvidenceIDs...)), CanonicalEvaluationIDs: []string{evaluation.ID}}
}

func appendProjectedKnowledgeChecks(coverage *DomainCoverage, projection *AgentReview, domain Domain, state *execution) {
	if domain != Compliance {
		return
	}
	for _, check := range knowledgePolicyChecks(state.request.KnowledgeSelection) {
		coverage.Capabilities = append(coverage.Capabilities, CapabilityResult{CapabilityID: check.Capability, Mandatory: true,
			Status: check.Status, ReasonCode: check.Reason, EvidenceIDs: []string{}, CanonicalEvaluationIDs: []string{}})
		projection.Gaps = append(projection.Gaps, GapReport{GapID: check.GapID, Domain: Compliance, Capability: check.Capability,
			Mandatory: true, Status: check.Status, ReasonCode: check.Reason, EvidenceIDs: []string{}})
		projection.UnresolvedGapIDs = append(projection.UnresolvedGapIDs, check.GapID)
	}
}

func finalizeDomainCoverage(coverage *DomainCoverage) {
	if len(coverage.Capabilities) == 0 {
		return
	}
	coverage.Status = "completed"
	for _, capability := range coverage.Capabilities {
		if capability.Status != "completed" && capability.Status != "not_applicable" {
			coverage.Status = "partial"
			return
		}
	}
}

func projectedGapState(value string) (string, string) {
	if value == "resolved" {
		return "resolved", "verified_result"
	}
	if value == "" || value == "open" {
		return "unknown", "not_executed"
	}
	status, reason, found := strings.Cut(value, ":")
	if !found {
		return "unknown", value
	}
	switch status {
	case "resolved":
		return "resolved", "verified_result"
	case "insufficient", "unsupported", "unknown":
		return status, reason
	default:
		return "unknown", "unrecognized_outcome"
	}
}

func canonicalProjectionStatus(relation string) string {
	switch relation {
	case "compatible", "conflict":
		return "completed"
	case "insufficient", "unsupported", "unknown", "not_applicable":
		return relation
	default:
		return "unknown"
	}
}
func planProjectionStatus(status string, rounds []PlanRound, fallbackUsed, guardRejected bool) string {
	if guardRejected {
		return "guard_rejected"
	}
	if len(rounds) == 0 {
		return "not_planned"
	}
	if fallbackUsed {
		return "fallback"
	}
	switch status {
	case "completed":
		return "completed"
	case "planning", "running":
		return "executing"
	default:
		return "partial"
	}
}

func (state *execution) projectedUsage() PlannerUsage {
	usage := cloneUsage(state.observations)
	if state.usageIncomplete {
		usage.InputTokens, usage.OutputTokens, usage.TotalTokens = nil, nil, nil
	}
	return usage
}

func cloneRounds(rounds []PlanRound) []PlanRound {
	out := make([]PlanRound, len(rounds))
	for i, round := range rounds {
		out[i] = round
		out[i].GapIDs = slices.Clone(round.GapIDs)
		out[i].NewEvidenceIDs = slices.Clone(round.NewEvidenceIDs)
		out[i].ResolvedGapIDs = slices.Clone(round.ResolvedGapIDs)
		out[i].TerminationCode = cloneStringPointer(round.TerminationCode)
		out[i].Calls = make([]PlannedCall, len(round.Calls))
		for j, call := range round.Calls {
			out[i].Calls[j] = clonePlannedCall(call)
		}
	}
	return out
}

func clonePlannedCall(call PlannedCall) PlannedCall {
	call.ReasonCode = cloneStringPointer(call.ReasonCode)
	call.EvidenceIDs = slices.Clone(call.EvidenceIDs)
	return call
}

func cloneSourceSnapshot(source *SourceSnapshot) *SourceSnapshot {
	if source == nil {
		return nil
	}
	copy := *source
	copy.DocumentIDs = slices.Clone(source.DocumentIDs)
	copy.ParsedDocumentIDs = slices.Clone(source.ParsedDocumentIDs)
	return &copy
}

func cloneRulePackIdentity(identity *RulePackIdentity) *RulePackIdentity {
	if identity == nil {
		return nil
	}
	copy := *identity
	return &copy
}

func cloneUsage(usage PlannerUsage) PlannerUsage {
	usage.InputTokens = cloneInt64Pointer(usage.InputTokens)
	usage.OutputTokens = cloneInt64Pointer(usage.OutputTokens)
	usage.TotalTokens = cloneInt64Pointer(usage.TotalTokens)
	return usage
}

func cloneInt64Pointer(value *int64) *int64 {
	return clonePointer(value)
}

func cloneIntPointer(value *int) *int {
	return clonePointer(value)
}

func cloneStringPointer(value *string) *string {
	return clonePointer(value)
}

func clonePointer[T any](value *T) *T {
	if value == nil {
		return nil
	}
	return new(*value)
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return new(value)
}

func validateFindings(ctx context.Context, findings []Finding, domain Domain, capability string, evidence []Evidence) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(findings) == 0 || len(findings) > 100 {
		return ErrEvidence
	}
	byID, runesByID, err := indexFindingEvidence(ctx, evidence)
	if err != nil {
		return err
	}
	totals := findingValidationTotals{}
	for _, finding := range findings {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := validateOneFinding(ctx, finding, domain, capability, byID, runesByID, &totals); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return nil
}

type findingValidationTotals struct {
	citations  int
	facts      int
	quoteBytes int
}

func indexFindingEvidence(ctx context.Context, evidence []Evidence) (map[string]Evidence, map[string][]rune, error) {
	byID, runesByID := map[string]Evidence{}, map[string][]rune{}
	for _, item := range evidence {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		byID[item.ID] = item
		runesByID[item.ID] = []rune(item.Text)
	}
	return byID, runesByID, nil
}

func validateOneFinding(ctx context.Context, finding Finding, domain Domain, capability string, byID map[string]Evidence, runesByID map[string][]rune, totals *findingValidationTotals) error {
	totals.citations += len(finding.Citations)
	if !validFindingEnvelope(finding, domain, capability, totals.citations) ||
		!validFindingRelation(finding.Relation, finding.ReasonCode, len(finding.Citations)) {
		return ErrEvidence
	}
	if err := validateFindingCitations(ctx, finding.Citations, byID, runesByID, totals); err != nil {
		return err
	}
	totals.facts += len(finding.Facts)
	if totals.facts > 128 {
		return ErrEvidence
	}
	return validateFindingFacts(ctx, finding, byID)
}

func validFindingEnvelope(finding Finding, domain Domain, capability string, citationCount int) bool {
	return validFindingIdentity(finding, domain, capability) && validFindingText(finding) && validFindingCitationTotals(finding, citationCount)
}

func validFindingIdentity(finding Finding, domain Domain, capability string) bool {
	return finding.Domain == domain && finding.Capability == capability && finding.RuleID != "" && len(finding.RuleID) <= 128
}

func validFindingText(finding Finding) bool {
	return finding.Summary != "" && len(finding.Summary) <= 8192 && utf8.ValidString(finding.Summary) &&
		len(finding.ReasonCode) <= 128 && utf8.ValidString(finding.ReasonCode)
}

func validFindingCitationTotals(finding Finding, citationCount int) bool {
	return len(finding.Citations) <= maxCitationsPerFinding && citationCount <= maxCitationsTotal
}

func validFindingRelation(relation, reason string, citations int) bool {
	switch relation {
	case "compatible", "conflict":
		return citations > 0
	case "insufficient", "unsupported", "unknown":
		return reason != "" && len(reason) <= 128
	case "not_applicable":
		return true
	default:
		return false
	}
}

func validateFindingCitations(ctx context.Context, citations []Citation, byID map[string]Evidence, runesByID map[string][]rune, totals *findingValidationTotals) error {
	for _, citation := range citations {
		if err := ctx.Err(); err != nil {
			return err
		}
		totals.quoteBytes += len(citation.Quote)
		if totals.quoteBytes > maxQuoteBytes || !validFindingCitation(citation, byID, runesByID) {
			return ErrEvidence
		}
	}
	return nil
}

func validFindingCitation(citation Citation, byID map[string]Evidence, runesByID map[string][]rune) bool {
	item, exists := byID[citation.EvidenceID]
	text := runesByID[citation.EvidenceID]
	return exists && citation.Version == item.Version && citation.Quote != "" &&
		citation.Start >= 0 && citation.End > citation.Start && citation.End <= len(text) &&
		string(text[citation.Start:citation.End]) == citation.Quote
}

func validateFindingFacts(ctx context.Context, finding Finding, byID map[string]Evidence) error {
	for _, fact := range finding.Facts {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := validateSemanticFact(fact, finding, byID); err != nil {
			return err
		}
	}
	return nil
}

func validateSemanticFact(fact SemanticFact, finding Finding, evidence map[string]Evidence) error {
	if !validSemanticFactIdentity(fact, finding.Domain) {
		return ErrEvidence
	}
	citation := fact.Citation
	item, exists := evidence[citation.EvidenceID]
	if !validFactCitation(citation, item, exists) {
		return ErrEvidence
	}
	if !factValueMatchesQuote(fact, citation.Quote) || !findingAnchorsFact(finding, citation) {
		return ErrEvidence
	}
	if !validSemanticFactMeasure(fact) || !validSemanticFactValue(fact) {
		return ErrEvidence
	}
	return nil
}

func validSemanticFactIdentity(fact SemanticFact, domain Domain) bool {
	return capabilityID.MatchString(fact.ID) && validSemanticFactType(domain, fact.Type) &&
		strings.TrimSpace(fact.Value) != "" && len(fact.Value) <= 4096 && utf8.ValidString(fact.Value) &&
		len(fact.Unit) <= 64 && len(fact.Currency) <= 16
}

func validFactCitation(citation Citation, item Evidence, exists bool) bool {
	return exists && validFactCitationSource(citation, item) && validFactCitationDigest(citation, item)
}

func validFactCitationSource(citation Citation, item Evidence) bool {
	return citation.Version == item.Version && citation.DocumentID != "" && citation.DocumentID == item.DocumentID &&
		citation.ParsedDocumentID != "" && citation.ParsedDocumentID == item.ParsedDocumentID
}

func validFactCitationDigest(citation Citation, item Evidence) bool {
	return citation.Status == "located" &&
		citation.NormalizedDigest != "" && citation.NormalizedDigest == item.NormalizedDigest &&
		normalizedDigest.MatchString(citation.NormalizedDigest)
}

func factValueMatchesQuote(fact SemanticFact, quote string) bool {
	if sourceSemanticType(fact.Type) {
		value, unit, currency, ok := normalizeSemanticQuote(fact.Type, quote)
		return ok && value == fact.Value && unit == fact.Unit && currency == fact.Currency
	}
	return fact.Type == "amount" || fact.Type == "liability_cap" || strings.Contains(quote, fact.Value)
}

func findingAnchorsFact(finding Finding, citation Citation) bool {
	for _, candidate := range finding.Citations {
		if sameFactCitation(candidate, citation) {
			return true
		}
	}
	return false
}

func sameFactCitation(left, right Citation) bool {
	return left.EvidenceID == right.EvidenceID && left.Version == right.Version && left.Quote == right.Quote &&
		left.Start == right.Start && left.End == right.End && left.DocumentID == right.DocumentID &&
		left.ParsedDocumentID == right.ParsedDocumentID && left.NormalizedDigest == right.NormalizedDigest && left.Status == right.Status
}

func validSemanticFactMeasure(fact SemanticFact) bool {
	if isAmountFactType(fact.Type) {
		amount, ok := new(big.Rat).SetString(fact.Value)
		return ok && amount.Sign() >= 0 && fact.Unit != "" && validCurrency(fact.Currency)
	}
	if isSourceDateFactType(fact.Type) {
		return (fact.Unit == "date" || fact.Unit == "instant") && fact.Currency == ""
	}
	return fact.Unit == "" && fact.Currency == ""
}

func validSemanticFactValue(fact SemanticFact) bool {
	return !(fact.Type == "subject_id" || strings.HasPrefix(fact.Type, "subject_id_")) ||
		!strings.ContainsAny(fact.Value, " \t\r\n")
}

func validSemanticFactType(domain Domain, kind string) bool {
	switch domain {
	case Compliance:
		return slices.Contains([]string{"amount", "amount_total", "amount_ceiling", "party", "party_a", "party_b", "party_buyer", "party_seller", "party_service_provider", "party_customer", "approval_authority", "effective_scope", "approval_valid_from", "approval_valid_until", "contract_signing_date", "contract_effective_date", "contract_review_basis_date"}, kind)
	case Fulfillment:
		return slices.Contains([]string{"milestone", "milestone_delivery", "milestone_acceptance", "milestone_mobilization", "milestone_start", "milestone_activation", "milestone_launch", "explicit_start_event"}, kind)
	case Counterparty:
		return slices.Contains([]string{"subject_id", "subject_id_party_a", "subject_id_party_b", "subject_id_party_buyer", "subject_id_party_seller", "subject_id_party_service_provider", "subject_id_party_customer", "signing_party", "payee", "responsibility"}, kind)
	case Commercial:
		return slices.Contains([]string{"amount", "amount_total", "amount_ceiling", "payment_term", "liability_cap"}, kind)
	case Technical:
		return slices.Contains([]string{"bandwidth", "availability", "latency", "scope"}, kind)
	default:
		return false
	}
}

func isAmountFactType(kind string) bool {
	return kind == "amount" || kind == "amount_total" || kind == "amount_ceiling" || kind == "liability_cap"
}

func isSourceDateFactType(kind string) bool {
	return kind == "approval_valid_from" || kind == "approval_valid_until" ||
		kind == "contract_signing_date" || kind == "contract_effective_date" || kind == "contract_review_basis_date"
}

func validCurrency(value string) bool {
	switch value {
	case "CNY", "RMB", "USD", "EUR":
		return true
	default:
		return false
	}
}

// validateAdvisoryAgainstConfiguration keeps a trace from claiming a different
// advisory model, threshold or feature than the accepted run. A nil frozen
// configuration is the legacy deterministic path; it must not carry an
// advisory trace.
func validateAdvisoryAgainstConfiguration(selection *KnowledgeSelectionRecord, planner PlannerConfiguration) error {
	if selection == nil || selection.Advisory == nil {
		return nil
	}
	if !validAdvisoryTraceIdentity(selection.Advisory, planner) {
		return ErrInput
	}
	return validateCompletedAdvisoryTrace(selection.Advisory, planner.Advisory)
}

func validAdvisoryTraceIdentity(advisory *KnowledgeAdvisoryRecord, planner PlannerConfiguration) bool {
	configuration := planner.Advisory
	return configuration != nil && configuration.Supports(AdvisoryFeatureKnowledgeRerank) &&
		advisory.ConfigurationID == planner.ConfigurationID && advisory.Mode == configuration.Mode &&
		advisory.Provider == configuration.Provider && advisory.QuestionSetVersion == configuration.QuestionSetVersion &&
		advisory.Egress == configuration.Egress && (advisory.ModelRequested == "" || advisory.ModelRequested == configuration.Model)
}

func validateCompletedAdvisoryTrace(advisory *KnowledgeAdvisoryRecord, configuration *AdvisoryConfiguration) error {
	if advisory.Status != "completed" {
		return nil
	}
	if advisory.ModelObserved != configuration.Model {
		return ErrInput
	}
	for _, candidate := range advisory.Candidates {
		if !validAdvisoryCandidateBand(candidate, configuration) {
			return ErrInput
		}
	}
	return nil
}

func validAdvisoryCandidateBand(candidate KnowledgeAdvisoryCandidate, configuration *AdvisoryConfiguration) bool {
	if candidate.Probability == nil {
		return candidate.Band == "unknown"
	}
	band, err := advisoryBandFor(*candidate.Probability, configuration.ThresholdHigh, configuration.ThresholdLow)
	return err == nil && candidate.Band == band
}

func advisoryBandFor(probability, high, low float64) (string, error) {
	if !validAdvisoryProbability(probability) || !validAdvisoryThresholds(high, low) {
		return "", ErrInput
	}
	switch {
	case probability >= high:
		return "relevant", nil
	case probability <= low:
		return "not_relevant", nil
	default:
		return "uncertain", nil
	}
}

// The closed interval already rejects NaN and both infinities: NaN compares
// false against every bound, and an infinity fails the bound on its own side.
func validAdvisoryProbability(value float64) bool {
	return value >= 0 && value <= 1
}

func validAdvisoryThresholds(high, low float64) bool {
	return low > 0 && high < 1 && low < high
}
