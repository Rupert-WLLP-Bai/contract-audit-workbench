// File metadata (manifest mirror):
// Purpose: Publishes rule results: materializes engine drafts into findings, exposes attempt state reads, verified review digests and usage summaries.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-26
// Updated: 2026-11-26
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"context"
	"sort"
	"time"

	"contractaudit/internal/engine"

	"github.com/jackc/pgx/v5"
)

func (st state) latestAttempt(runID string) (Attempt, bool) {
	var latest Attempt
	ok := false
	for _, attempt := range st.Attempts {
		if attempt.RunID == runID && (!ok || attempt.Ordinal > latest.Ordinal) {
			latest, ok = attempt, true
		}
	}
	return latest, ok
}

func (st state) attemptByID(attemptID string) (Attempt, bool) {
	for _, attempt := range st.Attempts {
		if attempt.ID == attemptID {
			return attempt, true
		}
	}
	return Attempt{}, false
}

func (st state) attemptInput(attemptID string) (AttemptInput, bool) {
	for _, input := range st.AttemptInputs {
		if input.AttemptID == attemptID {
			return input, true
		}
	}
	return AttemptInput{}, false
}

func (st state) runByID(runID string) (Run, bool) {
	for _, run := range st.Runs {
		if run.ID == runID {
			return run, true
		}
	}
	return Run{}, false
}

func (st state) executionEvents(attemptID string) []ExecutionEvent {
	var out []ExecutionEvent
	for _, event := range st.ExecutionEvents {
		if event.AttemptID == attemptID {
			out = append(out, event)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out
}

func (st state) documentsForAttempt(run Run, attemptID string) []Interpreted {
	if input, ok := st.attemptInput(attemptID); ok {
		return interpretedFromFrozen(input.Documents)
	}
	out := make([]Interpreted, 0)
	for _, doc := range st.runDocuments(run) {
		out = append(out, Interpreted{Document: doc})
	}
	return out
}

func (st state) findingsForAttempt(runID, attemptID string) []Finding {
	var out []Finding
	for _, finding := range st.Findings {
		if finding.RunID == runID && finding.AttemptID == attemptID {
			out = append(out, finding)
		}
	}
	return out
}

func (st state) evaluationsForAttempt(runID, attemptID string) []ConstraintEval {
	var out []ConstraintEval
	for _, evaluation := range st.Evaluations {
		if evaluation.RunID == runID && evaluation.AttemptID == attemptID {
			out = append(out, evaluation)
		}
	}
	return out
}

func findingsForAttempt(st state, runID, attemptID string) []Finding {
	return st.findingsForAttempt(runID, attemptID)
}

func appendRunEvent(st *state, runID, stateName string) {
	seq := 0
	for _, event := range st.Events {
		if event.RunID == runID && event.Seq > seq {
			seq = event.Seq
		}
	}
	st.Events = append(st.Events, Event{RunID: runID, Seq: seq + 1, Type: "state", State: stateName})
}

func appendExecutionEvent(st *state, event ExecutionEvent) {
	maxSeq := 0
	for _, previous := range st.ExecutionEvents {
		if previous.AttemptID == event.AttemptID && previous.Seq > maxSeq {
			maxSeq = previous.Seq
		}
	}
	event.Seq = maxSeq + 1
	st.ExecutionEvents = append(st.ExecutionEvents, event)
}

func acceptedEvent(attempt Attempt) ExecutionEvent {
	return ExecutionEvent{
		Seq: 1, AttemptID: attempt.ID, SpanID: new(attempt.ID), NodeKind: "attempt",
		Phase: "acceptance", EventType: "attempt_accepted", At: attempt.AcceptedAt, Status: "accepted",
	}
}

func attemptActive(state string) bool { return state == "accepted" || state == "running" }

func materialize(caseID, runID, attemptID, now string, drafts []engine.Draft, sources ...[]Interpreted) ([]Finding, error) {
	var docs []Interpreted
	if len(sources) > 0 {
		docs = sources[0]
	}
	out := make([]Finding, 0, len(drafts))
	for _, draft := range drafts {
		id, err := newID("find_")
		if err != nil {
			return nil, err
		}
		origin := draft.Origin
		if origin == "" {
			origin = "rule"
		}
		finding := Finding{
			ID: id, RunID: runID, AttemptID: attemptID, CaseID: caseID, Origin: origin, Domain: draft.Domain,
			Claim: draft.Claim, Relation: draft.Relation, DispositionSuggestion: draft.Disposition,
			UnverifiedReason: draft.UnverifiedReason, Version: 1, CreatedAt: now,
		}
		for _, anchor := range draft.Anchors {
			ev, err := newID("ev_")
			if err != nil {
				return nil, err
			}
			parsedID, normalizedDigest := parsedIdentity(docs, anchor.DocumentID)
			finding.Anchors = append(finding.Anchors, Anchor{
				ID: ev, DocumentID: anchor.DocumentID, ParsedDocumentID: parsedID, NormalizedDigest: normalizedDigest,
				Quote: anchor.Quote, Status: anchor.Status, Start: anchor.Start, End: anchor.End,
				Reason: anchor.Reason, Page: anchor.Page, ElementID: anchor.ElementID,
			})
		}
		if finding.Anchors == nil {
			finding.Anchors = []Anchor{}
		}
		out = append(out, finding)
	}
	return out, nil
}

func parsedIdentity(docs []Interpreted, documentID string) (string, string) {
	for _, doc := range docs {
		if doc.Document.ID == documentID && doc.ParsedDocument != nil {
			return doc.ParsedDocument.ID, doc.ParsedDocument.NormalizedDigest
		}
	}
	return "", ""
}

func parsedDocumentID(docs []Interpreted, documentID string) string {
	id, _ := parsedIdentity(docs, documentID)
	return id
}

func interpretedFromFrozen(frozen []FrozenDocument) []Interpreted {
	out := make([]Interpreted, len(frozen))
	for i, item := range frozen {
		var parsed *ParsedDocument
		if item.ParsedDocumentID != "" {
			normalizedDigest := ""
			if item.NormalizedHash != nil {
				normalizedDigest = *item.NormalizedHash
			}
			parsed = &ParsedDocument{
				ID: item.ParsedDocumentID, DocumentID: item.Document.ID, OriginalDigest: item.OriginalHash,
				ParserID: item.ParserID, ParserVersion: item.ParserVersion, ConfigHash: item.ConfigHash, SelectionOrder: item.SelectionOrder,
				NormalizationVersion: item.NormalizationVersion, NormalizedDigest: normalizedDigest,
				IRDigest: item.IRDigest, ArtifactDigest: item.ParsedArtifactDigest, CreatedAt: item.ParsedCreatedAt,
				Status: item.ParsedStatus, Text: item.Text, IR: item.IR, ParseError: item.ParseError, FromOCR: item.FromOCR,
			}
		}
		out[i] = Interpreted{
			Document: item.Document, Ready: item.Ready, FromOCR: item.FromOCR,
			ParseError: item.ParseError, Text: item.Text, IR: item.IR, ParsedDocument: parsed,
		}
	}
	return out
}

// agentReviewDigestFor reads the verified projection digest of one attempt
// outside a transaction. It returns empty when the store has no pool (pure state
// tests) or the attempt has no record.
func (s *Store) agentReviewDigestFor(tenantID, orgID, attemptID string) (string, error) {
	return s.agentReviewDigestForContext(context.Background(), tenantID, orgID, attemptID)
}

func (s *Store) agentReviewDigestForContext(ctx context.Context, tenantID, orgID, attemptID string) (string, error) {
	if s == nil || s.pool == nil || attemptID == "" || tenantID == "" || orgID == "" {
		return "", nil
	}
	tx, err := s.beginContextTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if err := setLocalScope(ctx, tx, dbScope{ActorID: "system", Role: "api", TenantID: tenantID, OrgID: orgID}); err != nil {
		return "", err
	}
	return agentReviewDigestForOutput(ctx, tx, tenantID, orgID, attemptID)
}

func hasVerifiedFinding(findings []Finding) bool {
	for _, finding := range findings {
		for _, anchor := range finding.Anchors {
			if anchor.Status == "located" {
				return true
			}
		}
	}
	return false
}

func runIDCase(st state, runID string) string {
	run, _ := st.runByID(runID)
	return run.CaseID
}

//go:fix inline
func stringPointer(value string) *string { return new(value) }

func eventAttemptIDs(st state, runID string) []string {
	var ids []string
	for _, attempt := range st.Attempts {
		if attempt.RunID == runID {
			ids = append(ids, attempt.ID)
		}
	}
	return ids
}

func selectedExecution(st state, runID, selectedID string) *Execution {
	allAttempts := make([]Attempt, 0)
	for _, attempt := range st.Attempts {
		if attempt.RunID == runID {
			allAttempts = append(allAttempts, attempt)
		}
	}
	if len(allAttempts) == 0 {
		return nil
	}
	sort.Slice(allAttempts, func(i, j int) bool { return allAttempts[i].Ordinal < allAttempts[j].Ordinal })
	for i := range allAttempts {
		allAttempts[i].ParsedDocumentIDs = attemptParsedDocumentIDs(st, allAttempts[i])
	}
	if selectedID == "" {
		selectedID = allAttempts[len(allAttempts)-1].ID
	}
	var selected *Attempt
	for i := range allAttempts {
		if allAttempts[i].ID == selectedID {
			selected = &allAttempts[i]
			break
		}
	}
	if selected == nil {
		return nil
	}
	events := st.executionEvents(selectedID)
	return &Execution{
		SchemaVersion: "audit-execution/v1", Attempt: selected, Attempts: allAttempts, Events: events,
		AgentReview:      nil,
		Usage:            usageSummary(st.ExecutionEvents, []string{selectedID}),
		AllAttemptsUsage: usageSummary(st.ExecutionEvents, eventAttemptIDs(st, runID)),
		DurationMS:       attemptDuration(*selected), FirstVerifiedFindingMS: firstVerifiedDuration(*selected, events),
		QueueWaitMS: nil,
	}
}

func attemptParsedDocumentIDs(st state, attempt Attempt) []string {
	ids := []string{}
	if attempt.HistoryKind != "frozen" {
		return ids
	}
	input, ok := st.attemptInput(attempt.ID)
	if !ok {
		return ids
	}
	for _, frozen := range input.Documents {
		if !validParsedID(frozen.ParsedDocumentID) || frozen.ParsedArtifactDigest == "" || frozen.ConfigHash == "" {
			continue
		}
		parsed, ok := st.parsedByID(frozen.ParsedDocumentID)
		if !ok || parsed.DocumentID != frozen.Document.ID || parsed.ArtifactDigest != frozen.ParsedArtifactDigest {
			continue
		}
		ids = append(ids, frozen.ParsedDocumentID)
	}
	return ids
}

func attemptDuration(attempt Attempt) *int64 {
	if attempt.FinishedAt == nil {
		return nil
	}
	start, errStart := time.Parse(time.RFC3339Nano, attempt.AcceptedAt)
	if errStart != nil {
		start, errStart = time.Parse(timeLayout, attempt.AcceptedAt)
	}
	finish, errFinish := time.Parse(time.RFC3339Nano, *attempt.FinishedAt)
	if errFinish != nil {
		finish, errFinish = time.Parse(timeLayout, *attempt.FinishedAt)
	}
	if errStart != nil || errFinish != nil || finish.Before(start) {
		return nil
	}
	value := finish.Sub(start).Milliseconds()
	return &value
}

func firstVerifiedDuration(attempt Attempt, events []ExecutionEvent) *int64 {
	accepted, err := time.Parse(time.RFC3339Nano, attempt.AcceptedAt)
	if err != nil {
		accepted, err = time.Parse(timeLayout, attempt.AcceptedAt)
	}
	if err != nil {
		return nil
	}
	for _, event := range events {
		if event.EventType != "finding_verified" {
			continue
		}
		verified, err := time.Parse(time.RFC3339Nano, event.At)
		if err != nil {
			verified, err = time.Parse(timeLayout, event.At)
		}
		if err != nil || verified.Before(accepted) {
			return nil
		}
		value := verified.Sub(accepted).Milliseconds()
		return &value
	}
	return nil
}

func usageSummary(events []ExecutionEvent, attemptIDs []string) UsageSummary {
	wanted := make(map[string]bool, len(attemptIDs))
	for _, id := range attemptIDs {
		wanted[id] = true
	}
	filter := attemptIDs != nil
	var calls int
	var unknown int
	var inputSum, outputSum, totalSum int64
	var inputKnown, outputKnown, totalKnown bool
	var inputAny, outputAny, totalAny bool
	sources := map[string]bool{}
	for _, event := range events {
		if filter && !wanted[event.AttemptID] {
			continue
		}
		if event.NodeKind != "model_call" || (event.EventType != "model_completed" && event.EventType != "model_failed") {
			continue
		}
		calls++
		if calls == 1 {
			inputKnown, outputKnown, totalKnown = true, true, true
		}
		usage := event.Usage
		if usage != nil && usage.Source != "" {
			sources[usage.Source] = true
		}
		if usage == nil || usage.InputTokens == nil && usage.OutputTokens == nil && usage.TotalTokens == nil {
			unknown++
			inputKnown, outputKnown, totalKnown = false, false, false
			continue
		}
		if usage.InputTokens != nil {
			inputAny = true
			inputSum += *usage.InputTokens
		} else {
			inputKnown = false
		}
		if usage.OutputTokens != nil {
			outputAny = true
			outputSum += *usage.OutputTokens
		} else {
			outputKnown = false
		}
		if usage.TotalTokens != nil {
			totalAny = true
			totalSum += *usage.TotalTokens
		} else {
			totalKnown = false
		}
	}
	var input, output, total *int64
	if calls > 0 && inputKnown {
		input = &inputSum
	}
	if calls > 0 && outputKnown {
		output = &outputSum
	}
	if calls > 0 && totalKnown {
		total = &totalSum
	}
	var inputSubtotal, outputSubtotal, totalSubtotal *int64
	if inputAny {
		inputSubtotal = &inputSum
	}
	if outputAny {
		outputSubtotal = &outputSum
	}
	if totalAny {
		totalSubtotal = &totalSum
	}
	sourceList := make([]string, 0, len(sources))
	for source := range sources {
		sourceList = append(sourceList, source)
	}
	sort.Strings(sourceList)
	return UsageSummary{
		InputTokens: input, OutputTokens: output, TotalTokens: total, Calls: calls, UnknownCalls: unknown,
		Sources:        sourceList,
		KnownSubtotals: KnownTokenSubtotals{InputTokens: inputSubtotal, OutputTokens: outputSubtotal, TotalTokens: totalSubtotal},
		Cost:           nil,
	}
}
