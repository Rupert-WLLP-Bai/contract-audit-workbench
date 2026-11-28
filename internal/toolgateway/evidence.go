// File metadata (manifest mirror):
// Purpose: logStoreFailure keeps the raw storage error in the server log and never in the client response, so an operator can see the SQLSTATE behind a 500 without the caller learning… Related `toolgateway` operations include parseToolArguments, decodeToolArgumentFields, parseToolSelection, requiredToolArgument.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-28
// Revision: r2
// Copyright: See LICENSE
// End file metadata.

package toolgateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
	"contractaudit/internal/rulepack"
	"contractaudit/internal/telecom"
	"contractaudit/internal/toolcontract"
)

type toolArguments struct {
	caseID       string
	runID        string
	attemptID    string
	capabilityID string
	deadline     time.Time
}

type evidencePayload struct {
	SchemaVersion string         `json:"schema_version"`
	ToolVersion   string         `json:"tool_version"`
	CaseID        string         `json:"case_id"`
	RunID         string         `json:"run_id"`
	AttemptID     string         `json:"attempt_id"`
	CapabilityID  string         `json:"capability_id"`
	Status        string         `json:"status"`
	Facts         []evidenceFact `json:"facts"`
}

type evidenceFact struct {
	RuleID            string             `json:"rule_id"`
	ObjectRef         string             `json:"object_ref"`
	Value             string             `json:"value"`
	Unit              string             `json:"unit"`
	MeasurementWindow string             `json:"measurement_window,omitempty"`
	TimeZone          string             `json:"time_zone,omitempty"`
	Calendar          string             `json:"calendar,omitempty"`
	OutageDefinition  string             `json:"outage_definition,omitempty"`
	Exclusions        []string           `json:"exclusions,omitempty"`
	Basis             string             `json:"basis,omitempty"`
	Citations         []evidenceCitation `json:"citations"`
}

type evidenceCitation struct {
	DocumentID           string `json:"document_id"`
	Filename             string `json:"filename"`
	DocumentRole         string `json:"document_role"`
	OriginalDigest       string `json:"original_digest"`
	ParsedDocumentID     string `json:"parsed_document_id"`
	ParserID             string `json:"parser_id"`
	ParserVersion        string `json:"parser_version"`
	ConfigHash           string `json:"config_hash"`
	NormalizationVersion string `json:"normalization_version"`
	NormalizedDigest     string `json:"normalized_digest"`
	ArtifactDigest       string `json:"artifact_digest"`
	SourceVersion        string `json:"source_version"`
	SourceDigest         string `json:"source_digest"`
	Start                int    `json:"start"`
	End                  int    `json:"end"`
	Quote                string `json:"quote"`
}

type frozenSource struct {
	document toolcontract.OriginalDocument
	parsed   *toolcontract.ParsedDocument
	text     string
}

var capabilityRuleIDs = map[string]string{
	"dedicated_line.minimum_bandwidth":    "ENT-TECH-BW-001",
	"dedicated_line.monthly_availability": "ENT-TECH-SLA-001",
	"payment.advance_ratio.ceiling":       "ENT-COM-ADV-001",
}

func parseToolArguments(raw json.RawMessage) (toolArguments, *rpcFailure) {
	fields, failure := decodeToolArgumentFields(raw)
	if failure != nil {
		return toolArguments{}, failure
	}
	args, failure := parseToolSelection(fields)
	if failure != nil {
		return toolArguments{}, failure
	}
	deadline, failure := parseToolDeadline(fields)
	if failure != nil {
		return toolArguments{}, failure
	}
	args.deadline = deadline
	return args, nil
}

func decodeToolArgumentFields(raw json.RawMessage) (map[string]json.RawMessage, *rpcFailure) {
	fields, err := decodeJSONObject(raw)
	if err != nil {
		return nil, invalidParams("arguments must be one JSON object.")
	}
	for key := range fields {
		switch key {
		case "case_id", "run_id", "attempt_id", "capability_id", "deadline":
		default:
			return nil, invalidParams("arguments contain an unsupported field.")
		}
	}
	return fields, nil
}

func parseToolSelection(fields map[string]json.RawMessage) (toolArguments, *rpcFailure) {
	var args toolArguments
	var ok bool
	args.caseID, ok = requiredToolArgument(fields, "case_id")
	if !ok {
		return toolArguments{}, invalidParams("All evidence selection fields are required strings.")
	}
	args.runID, ok = requiredToolArgument(fields, "run_id")
	if !ok {
		return toolArguments{}, invalidParams("All evidence selection fields are required strings.")
	}
	args.attemptID, ok = requiredToolArgument(fields, "attempt_id")
	if !ok {
		return toolArguments{}, invalidParams("All evidence selection fields are required strings.")
	}
	args.capabilityID, ok = requiredToolArgument(fields, "capability_id")
	if !ok {
		return toolArguments{}, invalidParams("All evidence selection fields are required strings.")
	}
	if !validIdentifier(args.caseID) || !validIdentifier(args.runID) || !validIdentifier(args.attemptID) {
		return toolArguments{}, invalidParams("Case, run, and attempt identities must be bounded identifiers.")
	}
	if _, ok := capabilityRuleIDs[args.capabilityID]; !ok {
		return toolArguments{}, invalidParams("Capability is not supported by this tool version.")
	}
	return args, nil
}

func requiredToolArgument(fields map[string]json.RawMessage, key string) (string, bool) {
	value, err := stringField(fields, key)
	return value, err == nil && value != ""
}

func parseToolDeadline(fields map[string]json.RawMessage) (time.Time, *rpcFailure) {
	deadlineText, err := stringField(fields, "deadline")
	if err != nil || len(deadlineText) > 64 {
		return time.Time{}, invalidParams("A bounded RFC3339 deadline is required.")
	}
	deadline, err := time.Parse(time.RFC3339Nano, deadlineText)
	now := time.Now()
	if err != nil || !deadline.After(now) || deadline.After(now.Add(time.Duration(maxCallDeadline)*time.Second)) {
		return time.Time{}, &rpcFailure{status: http.StatusBadRequest, code: codeInvalidParams, message: "Deadline must be in the future and no more than 60 seconds away.", data: map[string]string{"code": "invalid_deadline"}}
	}
	return deadline, nil
}

func validIdentifier(value string) bool {
	if value == "" || len(value) > 128 || strings.TrimSpace(value) != value {
		return false
	}
	for i := range value {
		if !validIdentifierCharacter(value[i]) {
			return false
		}
	}
	return true
}

func validIdentifierCharacter(c byte) bool {
	if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
		return true
	}
	return validIdentifierPunctuation(c)
}

func validIdentifierPunctuation(c byte) bool {
	return strings.ContainsRune("-_.:", rune(c))
}

// logStoreFailure keeps the raw storage error in the server log and never in the
// client response, so an operator can see the SQLSTATE behind a 500 without the
// caller learning anything about the store.
func logStoreFailure(operation string, err error) {
	if err == nil {
		return
	}
	message := strings.ReplaceAll(err.Error(), "\n", " ")
	if len(message) > 400 {
		message = message[:400]
	}
	log.Printf("tool gateway %s failed: %s", operation, message)
}

func (h *handler) callFrozenEvidence(parent context.Context, user accounts.User, args toolArguments) ([]byte, *rpcFailure) {
	parent = nonNilContext(parent)
	ctx, cancel := context.WithDeadline(parent, args.deadline)
	defer cancel()
	workspace, failure := h.loadFrozenWorkspace(ctx, user, args)
	if failure != nil {
		return nil, failure
	}
	callID, failure := h.reserveFrozenEvidenceCall(parent, ctx, user, args)
	if failure != nil {
		return nil, failure
	}
	return h.completeFrozenEvidenceCall(parent, ctx, user, args, workspace, callID)
}

func nonNilContext(parent context.Context) context.Context {
	if parent == nil {
		return context.Background()
	}
	return parent
}

func (h *handler) loadFrozenWorkspace(ctx context.Context, user accounts.User, args toolArguments) (toolcontract.FrozenWorkspace, *rpcFailure) {
	if err := ctx.Err(); err != nil {
		return toolcontract.FrozenWorkspace{}, storeFailure(ctx, err)
	}
	workspace, err := h.store.ReadToolEvidence(user, args.caseID, args.runID, args.attemptID)
	if err != nil {
		logStoreFailure("workspace_attempt", err)
		return toolcontract.FrozenWorkspace{}, storeFailure(ctx, err)
	}
	if failure := validateWorkspaceBinding(user, args, workspace); failure != nil {
		return toolcontract.FrozenWorkspace{}, failure
	}
	if !toolcontract.SupportsDedicatedLineService(workspace.Case.BusinessLine, workspace.Case.Scenario, workspace.Case.ContractType) {
		return toolcontract.FrozenWorkspace{}, &rpcFailure{status: http.StatusUnprocessableEntity, code: codeInvalidParams, message: "This capability is only available for enterprise dedicated-line service cases.", data: map[string]string{"code": "unsupported_case_scope"}}
	}
	if err := ctx.Err(); err != nil {
		return toolcontract.FrozenWorkspace{}, storeFailure(ctx, err)
	}
	return workspace, nil
}

func (h *handler) reserveFrozenEvidenceCall(parent, ctx context.Context, user accounts.User, args toolArguments) (string, *rpcFailure) {
	callID, err := h.store.ReserveToolCall(ctx, user, toolcontract.CallRequest{
		CaseID: args.caseID, RunID: args.runID, AttemptID: args.attemptID,
		CapabilityID: args.capabilityID, ToolVersion: toolcontract.EvidenceToolVersion, Deadline: args.deadline,
	})
	if err != nil {
		logStoreFailure("reserve_tool_call", err)
		if callID != "" {
			if finishErr := h.finishCall(user, callID, completionStatus(parent, ctx), 0); finishErr != nil {
				return "", toolAccountingFailure()
			}
		}
		return "", storeFailure(ctx, err)
	}
	if callID == "" {
		return "", invalidReservationFailure()
	}
	return callID, nil
}

func toolAccountingFailure() *rpcFailure {
	return &rpcFailure{status: http.StatusServiceUnavailable, code: codeInternalError, message: "Tool-call accounting could not be completed."}
}

func invalidReservationFailure() *rpcFailure {
	return &rpcFailure{status: http.StatusInternalServerError, code: codeInternalError, message: "Gateway storage returned an invalid reservation."}
}

func (h *handler) completeFrozenEvidenceCall(parent, ctx context.Context, user accounts.User, args toolArguments, workspace toolcontract.FrozenWorkspace, callID string) ([]byte, *rpcFailure) {
	status := "failed"
	var outputBytes int64
	finish := func() *rpcFailure {
		if failure := h.finishCall(user, callID, status, outputBytes); failure != nil {
			return toolAccountingFailure()
		}
		return nil
	}
	fail := func(failure *rpcFailure) ([]byte, *rpcFailure) {
		status = completionStatus(parent, ctx)
		if finishFailure := finish(); finishFailure != nil {
			return nil, finishFailure
		}
		return nil, failure
	}

	payload, failure := h.readStableEvidencePayload(ctx, user, args, workspace)
	if failure != nil {
		return fail(failure)
	}
	encoded, failure := encodeEvidenceResult(payload)
	if failure != nil {
		return fail(failure)
	}
	if err := ctx.Err(); err != nil {
		return fail(storeFailure(ctx, err))
	}
	outputBytes = int64(len(encoded))
	status = "completed"
	if failure := finish(); failure != nil {
		return nil, failure
	}
	return encoded, nil
}

func (h *handler) readStableEvidencePayload(ctx context.Context, user accounts.User, args toolArguments, workspace toolcontract.FrozenWorkspace) (evidencePayload, *rpcFailure) {
	payload, err := buildEvidencePayload(ctx, user, args, workspace)
	if err != nil {
		return evidencePayload{}, evidenceFailure(ctx, err)
	}
	if err := ctx.Err(); err != nil {
		return evidencePayload{}, storeFailure(ctx, err)
	}
	current, err := h.store.ReadToolEvidence(user, args.caseID, args.runID, args.attemptID)
	if err != nil {
		logStoreFailure("workspace_recheck", err)
		return evidencePayload{}, storeFailure(ctx, err)
	}
	if failure := validateWorkspaceBinding(user, args, current); failure != nil {
		return evidencePayload{}, failure
	}
	if workspaceSignature(workspace) != workspaceSignature(current) {
		return evidencePayload{}, &rpcFailure{status: http.StatusConflict, code: codeInternalError, message: "Frozen attempt evidence changed during the read.", data: map[string]string{"code": "frozen_attempt_changed"}}
	}
	if err := ctx.Err(); err != nil {
		return evidencePayload{}, storeFailure(ctx, err)
	}
	return payload, nil
}

func encodeEvidenceResult(payload evidencePayload) ([]byte, *rpcFailure) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, &rpcFailure{status: http.StatusInternalServerError, code: codeInternalError, message: "Evidence result could not be serialized."}
	}
	if len(encoded) > maxToolResult {
		return nil, &rpcFailure{status: http.StatusRequestEntityTooLarge, code: codeInternalError, message: "Evidence result exceeds the configured output limit.", data: map[string]string{"code": "tool_output_too_large"}}
	}
	return encoded, nil
}

func completionStatus(parent, callCtx context.Context) string {
	if parent != nil && errors.Is(parent.Err(), context.Canceled) {
		return "cancelled"
	}
	if callCtx != nil && errors.Is(callCtx.Err(), context.Canceled) {
		return "cancelled"
	}
	return "failed"
}

func validateWorkspaceBinding(user accounts.User, args toolArguments, workspace toolcontract.FrozenWorkspace) *rpcFailure {
	tenantID := accounts.Tenant(user)
	if !workspaceCaseMatches(tenantID, args, workspace) || !workspaceAttemptMatches(args, workspace) {
		return &rpcFailure{status: http.StatusNotFound, code: codeInternalError, message: "No matching frozen attempt is available."}
	}
	return nil
}

func workspaceCaseMatches(tenantID string, args toolArguments, workspace toolcontract.FrozenWorkspace) bool {
	return workspace.Case.ID == args.caseID && workspace.Case.TenantID == tenantID && workspace.SnapshotRunID == args.runID
}

func workspaceAttemptMatches(args toolArguments, workspace toolcontract.FrozenWorkspace) bool {
	if workspace.Attempt == nil {
		return false
	}
	attempt := workspace.Attempt
	return attempt.ID == args.attemptID && attempt.RunID == args.runID && attempt.HistoryKind == "frozen" && attempt.InputHash != nil && *attempt.InputHash != ""
}

func evidenceFailure(ctx context.Context, err error) *rpcFailure {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return storeFailure(ctx, err)
	}
	var public *fault.Error
	if errors.As(err, &public) {
		return storeFailure(ctx, err)
	}
	if errors.Is(err, errFrozenIdentity) {
		return &rpcFailure{status: http.StatusConflict, code: codeInternalError, message: "Frozen evidence identity is incomplete or inconsistent.", data: map[string]string{"code": "frozen_evidence_integrity"}}
	}
	if errors.Is(err, errEvidenceLimit) {
		return &rpcFailure{status: http.StatusRequestEntityTooLarge, code: codeInternalError, message: "Frozen evidence exceeds the configured processing limit.", data: map[string]string{"code": "evidence_too_large"}}
	}
	return &rpcFailure{status: http.StatusInternalServerError, code: codeInternalError, message: "Frozen evidence could not be read."}
}

var (
	errFrozenIdentity = errors.New("frozen evidence identity mismatch")
	errEvidenceLimit  = errors.New("evidence processing limit exceeded")
)

func buildEvidencePayload(ctx context.Context, user accounts.User, args toolArguments, workspace toolcontract.FrozenWorkspace) (evidencePayload, error) {
	if err := ctx.Err(); err != nil {
		return evidencePayload{}, err
	}
	pinned, err := pinnedDocumentIDs(workspace.Attempt.ParsedDocumentIDs)
	if err != nil {
		return evidencePayload{}, err
	}
	sources, ruleSources, err := selectFrozenSources(ctx, user, args, workspace, pinned)
	if err != nil {
		return evidencePayload{}, err
	}
	facts, err := telecom.Extract(rulepack.Request{
		BusinessLine: workspace.Case.BusinessLine, Scenario: workspace.Case.Scenario,
		ContractType: workspace.Case.ContractType, Sources: ruleSources,
	})
	if err != nil {
		return evidencePayload{}, err
	}
	selected, err := selectCapabilityFacts(ctx, facts, args.capabilityID)
	if err != nil {
		return evidencePayload{}, err
	}
	evidence, err := assembleEvidence(ctx, user, args, sources, selected)
	if err != nil {
		return evidencePayload{}, err
	}
	encoded, err := json.Marshal(evidence)
	if err != nil {
		return evidencePayload{}, fmt.Errorf("encode evidence payload: %w", err)
	}
	if len(encoded) > maxToolResult {
		return evidencePayload{}, errEvidenceLimit
	}
	return evidence, nil
}

func pinnedDocumentIDs(ids []string) (map[string]struct{}, error) {
	pinned := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id == "" {
			return nil, errFrozenIdentity
		}
		if _, exists := pinned[id]; exists {
			return nil, errFrozenIdentity
		}
		pinned[id] = struct{}{}
	}
	if len(pinned) > maxWorkspaceDocs {
		return nil, errEvidenceLimit
	}
	return pinned, nil
}

func selectFrozenSources(ctx context.Context, user accounts.User, args toolArguments, workspace toolcontract.FrozenWorkspace, pinned map[string]struct{}) ([]frozenSource, []rulepack.Source, error) {
	sources := make([]frozenSource, 0, len(pinned))
	ruleSources := make([]rulepack.Source, 0, len(pinned))
	seenPinned := make(map[string]struct{}, len(pinned))
	totalBytes := 0
	for _, item := range workspace.Documents {
		source, ruleSource, include, bytes, err := collectFrozenSource(ctx, item, user, args, pinned, seenPinned)
		if err != nil {
			return nil, nil, err
		}
		if !include {
			continue
		}
		totalBytes += bytes
		if totalBytes > maxSourceBytes {
			return nil, nil, errEvidenceLimit
		}
		sources = append(sources, source)
		ruleSources = append(ruleSources, ruleSource)
	}
	if err := finalizeFrozenSources(sources, ruleSources, seenPinned, pinned); err != nil {
		return nil, nil, err
	}
	return sources, ruleSources, nil
}

func collectFrozenSource(ctx context.Context, item toolcontract.EvidenceDocument, user accounts.User, args toolArguments, pinned, seen map[string]struct{}) (frozenSource, rulepack.Source, bool, int, error) {
	if err := ctx.Err(); err != nil {
		return frozenSource{}, rulepack.Source{}, false, 0, err
	}
	parsed := item.ParsedDocument
	if parsed == nil {
		return frozenSource{}, rulepack.Source{}, false, 0, nil
	}
	if _, selected := pinned[parsed.ID]; !selected {
		return frozenSource{}, rulepack.Source{}, false, 0, nil
	}
	if _, exists := seen[parsed.ID]; exists {
		return frozenSource{}, rulepack.Source{}, false, 0, errFrozenIdentity
	}
	seen[parsed.ID] = struct{}{}
	source, ruleSource, include, err := selectedFrozenSource(item, user, args)
	if err != nil || !include {
		return source, ruleSource, include, 0, err
	}
	return source, ruleSource, true, len(source.text), nil
}

func finalizeFrozenSources(sources []frozenSource, ruleSources []rulepack.Source, seenPinned, pinned map[string]struct{}) error {
	if len(seenPinned) != len(pinned) {
		return errFrozenIdentity
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].document.ID < sources[j].document.ID })
	sort.Slice(ruleSources, func(i, j int) bool { return ruleSources[i].ID < ruleSources[j].ID })
	return nil
}

func selectedFrozenSource(item toolcontract.EvidenceDocument, user accounts.User, args toolArguments) (frozenSource, rulepack.Source, bool, error) {
	if err := validateFrozenDocumentIdentity(item, user, args); err != nil {
		return frozenSource{}, rulepack.Source{}, false, err
	}
	parsed := item.ParsedDocument
	if item.Document.Role != "draft_contract" || !item.Ready || parsed.Status != "ready" {
		return frozenSource{}, rulepack.Source{}, false, nil
	}
	digest, err := validateFrozenParsedDocument(item)
	if err != nil {
		return frozenSource{}, rulepack.Source{}, false, err
	}
	source := frozenSource{document: item.Document, parsed: parsed, text: parsed.Text}
	ruleSource := rulepack.Source{ID: item.Document.ID, Version: parsed.ID, TenantID: item.Document.TenantID, CaseID: item.Document.CaseID, Role: item.Document.Role, Digest: digest, Text: parsed.Text}
	return source, ruleSource, true, nil
}

func validateFrozenDocumentIdentity(item toolcontract.EvidenceDocument, user accounts.User, args toolArguments) error {
	parsed := item.ParsedDocument
	if item.Document.CaseID != args.caseID || item.Document.TenantID != accounts.Tenant(user) || item.Document.Digest == "" || parsed.DocumentID != item.Document.ID || parsed.OriginalDigest != item.Document.Digest || parsed.ArtifactDigest == "" {
		return errFrozenIdentity
	}
	return nil
}

func validateFrozenParsedDocument(item toolcontract.EvidenceDocument) (string, error) {
	parsed := item.ParsedDocument
	if !validFrozenParsedText(item) {
		return "", errFrozenIdentity
	}
	digest := sha256.Sum256([]byte(parsed.Text))
	normalizedDigest := hex.EncodeToString(digest[:])
	if normalizedDigest != parsed.NormalizedDigest {
		return "", errFrozenIdentity
	}
	return normalizedDigest, nil
}

func validFrozenParsedText(item toolcontract.EvidenceDocument) bool {
	parsed := item.ParsedDocument
	return parsed.ParserID != "" && parsed.ParserVersion != "" && parsed.ConfigHash != "" &&
		parsed.NormalizationVersion != "" && parsed.NormalizedDigest != "" && parsed.Text != "" &&
		item.Text == parsed.Text && utf8.ValidString(parsed.Text)
}

func selectCapabilityFacts(ctx context.Context, facts []rulepack.Fact, capabilityID string) ([]rulepack.Fact, error) {
	wantedRule := capabilityRuleIDs[capabilityID]
	selected := make([]rulepack.Fact, 0, len(facts))
	for _, fact := range facts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if fact.RuleID == wantedRule {
			selected = append(selected, fact)
		}
	}
	if len(selected) > maxFacts {
		return nil, errEvidenceLimit
	}
	return selected, nil
}

func assembleEvidence(ctx context.Context, user accounts.User, args toolArguments, sources []frozenSource, selected []rulepack.Fact) (evidencePayload, error) {
	sourceByID := make(map[string]frozenSource, len(sources))
	for _, source := range sources {
		sourceByID[source.document.ID] = source
	}
	evidence := evidencePayload{
		SchemaVersion: toolcontract.EvidenceSchemaVersion, ToolVersion: toolcontract.EvidenceToolVersion,
		CaseID: args.caseID, RunID: args.runID, AttemptID: args.attemptID, CapabilityID: args.capabilityID,
		Status: "no_supported_statement", Facts: make([]evidenceFact, 0, len(selected)),
	}
	for _, fact := range selected {
		if err := ctx.Err(); err != nil {
			return evidencePayload{}, err
		}
		item, err := evidenceFactFromRuleFact(fact, sourceByID, user, args)
		if err != nil {
			return evidencePayload{}, err
		}
		evidence.Facts = append(evidence.Facts, item)
	}
	sort.Slice(evidence.Facts, func(i, j int) bool {
		left, right := evidence.Facts[i], evidence.Facts[j]
		if left.RuleID != right.RuleID {
			return left.RuleID < right.RuleID
		}
		if left.Citations[0].DocumentID != right.Citations[0].DocumentID {
			return left.Citations[0].DocumentID < right.Citations[0].DocumentID
		}
		return left.Citations[0].Start < right.Citations[0].Start
	})
	if len(evidence.Facts) > 0 {
		evidence.Status = "found"
	}
	return evidence, nil
}

func evidenceFactFromRuleFact(fact rulepack.Fact, sourceByID map[string]frozenSource, user accounts.User, args toolArguments) (evidenceFact, error) {
	item := evidenceFact{RuleID: fact.RuleID, ObjectRef: fact.ObjectRef, Value: fact.Value, Unit: fact.Unit, MeasurementWindow: fact.MeasurementWindow, TimeZone: fact.TimeZone, Calendar: fact.Calendar, OutageDefinition: fact.OutageDefinition, Exclusions: fact.Exclusions, Basis: fact.Basis, Citations: make([]evidenceCitation, 0, len(fact.Citations))}
	for _, cite := range fact.Citations {
		citation, err := frozenCitation(cite, sourceByID, user, args)
		if err != nil {
			return evidenceFact{}, err
		}
		item.Citations = append(item.Citations, citation)
	}
	if len(item.Citations) == 0 {
		return evidenceFact{}, errFrozenIdentity
	}
	return item, nil
}

func frozenCitation(cite rulepack.Citation, sources map[string]frozenSource, user accounts.User, args toolArguments) (evidenceCitation, error) {
	source, ok := sources[cite.SourceID]
	if !validCitationBinding(cite, source, ok, user, args) {
		return evidenceCitation{}, errFrozenIdentity
	}
	if !validCitationQuote(cite, source.text) {
		return evidenceCitation{}, errFrozenIdentity
	}
	return evidenceCitation{DocumentID: source.document.ID, Filename: source.document.Filename, DocumentRole: source.document.Role, OriginalDigest: source.document.Digest, ParsedDocumentID: source.parsed.ID, ParserID: source.parsed.ParserID, ParserVersion: source.parsed.ParserVersion, ConfigHash: source.parsed.ConfigHash, NormalizationVersion: source.parsed.NormalizationVersion, NormalizedDigest: source.parsed.NormalizedDigest, ArtifactDigest: source.parsed.ArtifactDigest, SourceVersion: cite.SourceVersion, SourceDigest: cite.SourceDigest, Start: cite.Start, End: cite.End, Quote: cite.Quote}, nil
}

func validCitationBinding(cite rulepack.Citation, source frozenSource, exists bool, user accounts.User, args toolArguments) bool {
	return exists && cite.CaseID == args.caseID && cite.TenantID == accounts.Tenant(user) && cite.SourceVersion == source.parsed.ID && cite.SourceDigest == source.parsed.NormalizedDigest
}

func validCitationQuote(cite rulepack.Citation, text string) bool {
	runes := []rune(text)
	return cite.Start >= 0 && cite.End >= cite.Start && cite.End <= len(runes) && cite.End-cite.Start <= maxQuoteRunes && string(runes[cite.Start:cite.End]) == cite.Quote
}

func workspaceSignature(workspace toolcontract.FrozenWorkspace) string {
	attempt := workspace.Attempt
	pinned := make(map[string]struct{}, len(attempt.ParsedDocumentIDs))
	for _, id := range attempt.ParsedDocumentIDs {
		pinned[id] = struct{}{}
	}
	items := make([]toolcontract.EvidenceDocument, 0, len(pinned))
	for _, item := range workspace.Documents {
		if item.ParsedDocument == nil {
			continue
		}
		if _, selected := pinned[item.ParsedDocument.ID]; selected {
			items = append(items, item)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Document.ID < items[j].Document.ID })
	var builder strings.Builder
	builder.Grow(128 + len(items)*256)
	inputHash := ""
	if attempt.InputHash != nil {
		inputHash = *attempt.InputHash
	}
	fmt.Fprintf(&builder, "%s\x00%s\x00%s\x00%s\x00%s\x00", workspace.Case.ID, workspace.Case.TenantID, workspace.SnapshotRunID, attempt.ID, inputHash)
	for _, item := range items {
		parsed := item.ParsedDocument
		fmt.Fprintf(&builder, "%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00", item.Document.ID, item.Document.Digest, parsed.ID, parsed.OriginalDigest, parsed.ParserID, parsed.ParserVersion, parsed.ConfigHash, parsed.NormalizationVersion, parsed.NormalizedDigest+":"+parsed.ArtifactDigest)
	}
	return builder.String()
}
