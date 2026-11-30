// File metadata (manifest mirror):
// Purpose: Only the built-in deterministic comparators implement the finite semantic checks this runtime can attest. Other read-only tools can supply validated observations and typed facts,… Related `agentflow` operations include New, defaultRuntimeConfig, defaultPlannerConfig, defaultRuntimeLimits.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-30
// Revision: r4
// Copyright: See LICENSE
// End file metadata.

package agentflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"contractaudit/internal/access"
	"contractaudit/internal/execution/steps"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
)

type Runtime struct {
	config            Config
	tools             map[string]Tool
	specs             []ToolSpec
	specByID          map[string]ToolSpec
	toolCatalogSHA256 string
	toolsNode         *compose.ToolsNode
	runnable          compose.Runnable[*execution, *execution]
}

type execution struct {
	request                Request
	report                 Report
	gaps                   map[string]Gap
	resolved               map[string]bool
	gapStates              map[string]string
	callEvidenceCounts     map[string]int
	previousCallByPair     map[string]PriorCall
	gapEvidenceIDs         map[string]map[string]bool
	findingsByGap          map[string][]Finding
	evidenceIDs            map[string]bool
	factsByID              map[string]SemanticFact
	verifiedFactsByID      map[string]VerifiedFact
	toolObservations       []ToolObservation
	knowledgeObservations  []KnowledgeReadObservation
	knowledgeReadAttempts  map[KnowledgeReadRequest]bool
	plannerKnowledge       map[KnowledgeIdentity]bool
	knowledgeReadCalls     int
	knowledgeReaderEnabled bool
	omittedObservations    int
	sink                   func(context.Context, Event) error
	sinkContext            context.Context
	sinkErr                error
	clock                  func() time.Time
	roundEvidenceIDs       []string
	roundResolvedIDs       []string
	activeGaps             []Gap
	round                  int
	roundProgress          bool
	termination            string
	observations           PlannerUsage
	usageIncomplete        bool
	evidenceBytesLeft      int
}

var capabilityID = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,79}$`)
var normalizedDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)

const (
	maxEvidenceBytes       = MaxPlannerEvidenceBytes
	maxCitationsPerFinding = 32
	maxCitationsTotal      = 256
	maxQuoteBytes          = 256 * 1024
	maxReviewGaps          = 128
	maxPlanningGaps        = 16
)

func New(ctx context.Context, config Config) (*Runtime, error) {
	config = defaultRuntimeConfig(config)
	if err := validateRuntimeConfiguration(config); err != nil {
		return nil, err
	}
	if config.Clock == nil {
		config.Clock = time.Now
	}
	registered, err := registerRuntimeTools(config.Tools)
	if err != nil {
		return nil, err
	}
	runtime := &Runtime{config: config, tools: registered.tools, specs: registered.specs, specByID: registered.specByID}
	catalogBytes, err := json.Marshal(runtime.specs)
	if err != nil {
		return nil, fmt.Errorf("marshal Agent tool catalog identity: %w", err)
	}
	runtime.toolCatalogSHA256 = TextHash(string(catalogBytes))
	configuration, err := runtimePlannerConfiguration(config, runtime.specs)
	if err != nil {
		return nil, err
	}
	runtime.config.PlannerConfiguration = configuration
	runtime.runnable, err = compileRuntime(ctx, runtime)
	if err != nil {
		return nil, err
	}
	return runtime, nil
}

func defaultRuntimeConfig(config Config) Config {
	return defaultRuntimeToolTimeout(defaultRuntimeLimits(defaultPlannerConfig(config)))
}

func defaultPlannerConfig(config Config) Config {
	if config.PlannerConfiguration.ConfigurationID != "" {
		limits := config.PlannerConfiguration.Limits
		if config.MaxCalls == 0 {
			config.MaxCalls = limits.MaxCalls
		}
		if config.MaxRounds == 0 {
			config.MaxRounds = limits.MaxRounds
		}
		if config.Timeout <= 0 {
			config.Timeout = time.Duration(limits.MaxDurationMS) * time.Millisecond
		}
		if config.MaxEvidenceBytes == 0 {
			config.MaxEvidenceBytes = limits.MaxEvidenceBytes
		}
	}
	return config
}

func defaultRuntimeLimits(config Config) Config {
	if config.MaxCalls == 0 {
		config.MaxCalls = DefaultPlannerCalls
	}
	if config.MaxRounds == 0 {
		config.MaxRounds = DefaultPlannerRounds
	}
	if config.Timeout == 0 {
		config.Timeout = DefaultPlannerTimeout
	}
	if config.MaxEvidenceBytes == 0 {
		config.MaxEvidenceBytes = DefaultEvidenceBytes
	}
	return config
}

func defaultRuntimeToolTimeout(config Config) Config {
	if config.ToolTimeout == 0 {
		config.ToolTimeout = min(config.Timeout, 10*time.Second)
	}
	return config
}

func validateRuntimeConfiguration(config Config) error {
	if !validRuntimePlanner(config) || !validRuntimeLimits(config) || !validRuntimeTimeouts(config) {
		return errors.New("invalid runtime configuration")
	}
	return nil
}

func validRuntimePlanner(config Config) bool {
	return config.Planner != nil && strings.TrimSpace(config.Planner.Name()) != ""
}

func validRuntimeLimits(config Config) bool {
	return config.MaxCalls >= 1 && config.MaxCalls <= 16 && config.MaxRounds >= 1 && config.MaxRounds <= MaxPlannerRounds &&
		config.MaxEvidenceBytes >= 1 && config.MaxEvidenceBytes <= MaxPlannerEvidenceBytes
}

func validRuntimeTimeouts(config Config) bool {
	return config.Timeout >= time.Second && config.Timeout <= MaxPlannerTimeout && config.ToolTimeout > 0 && config.ToolTimeout <= config.Timeout
}

type registeredRuntimeTools struct {
	tools    map[string]Tool
	specs    []ToolSpec
	specByID map[string]ToolSpec
}

func registerRuntimeTools(tools []Tool) (registeredRuntimeTools, error) {
	registered := registeredRuntimeTools{tools: map[string]Tool{}, specByID: map[string]ToolSpec{}}
	for _, tool := range tools {
		if tool == nil {
			return registeredRuntimeTools{}, errors.New("nil tool")
		}
		spec := tool.Spec()
		if !validRegisteredTool(spec) {
			return registeredRuntimeTools{}, errors.New("only versioned read-only domain tools can be registered")
		}
		if err := validateToolCapabilities(spec.Capabilities); err != nil {
			return registeredRuntimeTools{}, err
		}
		if _, exists := registered.tools[spec.ID]; exists {
			return registeredRuntimeTools{}, errors.New("duplicate tool id")
		}
		spec.Capabilities = slices.Clone(spec.Capabilities)
		registered.tools[spec.ID] = tool
		registered.specs = append(registered.specs, spec)
		registered.specByID[spec.ID] = spec
	}
	if len(registered.specs) == 0 {
		return registeredRuntimeTools{}, errors.New("no tools configured")
	}
	return registered, nil
}

func validRegisteredTool(spec ToolSpec) bool {
	return spec.ID != "" && spec.Version != "" && validDomain(spec.Domain) && spec.Effect == "read"
}

func validateToolCapabilities(capabilities []string) error {
	if len(capabilities) == 0 || len(capabilities) > 16 {
		return errors.New("tool requires explicit bounded capabilities")
	}
	seen := make(map[string]bool, len(capabilities))
	for _, capability := range capabilities {
		if !capabilityID.MatchString(capability) || seen[capability] {
			return errors.New("invalid or duplicate tool capability")
		}
		seen[capability] = true
	}
	return nil
}

func compileRuntime(ctx context.Context, runtime *Runtime) (compose.Runnable[*execution, *execution], error) {
	einoTools := make([]tool.BaseTool, 0, len(runtime.specs))
	for _, spec := range runtime.specs {
		einoTools = append(einoTools, einoTool{spec: spec, inner: runtime.tools[spec.ID]})
	}
	toolsNode, err := compose.NewToolNode(ctx, &compose.ToolsNodeConfig{
		Tools: einoTools, ExecuteSequentially: true,
	})
	if err != nil {
		return nil, fmt.Errorf("compile read-only tools node: %w", err)
	}
	runtime.toolsNode = toolsNode

	chain := compose.NewChain[*execution, *execution]()
	chain.AppendLambda(compose.InvokableLambda(runtime.plan), compose.WithNodeName("scope_planning"))
	chain.AppendLambda(compose.InvokableLambda(runtime.guard), compose.WithNodeName("plan_guard"))
	chain.AppendLambda(compose.InvokableLambda(runtime.execute), compose.WithNodeName("bounded_read_tools"))
	return chain.Compile(ctx, compose.WithGraphName("operator_audit_controlled_v1"), compose.WithMaxRunSteps(8))
}

func (r *Runtime) Run(ctx context.Context, request Request) (Report, error) {
	var recoverySummary steps.RecoverySummary
	var knowledgeReadHistoryMismatch bool
	if r.config.StepJournal != nil {
		summary, err := r.config.StepJournal.RecoverySummary(ctx)
		if err != nil {
			return Report{}, err
		}
		if summary.ElapsedMS < 0 {
			return Report{}, steps.ErrCorrupt
		}
		recoverySummary = summary
		knowledgeReadHistoryMismatch = summary.KnowledgeReadCount != request.PriorKnowledgeReadCount
		request.PriorElapsedMS, err = recoveredElapsedBudget(request.PriorElapsedMS,
			request.CurrentAttemptPriorElapsedMS, summary.ElapsedMS)
		if err != nil {
			return Report{}, err
		}
		request.CurrentAttemptPriorElapsedMS = nil
	}
	state := newExecution(r, ctx, request)
	if err := r.prepareRun(ctx, state); err != nil {
		return state.report, err
	}
	if err := initializeExecutionState(state, r.specs); err != nil {
		return state.report, err
	}
	if r.config.StepJournal != nil {
		if knowledgeReadHistoryMismatch {
			if _, err := acceptExecutionHistory(state); err != nil {
				return state.report, err
			}
			if recoverySummary.KnowledgeReadCount > state.request.PriorKnowledgeReadCount {
				state.report.ToolCalls += recoverySummary.KnowledgeReadCount - state.request.PriorKnowledgeReadCount
			}
			ambiguousErr := fmt.Errorf("%w: knowledge read events and durable steps disagree", steps.ErrAmbiguous)
			state.report.Status = "partial"
			state.termination = "step_result_ambiguous"
			state.report.Limitations = append(state.report.Limitations, "Planning stopped: knowledge_read_checkpoint_event_mismatch")
			if err := state.event("step_ambiguous", "", "", "knowledge_read_checkpoint_event_mismatch", 0); err != nil {
				return state.report, err
			}
			remainingTime := remainingPlannerTime(r.config.Timeout, state.request.PriorElapsedMS)
			finalizeRunReport(state, []Call{}, []KnowledgeReadRequest{}, ambiguousErr, remainingTime, r.config)
			return state.report, ambiguousErr
		}
		// Preserve the event-derived count through frozen input validation above.
		// Then replay complete durable reads in round order so planner calls see
		// the same call and evidence budgets as they did before the takeover.
		state.request.PriorKnowledgeReadCount = 0
		state.knowledgeReadCalls = 0
		state.evidenceBytesLeft = r.config.MaxEvidenceBytes - requestEvidenceBytes(state.request)
		if state.evidenceBytesLeft < 0 {
			return state.report, steps.ErrCorrupt
		}
	}
	previousRound, err := acceptExecutionHistory(state)
	if err != nil {
		return state.report, err
	}
	remainingTime := remainingPlannerTime(r.config.Timeout, state.request.PriorElapsedMS)
	bounded, cancel := context.WithTimeout(ctx, remainingTime)
	defer cancel()
	calls, reads, runErr := r.runRounds(bounded, state, previousRound, remainingTime)
	finalizeRunReport(state, calls, reads, runErr, remainingTime, r.config)
	if runErr != nil {
		return state.report, runErr
	}
	return state.report, nil
}

func (r *Runtime) plannerStepIdentity(state *execution, input PlanInput) (steps.Identity, error) {
	body, err := json.Marshal(input)
	if err != nil {
		return steps.Identity{}, err
	}
	configuration := r.config.PlannerConfiguration
	identity := steps.Identity{
		StepID: fmt.Sprintf("planner/%d", state.round), Kind: "planner", Round: state.round,
		RuntimeVersion: RuntimeVersion, PlannerID: r.config.Planner.Name(),
		PlannerConfigurationID: configuration.ConfigurationID, ModelConfigurationID: configuration.ModelConfigurationID,
		ToolCatalogVersion: configuration.ToolCatalogVersion, ToolCatalogSHA256: r.toolCatalogSHA256,
		InputSHA256: TextHash(string(body)),
	}
	return identity, identity.Validate()
}

func (r *Runtime) toolStepIdentity(state *execution, call Call, callID string, input ToolInput) (steps.Identity, error) {
	body, err := json.Marshal(input)
	if err != nil {
		return steps.Identity{}, err
	}
	spec := r.specByID[call.ToolID]
	toolConfiguration, err := json.Marshal(spec)
	if err != nil {
		return steps.Identity{}, err
	}
	configuration := r.config.PlannerConfiguration
	identity := steps.Identity{
		StepID: "tool/" + callID, Kind: "tool", Round: state.round,
		RuntimeVersion: RuntimeVersion, PlannerID: r.config.Planner.Name(),
		PlannerConfigurationID: configuration.ConfigurationID, ModelConfigurationID: configuration.ModelConfigurationID,
		ToolCatalogVersion: configuration.ToolCatalogVersion, ToolCatalogSHA256: r.toolCatalogSHA256,
		ToolID: spec.ID, ToolVersion: spec.Version, ToolConfigurationSHA256: TextHash(string(toolConfiguration)),
		InputSHA256: TextHash(string(body)),
	}
	return identity, identity.Validate()
}

func (r *Runtime) knowledgeReadStepIdentity(state *execution, read KnowledgeReadRequest, callID string) (steps.Identity, error) {
	body, err := json.Marshal(read)
	if err != nil {
		return steps.Identity{}, err
	}
	configuration := r.config.PlannerConfiguration
	identity := steps.Identity{
		StepID: "knowledge/" + callID, Kind: "knowledge_read", Round: state.round,
		RuntimeVersion: RuntimeVersion, PlannerID: r.config.Planner.Name(),
		PlannerConfigurationID: configuration.ConfigurationID, ModelConfigurationID: configuration.ModelConfigurationID,
		ToolCatalogVersion: configuration.ToolCatalogVersion, ToolCatalogSHA256: r.toolCatalogSHA256,
		InputSHA256: TextHash(string(body)),
	}
	return identity, identity.Validate()
}

func plannerStepUsage(observation PlannerObservation, providerObserved, providerExpected bool) steps.Usage {
	if !providerObserved && !providerExpected {
		return steps.Usage{Status: steps.UsageNotApplicable}
	}
	if observation.InputTokens == nil || observation.OutputTokens == nil || observation.TotalTokens == nil ||
		*observation.InputTokens < 0 || *observation.OutputTokens < 0 || *observation.TotalTokens < 0 {
		return steps.Usage{Status: steps.UsageUnknown}
	}
	return steps.Usage{Status: steps.UsageObserved,
		InputTokens:  cloneInt64Pointer(observation.InputTokens),
		OutputTokens: cloneInt64Pointer(observation.OutputTokens),
		TotalTokens:  cloneInt64Pointer(observation.TotalTokens)}
}

func (state *execution) recordRestoredPlannerUsage(record steps.Record) {
	state.recordPlannerStepUsage(record.Usage, record.CallsConsumed)
}

func (state *execution) recordPlannerStepUsage(usage steps.Usage, calls int) {
	state.observations.PlannerCalls += calls
	switch usage.Status {
	case steps.UsageObserved:
		if state.observations.InputTokens == nil {
			state.observations.InputTokens = new(int64)
			state.observations.OutputTokens = new(int64)
			state.observations.TotalTokens = new(int64)
		}
		*state.observations.InputTokens += *usage.InputTokens
		*state.observations.OutputTokens += *usage.OutputTokens
		*state.observations.TotalTokens += *usage.TotalTokens
	case steps.UsageUnknown:
		state.usageIncomplete = true
	}
}

func elapsedMS(started, finished time.Time) int64 {
	elapsed := finished.Sub(started).Milliseconds()
	if elapsed < 0 {
		return 0
	}
	return elapsed
}

func newExecution(r *Runtime, ctx context.Context, request Request) *execution {
	return &execution{
		request: request, gaps: map[string]Gap{}, resolved: map[string]bool{}, gapStates: map[string]string{},
		callEvidenceCounts: map[string]int{}, previousCallByPair: map[string]PriorCall{},
		gapEvidenceIDs: map[string]map[string]bool{}, findingsByGap: map[string][]Finding{}, evidenceIDs: map[string]bool{}, factsByID: map[string]SemanticFact{},
		verifiedFactsByID: map[string]VerifiedFact{}, knowledgeReadAttempts: map[KnowledgeReadRequest]bool{},
		knowledgeReadCalls: request.PriorKnowledgeReadCount, knowledgeReaderEnabled: r.config.ReadKnowledge != nil,
		sink: r.config.EventSink, sinkContext: ctx, clock: r.config.Clock,
		report: Report{
			SchemaVersion: "operator-flow-report/v2", RuntimeVersion: RuntimeVersion,
			Planner: r.config.Planner.Name(), RequestID: request.RequestID, PolicyVersion: access.PolicyVersion,
			Status: "rejected", Plan: Plan{Calls: []Call{}}, Rounds: []PlanRound{},
			Domains: []DomainResult{}, Events: []Event{}, UnresolvedGapIDs: []string{},
			Limitations: []string{"Planning selects only registered read-only tools; it does not decide the audit result.",
				"Located quotes prove frozen source identity; typed semantic verification is required for new facts.",
				"A source with no verified candidate remains unknown or insufficient."},
		},
	}
}

func (r *Runtime) prepareRun(ctx context.Context, state *execution) error {
	if err := validateRunAccessAndRequest(ctx, state, r.config); err != nil {
		return err
	}
	if err := validateRunEvidenceContext(ctx, state, r.config); err != nil {
		return err
	}
	if err := r.validateRunPriorObservations(ctx, state); err != nil {
		return err
	}
	return freezeRunRequest(state, r.config)
}

func validateRunAccessAndRequest(ctx context.Context, state *execution, config Config) error {
	if ctx.Err() != nil {
		state.report.Status = "cancelled"
		return ctx.Err()
	}
	decision := access.Check(access.Review, state.request.Principal, state.request.Case, config.Clock())
	if !decision.Allowed {
		if err := state.event("authorization", "", "", decision.Reason, 0); err != nil {
			return err
		}
		return ErrDenied
	}
	if err := validateRequest(state.request); err != nil {
		return rejectRunInput(state, "input", "invalid_frozen_input", err)
	}
	return nil
}

func validateRunEvidenceContext(ctx context.Context, state *execution, config Config) error {
	totalEvidenceBytes := requestEvidenceBytes(state.request)
	reservedKnowledgeBytes := requestKnowledgeReadReservation(state.request, config)
	if reservedKnowledgeBytes > config.MaxEvidenceBytes || totalEvidenceBytes > config.MaxEvidenceBytes-reservedKnowledgeBytes {
		return rejectRunInput(state, "input", "input_budget_exceeded", ErrInput)
	}
	if err := validatePlannerContext(ctx, state.request); err != nil {
		return rejectRunInput(state, "input", "invalid_frozen_context", err)
	}
	if err := validateAdvisoryAgainstConfiguration(state.request.KnowledgeSelection, config.PlannerConfiguration); err != nil {
		return rejectRunInput(state, "input", "invalid_frozen_advisory", err)
	}
	return nil
}

func rejectRunInput(state *execution, kind, code string, cause error) error {
	if err := state.event(kind, "", "", code, 0); err != nil {
		return err
	}
	return cause
}

func (r *Runtime) validateRunPriorObservations(ctx context.Context, state *execution) error {
	if err := r.validatePriorToolResults(ctx, state.request); err != nil {
		return rejectRunInput(state, "input", "invalid_prior_observation", err)
	}
	return nil
}

func freezeRunRequest(state *execution, config Config) error {
	body, err := json.Marshal(state.request)
	if err != nil || len(body) > config.MaxEvidenceBytes+(2<<20) {
		return rejectRunInput(state, "input", "input_budget_exceeded", ErrInput)
	}
	var frozen Request
	if err := json.Unmarshal(body, &frozen); err != nil {
		return ErrInput
	}
	state.request = frozen
	totalEvidenceBytes := requestEvidenceBytes(frozen)
	reservedKnowledgeBytes := requestKnowledgeReadReservation(frozen, config)
	state.evidenceBytesLeft = config.MaxEvidenceBytes - totalEvidenceBytes - reservedKnowledgeBytes
	state.report.InputSHA256 = TextHash(string(body))
	return nil
}

func requestKnowledgeReadReservation(request Request, config Config) int {
	if config.StepJournal != nil {
		// Same-attempt reads are charged by their durable checkpoint replay after
		// frozen request validation. Keep the historical count in the request and
		// selection record, but don't reserve those bytes a second time here.
		return 0
	}
	return request.PriorKnowledgeReadCount * KnowledgeReadMaxBytes
}

func initializeExecutionState(state *execution, specs []ToolSpec) error {
	initializeDomainResults(state)
	if err := initializeGapStates(state, specs); err != nil {
		return err
	}
	seedVerifiedFacts(state)
	return nil
}

func initializeDomainResults(state *execution) {
	for _, domain := range Domains() {
		status := "not_requested"
		if slices.Contains(state.request.Scope, domain) {
			status = "unknown"
		}
		state.report.Domains = append(state.report.Domains, DomainResult{Domain: domain, Status: status, Findings: []Finding{}})
	}
}

func initializeGapStates(state *execution, specs []ToolSpec) error {
	for _, gap := range state.request.Gaps {
		state.gaps[gap.ID] = gap
		state.gapStates[gap.ID] = "open"
		if gap.IncompleteReason != "" {
			state.gapStates[gap.ID] = "unknown:" + gap.IncompleteReason
		}
		state.gapEvidenceIDs[gap.ID] = map[string]bool{}
		state.findingsByGap[gap.ID] = []Finding{}
		if gapHasRegisteredCapability(gap, specs) {
			continue
		}
		state.gapStates[gap.ID] = "unsupported:capability_not_registered"
		if err := state.eventCall("gap_unsupported", "", gap.Domain, "capability_not_registered", 0, "", gap.ID); err != nil {
			return err
		}
		state.domain(gap.Domain).Status = "partial"
		state.report.Status = "partial"
	}
	return nil
}

func gapHasRegisteredCapability(gap Gap, specs []ToolSpec) bool {
	for _, spec := range specs {
		if spec.Domain == gap.Domain && slices.Contains(spec.Capabilities, gap.Capability) {
			return true
		}
	}
	return false
}

func seedVerifiedFacts(state *execution) {
	for _, verified := range state.request.VerifiedFacts {
		fact := cloneFact(verified.Fact)
		verified.Fact = fact
		state.factsByID[fact.ID] = fact
		state.verifiedFactsByID[fact.ID] = verified
		state.evidenceIDs[fact.ID] = true
		state.gapEvidenceIDs[verified.GapID][fact.ID] = true
	}
}

func acceptExecutionHistory(state *execution) (int, error) {
	previousRound, err := state.acceptPriorToolResults()
	if err != nil {
		if sinkErr := state.event("input", "", "", "inconsistent_prior_observation", 0); sinkErr != nil {
			return 0, sinkErr
		}
		return 0, err
	}
	state.report.ToolCalls += state.request.PriorKnowledgeReadCount
	appendCanonicalFindings(state)
	state.reuseCanonicalChecks()
	return previousRound, nil
}

func appendCanonicalFindings(state *execution) {
	for _, evaluation := range state.request.CanonicalEvaluations {
		findings := state.domain(evaluation.Domain)
		finding := Finding{
			Domain: evaluation.Domain, Capability: evaluation.CapabilityID,
			RuleID: "canonical:" + evaluation.ID, Relation: evaluation.Relation,
			Summary: evaluation.ReasonCode, ReasonCode: evaluation.ReasonCode, Citations: []Citation{},
		}
		findings.Findings = append(findings.Findings, finding)
	}
}

func remainingPlannerTime(timeout time.Duration, elapsed *int64) time.Duration {
	remaining := timeout
	if elapsed == nil {
		return remaining
	}
	if *elapsed >= remaining.Milliseconds() {
		return 0
	}
	return remaining - time.Duration(*elapsed)*time.Millisecond
}

func recoveredElapsedBudget(priorAttempt, currentAttempt *int64, checkpointElapsed int64) (*int64, error) {
	if checkpointElapsed < 0 {
		return nil, steps.ErrCorrupt
	}
	priorElapsed := int64(0)
	hasPriorElapsed := priorAttempt != nil
	if priorAttempt != nil {
		priorElapsed = *priorAttempt
	}
	currentElapsed := int64(0)
	hasCurrentElapsed := currentAttempt != nil
	if currentAttempt != nil {
		currentElapsed = *currentAttempt
	}
	if priorElapsed < 0 || currentElapsed < 0 {
		return nil, steps.ErrCorrupt
	}
	if checkpointElapsed > currentElapsed {
		currentElapsed = checkpointElapsed
	}
	const maxInt64 = int64(1<<63 - 1)
	if currentElapsed > maxInt64-priorElapsed {
		return nil, steps.ErrCorrupt
	}
	if !hasPriorElapsed && !hasCurrentElapsed && checkpointElapsed == 0 {
		return nil, nil
	}
	total := priorElapsed + currentElapsed
	return &total, nil
}

type roundResults struct {
	calls []Call
	reads []KnowledgeReadRequest
	err   error
}

func (r *Runtime) runRounds(ctx context.Context, state *execution, previousRound int, remainingTime time.Duration) ([]Call, []KnowledgeReadRequest, error) {
	result := roundResults{calls: make([]Call, 0, r.config.MaxCalls), reads: make([]KnowledgeReadRequest, 0, KnowledgeReadMaxCalls)}
	for round := previousRound + 1; round <= r.config.MaxRounds && state.report.ToolCalls < r.config.MaxCalls && remainingTime > 0; round++ {
		if !r.runRound(ctx, state, round, &result) {
			break
		}
	}
	return result.calls, result.reads, result.err
}

func (r *Runtime) runRound(ctx context.Context, state *execution, round int, result *roundResults) bool {
	state.round = round
	state.activeGaps = state.planningGaps()
	if len(state.activeGaps) == 0 {
		return false
	}
	state.roundProgress = false
	state.roundEvidenceIDs = []string{}
	state.roundResolvedIDs = []string{}
	state.report.Plan = Plan{Calls: []Call{}}
	appendRoundEntry(state, round)
	_, result.err = r.runnable.Invoke(ctx, state)
	if state.sinkErr != nil {
		result.err = state.sinkErr
	}
	index := len(state.report.Rounds) - 1
	result.calls = append(result.calls, state.report.Plan.Calls...)
	result.reads = append(result.reads, state.report.Plan.KnowledgeReads...)
	state.report.Rounds[index].NewEvidenceIDs = slices.Clone(state.roundEvidenceIDs)
	state.report.Rounds[index].ResolvedGapIDs = slices.Clone(state.roundResolvedIDs)
	if shouldRecordCancellation(ctx, state, result.err) {
		if sinkErr := state.event("run_cancelled", "", "", "cancelled_or_deadline", 0); sinkErr != nil {
			result.err = errors.Join(result.err, sinkErr)
		}
	}
	if result.err != nil {
		finishFailedRound(ctx, state, index, result.err)
		return false
	}
	return finishSuccessfulRound(state, round, index, r.config)
}

func appendRoundEntry(state *execution, round int) {
	entry := PlanRound{Round: round, Status: "accepted", GapIDs: make([]string, 0, len(state.activeGaps)),
		Calls: []PlannedCall{}, NewEvidenceIDs: []string{}, ResolvedGapIDs: []string{}}
	for _, gap := range state.activeGaps {
		entry.GapIDs = append(entry.GapIDs, gap.ID)
	}
	state.report.Rounds = append(state.report.Rounds, entry)
}

func shouldRecordCancellation(ctx context.Context, state *execution, err error) bool {
	return err != nil && state.sinkErr == nil && (ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded))
}

func finishFailedRound(ctx context.Context, state *execution, index int, err error) {
	if state.termination == "guard_rejected" {
		state.report.Rounds[index].Status = "guard_rejected"
		state.report.Rounds[index].TerminationCode = new("invalid_or_unauthorized_plan")
		if state.round == 1 && state.report.ToolCalls == 0 {
			state.report.Status = "rejected"
		} else {
			state.report.Status = "partial"
		}
		return
	}
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		state.report.Rounds[index].Status = "cancelled"
		state.report.Rounds[index].TerminationCode = new("cancelled_or_deadline")
		state.report.Status = "cancelled"
		return
	}
	state.report.Rounds[index].Status = "failed"
	state.report.Rounds[index].TerminationCode = new("runtime_failure")
	state.report.Status = "partial"
}

func finishSuccessfulRound(state *execution, round, index int, config Config) bool {
	unresolved := state.remainingGaps()
	switch {
	case state.termination == "evidence_budget_exhausted":
		state.report.Rounds[index].Status = "budget_exhausted"
		state.report.Rounds[index].TerminationCode = new("evidence_budget_exhausted")
		state.report.Status = "partial"
		state.activeGaps = nil
	case len(unresolved) == 0:
		state.report.Rounds[index].Status = "completed"
		if state.report.FallbackUsed {
			state.report.Status = "partial"
		} else {
			state.report.Status = "completed"
		}
	case !state.roundProgress:
		state.report.Rounds[index].Status = "no_progress"
		state.report.Rounds[index].TerminationCode = new("no_new_evidence_or_gap_change")
		state.report.Status = "partial"
		state.activeGaps = nil
	case state.report.ToolCalls >= config.MaxCalls:
		state.report.Rounds[index].Status = "budget_exhausted"
		state.report.Rounds[index].TerminationCode = new("max_calls_reached")
		state.report.Status = "partial"
		state.activeGaps = nil
	case round == config.MaxRounds:
		state.report.Rounds[index].Status = "partial"
		state.report.Rounds[index].TerminationCode = new("max_rounds_reached")
		state.report.Status = "partial"
		state.activeGaps = nil
	default:
		state.report.Rounds[index].Status = "partial"
	}
	return state.activeGaps != nil
}

func finalizeRunReport(state *execution, calls []Call, reads []KnowledgeReadRequest, runErr error, remainingTime time.Duration, config Config) {
	state.reconcileCanonicalChecks()
	finalizeEmptyPriorRun(state, remainingTime, config.MaxCalls)
	finalizeOpenGapsFromLastRound(state)
	state.report.Plan = Plan{Calls: calls, KnowledgeReads: reads}
	state.report.UnresolvedGapIDs = unresolvedGapIDs(state)
	finalizeReportStatus(state, runErr)
	state.report.Projection = buildAgentReview(state, config)
	if state.report.Projection != nil {
		state.report.Status = state.report.Projection.Status
		state.report.UnresolvedGapIDs = slices.Clone(state.report.Projection.UnresolvedGapIDs)
	}
}

func finalizeEmptyPriorRun(state *execution, remainingTime time.Duration, maxCalls int) {
	if state.termination != "" || len(state.report.Rounds) != 0 ||
		(len(state.request.PriorObservations) == 0 && state.request.PriorKnowledgeReadCount == 0) {
		return
	}
	reason := "max_rounds_reached"
	if remainingTime <= 0 {
		reason = "max_duration_reached"
	}
	if state.report.ToolCalls >= maxCalls {
		reason = "max_calls_reached"
	}
	state.report.Limitations = append(state.report.Limitations, "Planning stopped: "+reason)
	for _, gap := range state.request.Gaps {
		if state.gapStates[gap.ID] == "open" {
			state.gapStates[gap.ID] = "unknown:" + reason
		}
	}
	state.report.Status = "partial"
}

func finalizeOpenGapsFromLastRound(state *execution) {
	if len(state.report.Rounds) == 0 {
		return
	}
	last := state.report.Rounds[len(state.report.Rounds)-1]
	if last.TerminationCode == nil {
		return
	}
	for _, gap := range state.request.Gaps {
		if state.gapStates[gap.ID] == "open" {
			state.gapStates[gap.ID] = "unknown:" + *last.TerminationCode
		}
	}
}

func unresolvedGapIDs(state *execution) []string {
	ids := make([]string, 0, len(state.request.Gaps))
	for _, gap := range state.request.Gaps {
		if !state.resolved[gap.ID] {
			ids = append(ids, gap.ID)
		}
	}
	return ids
}

func finalizeReportStatus(state *execution, runErr error) {
	if len(state.report.UnresolvedGapIDs) == 0 && len(state.report.Rounds) == 0 && runErr == nil {
		state.report.Status = "completed"
	}
	if len(state.report.UnresolvedGapIDs) > 0 && state.report.Status == "completed" {
		state.report.Status = "partial"
	}
}

func requestEvidenceBytes(request Request) int {
	total := 0
	if !addEvidenceSources(&total, request.Evidence) || !addKnowledgeReferenceBytes(&total, request.Knowledge) ||
		!addVerifiedFactBytes(&total, request.VerifiedFacts) || !addPriorFindingBytes(&total, request.PriorObservations) {
		return maxEvidenceBytes + 1
	}
	return total
}

func addEvidenceSources(total *int, evidence []Evidence) bool {
	for _, item := range evidence {
		if !addEvidenceBytes(total, len(item.Text)) {
			return false
		}
	}
	return true
}

func addKnowledgeReferenceBytes(total *int, references []KnowledgeReference) bool {
	for _, ref := range references {
		if !addEvidenceFields(total, ref.Summary, ref.Applicability, ref.Exclusions, ref.CheckAction, ref.MinimumEvidence,
			ref.Counterexamples, ref.SemanticChecks, ref.SourceSpans) {
			return false
		}
	}
	return true
}

func addVerifiedFactBytes(total *int, facts []VerifiedFact) bool {
	for _, verified := range facts {
		if !addEvidenceFields(total, verified.Fact.Value, verified.Fact.Unit, verified.Fact.Currency, verified.Fact.Citation.Quote) {
			return false
		}
	}
	return true
}

func addPriorFindingBytes(total *int, prior []PriorToolResult) bool {
	for _, result := range prior {
		if !addEvidenceBytes(total, returnedEvidenceBytes(result.Findings)) {
			return false
		}
	}
	return true
}

func addEvidenceFields(total *int, fields ...string) bool {
	for _, field := range fields {
		if !addEvidenceBytes(total, len(field)) {
			return false
		}
	}
	return true
}

func addEvidenceBytes(total *int, count int) bool {
	if count > maxEvidenceBytes-*total {
		*total = maxEvidenceBytes + 1
		return false
	}
	*total += count
	return true
}
