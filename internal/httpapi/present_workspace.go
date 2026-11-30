// File metadata (manifest mirror):
// Purpose: Projects the authorized business workspace: run, attempts, agent review, contract facts, revisions, evaluations, and audit records.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"encoding/json"
	"slices"
	"strconv"
	"time"

	"contractaudit/internal/agentflow"
	"contractaudit/internal/docir"
	"contractaudit/internal/engine"
	"contractaudit/internal/reviewstatus"
	"contractaudit/internal/store"
)

func workspaceJSON(decisions map[string][]store.Decision, ws store.Workspace) map[string]any {
	inSnapshot := map[string]bool{}
	for _, id := range ws.Snapshot.DocumentIDs {
		inSnapshot[id] = true
	}
	docs := make([]any, len(ws.Documents))
	byID := map[string]store.Interpreted{}
	var frozenParseIDs []string
	if ws.Execution != nil && ws.Execution.Attempt != nil && ws.Execution.Attempt.HistoryKind == "frozen" {
		frozenParseIDs = ws.Execution.Attempt.ParsedDocumentIDs
	}
	for i, doc := range ws.Documents {
		replaced := len(inSnapshot) > 0 && !inSnapshot[doc.Document.ID]
		projected := documentJSON(doc, true, replaced)
		if inSnapshot[doc.Document.ID] && doc.ParsedDocument != nil &&
			doc.ParsedDocument.DocumentID == doc.Document.ID && slices.Contains(frozenParseIDs, doc.ParsedDocument.ID) {
			if cells := reviewTableCells(doc); len(cells) > 0 {
				projected["table_cells"] = cells
			}
		}
		docs[i] = projected
		byID[doc.Document.ID] = doc
		if doc.ParsedDocument != nil {
			byID["parsed:"+doc.ParsedDocument.ID] = doc
		}
	}
	markOf := map[string]string{}
	for _, item := range ws.Revisions {
		if item.FindingID != "" {
			markOf[item.FindingID] = item.Mark
		}
	}
	findings := make([]any, len(ws.Findings))
	for i, finding := range ws.Findings {
		findings[i] = findingJSON(finding, decisions[finding.ID], byID, markOf[finding.ID])
	}
	state := ws.View.State
	actualState := ws.View.Run.State
	if ws.Execution != nil && ws.Execution.Attempt != nil {
		actualState = ws.Execution.Attempt.State
	}
	// Only a recorded completed run or attempt can be displayed as completed
	// or as awaiting a human decision. Missing events do not imply success.
	if actualState != "completed" && actualState != "awaiting_human" {
		state = actualState
	}
	run := map[string]any{
		"id": ws.View.Run.ID, "state": state, "updated_at": ws.View.Run.UpdatedAt,
		"case_id": ws.Case.ID, "started_at": ws.View.Run.CreatedAt,
		"partial_reason": nilString(ws.View.PartialReason), "failure_message": nilString(ws.View.FailureMessage),
	}
	evals := make([]any, len(ws.Evaluations))
	for i, ev := range ws.Evaluations {
		var findingID any
		if ev.FindingID != "" {
			findingID = ev.FindingID
		}
		factIDs := ev.FactIDs
		if factIDs == nil {
			factIDs = []string{}
		}
		objectRefs := ev.ObjectRefs
		if objectRefs == nil {
			objectRefs = []string{}
		}
		projected := map[string]any{
			"id": ev.ID, "domain": ev.Domain, "relation": ev.Relation,
			"rule_version": ev.RuleVersion, "reason": ev.Reason, "finding_id": findingID,
			"rule_id": ev.RuleID, "capability_id": ev.CapabilityID, "reason_code": ev.ReasonCode, "fact_ids": factIDs, "object_refs": objectRefs,
		}
		if ev.RuleID == engine.SingleContractPaymentTermsRule && ev.RuleVersion == ev.RuleID &&
			ev.CapabilityID == engine.SingleContractPaymentTermsCapability && ws.Execution != nil &&
			ws.Execution.Attempt != nil && ws.Execution.Attempt.ID == ev.AttemptID {
			var evidence []any
			byRef := make(map[store.EvaluationEvidenceRef]map[string]any)
			for index, entry := range ev.Evidence {
				ref := entry.Ref
				label := engine.PaymentTermLabel(entry.FactID)
				if label == "" || !slices.Contains(frozenParseIDs, ref.ParsedDocumentID) || !inSnapshot[ref.DocumentID] {
					continue
				}
				if item := byRef[ref]; item != nil {
					labels, _ := item["observation_labels"].([]string)
					if !slices.Contains(labels, label) {
						item["observation_labels"] = append(labels, label)
					}
					continue
				}
				anchor := store.Anchor{ID: ev.ID + ":" + strconv.Itoa(index+1), DocumentID: ref.DocumentID,
					ParsedDocumentID: ref.ParsedDocumentID, NormalizedDigest: ref.NormalizedDigest,
					Quote: ref.Quote, Start: ref.Start, End: ref.End, Status: docir.StatusLocated}
				if item := anchorJSON(anchor, anchorDocument(anchor, byID)); item["status"] == docir.StatusLocated {
					item["observation_labels"] = []string{label}
					byRef[ref] = item
					evidence = append(evidence, item)
				}
			}
			if len(evidence) > 0 {
				projected["evidence"] = evidence
			}
		}
		evals[i] = projected
	}
	var attempts, review any
	if ws.Execution != nil {
		attempts = businessAttemptsJSON(ws.View.Run.ID, ws.Execution)
		review = businessAgentReviewJSON(ws.Execution.AgentReview)
	}
	out := map[string]any{
		"run": run, "documents": docs, "findings": findings, "evaluations": evals,
		"review_attempts": attempts, "agent_review": review, "contract_facts": businessContractFactsJSON(ws.ContractFacts),
		"snapshot":        map[string]any{"document_ids": ws.Snapshot.DocumentIDs, "business_at": snapshotBusinessAt(&ws.Snapshot), "adopted_tenant_config": nil},
		"business_events": businessAuditJSON(ws.Audit),
		// Older clients require these fields even though the detailed records are
		// only available from the separately authorized diagnostic endpoint.
		"execution": nil, "audit_events": []any{},
		"previous_run_id":            nilString(ws.PreviousRunID),
		"revision_comparison_reason": nilString(ws.RevisionComparisonReason),
		"revisions":                  revisionsJSON(ws.Revisions, byID),
	}
	if ws.Snapshot.AdoptedTenantConfigVersionID != "" && ws.Snapshot.AdoptedTenantConfigDigest != "" {
		out["snapshot"].(map[string]any)["adopted_tenant_config"] = map[string]string{"version_id": ws.Snapshot.AdoptedTenantConfigVersionID, "digest": ws.Snapshot.AdoptedTenantConfigDigest}
	}
	if ws.Snapshot.ReviewScope != nil {
		out["snapshot"].(map[string]any)["review_scope"] = ws.Snapshot.ReviewScope
	}
	if ws.LegalAuthorities != nil {
		out["legal_authorities"] = ws.LegalAuthorities
	}
	if ws.RevisionComparisonSource != nil {
		out["revision_comparison_source"] = ws.RevisionComparisonSource
	}
	return out
}

func businessContractFactsJSON(raw json.RawMessage) any {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var projection agentflow.ContractFactsProjection
	if err := json.Unmarshal(raw, &projection); err != nil || projection.Validate() != nil {
		return nil
	}
	fields := make([]any, 0, len(projection.Fields))
	structuredOutputStatus := "valid"
	switch projection.FailureCode {
	case "contract_facts_output_invalid":
		structuredOutputStatus = "invalid"
	case "":
	default:
		structuredOutputStatus = "not_returned"
	}
	for _, item := range projection.Fields {
		citations := make([]any, 0, len(item.Citations))
		for _, citation := range item.Citations {
			citations = append(citations, map[string]any{
				"document_id": citation.DocumentID, "parsed_document_id": citation.ParsedDocumentID,
				"original_digest": citation.OriginalDigest, "normalized_digest": citation.NormalizedDigest,
				"quote": citation.Quote, "start": citation.Start, "end": citation.End,
			})
		}
		fields = append(fields, map[string]any{"field": item.Field, "status": item.Status, "value": item.Value, "citations": citations})
	}
	return map[string]any{
		"schema_version": projection.SchemaVersion, "attempt_id": projection.AttemptID, "status": projection.Status,
		"structured_output_status": structuredOutputStatus,
		"source": map[string]any{
			"document_id": projection.Source.DocumentID, "parsed_document_id": projection.Source.ParsedDocumentID,
			"original_digest": projection.Source.OriginalDigest, "normalized_digest": projection.Source.NormalizedDigest,
		},
		"input_codepoints": projection.InputCodepoints, "input_truncated": projection.InputTruncated, "fields": fields,
	}
}

func snapshotBusinessAt(snapshot *store.RunSnapshot) any {
	if snapshot.GovernedKnowledge != nil && snapshot.GovernedKnowledge.BusinessAt != "" {
		return snapshot.GovernedKnowledge.BusinessAt
	}
	if snapshot.ServiceObjectContext != nil && !snapshot.ServiceObjectContext.BusinessAt.IsZero() {
		return snapshot.ServiceObjectContext.BusinessAt.UTC().Format(time.RFC3339Nano)
	}
	return nil
}

func businessAttemptsJSON(runID string, execution *store.Execution) map[string]any {
	var selected any
	if execution.Attempt != nil {
		selectedAttempt := businessAttemptJSON(*execution.Attempt)
		attempt := execution.Attempt
		events := make([]reviewstatus.Event, 0, len(execution.Events))
		for _, event := range execution.Events {
			code := ""
			if event.ErrorCode != nil {
				code = *event.ErrorCode
			}
			events = append(events, reviewstatus.Event{AttemptID: event.AttemptID, Seq: event.Seq, NodeKind: event.NodeKind, Phase: event.Phase, Type: event.EventType, Status: event.Status, ErrorCode: code})
		}
		code := ""
		if attempt.ErrorCode != nil {
			code = *attempt.ErrorCode
		}
		selectedAttempt["outcome"] = reviewstatus.Project(reviewstatus.Input{RunID: runID, AttemptID: attempt.ID, AttemptRunID: attempt.RunID, HistoryKind: attempt.HistoryKind, State: attempt.State, ErrorCode: code, Events: events})
		selected = selectedAttempt
	}
	attempts := make([]any, len(execution.Attempts))
	for i, attempt := range execution.Attempts {
		attempts[i] = businessAttemptJSON(attempt)
	}
	return map[string]any{"attempt": selected, "attempts": attempts}
}

func businessAttemptJSON(attempt store.Attempt) map[string]any {
	out := map[string]any{
		"id": attempt.ID, "run_id": attempt.RunID, "ordinal": attempt.Ordinal,
		"retry_of_attempt_id": attempt.RetryOfAttemptID, "state": attempt.State,
		"accepted_at": attempt.AcceptedAt, "started_at": attempt.StartedAt, "finished_at": attempt.FinishedAt,
		"history_kind": attempt.HistoryKind, "parsed_document_ids": attempt.ParsedDocumentIDs,
		"frozen_result_available": attempt.InputHash != nil && *attempt.InputHash != "" && attempt.OutputHash != nil && *attempt.OutputHash != "",
	}
	if attempt.ReviewScope != nil {
		out["review_scope"] = attempt.ReviewScope
	}
	return out
}

// Decode only the business fields. Unknown technical fields in a persisted
// agent record must never become part of the workspace response.
func businessAgentReviewJSON(raw json.RawMessage) any {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	review, err := decodeBusinessAgentReview(raw)
	if err != nil {
		return nil
	}
	return businessAgentReviewView(review)
}

type businessAgentReview struct {
	AttemptID        string                       `json:"attempt_id"`
	Status           string                       `json:"status"`
	RulePack         *agentflow.RulePackIdentity  `json:"rulepack"`
	Scope            []agentflow.DomainScope      `json:"scope"`
	Domains          []agentflow.DomainCoverage   `json:"domains"`
	Gaps             []agentflow.GapReport        `json:"gaps"`
	Evidence         []agentflow.VerifiedEvidence `json:"evidence"`
	UnresolvedGapIDs []string                     `json:"unresolved_gap_ids"`
	Observations     []agentflow.ToolObservation  `json:"observations"`
}

func decodeBusinessAgentReview(raw json.RawMessage) (businessAgentReview, error) {
	var review businessAgentReview
	if err := json.Unmarshal(raw, &review); err != nil {
		return businessAgentReview{}, err
	}
	return review, nil
}

func businessAgentReviewView(review businessAgentReview) any {
	var rulepack any
	if review.RulePack != nil {
		rulepack = map[string]any{"id": review.RulePack.ID, "version": review.RulePack.Version}
	}
	var scope []any
	if review.Scope != nil {
		scope = make([]any, len(review.Scope))
		for i, item := range review.Scope {
			scope[i] = map[string]any{"domain": item.Domain, "capability_ids": item.CapabilityIDs, "source_ids": item.SourceIDs}
		}
	}
	var domains []any
	if review.Domains != nil {
		domains = make([]any, len(review.Domains))
		for i, item := range review.Domains {
			var capabilities []any
			if item.Capabilities != nil {
				capabilities = make([]any, len(item.Capabilities))
				for j, capability := range item.Capabilities {
					capabilities[j] = map[string]any{
						"capability_id": capability.CapabilityID, "mandatory": capability.Mandatory,
						"status": capability.Status, "relation": capability.Relation, "reason_code": capability.ReasonCode,
						"evidence_ids": capability.EvidenceIDs, "canonical_evaluation_ids": capability.CanonicalEvaluationIDs,
					}
				}
			}
			domains[i] = map[string]any{"domain": item.Domain, "status": item.Status, "capabilities": capabilities}
		}
	}
	var gaps []any
	if review.Gaps != nil {
		gaps = make([]any, len(review.Gaps))
		for i, gap := range review.Gaps {
			gaps[i] = map[string]any{
				"gap_id": gap.GapID, "domain": gap.Domain, "capability_id": gap.Capability,
				"mandatory": gap.Mandatory, "status": gap.Status, "reason_code": gap.ReasonCode, "evidence_ids": gap.EvidenceIDs,
			}
		}
	}
	var evidence []any
	if review.Evidence != nil {
		evidence = make([]any, len(review.Evidence))
		for i, item := range review.Evidence {
			anchor := item.Anchor
			evidence[i] = map[string]any{
				"evidence_id": item.EvidenceID, "semantic_type": item.SemanticType, "value": item.Value,
				"unit": item.Unit, "currency": item.Currency, "verification": item.Verification,
				"anchor": map[string]any{
					"id": anchor.ID, "document_id": anchor.DocumentID, "parsed_document_id": anchor.ParsedDocumentID,
					"quote": anchor.Quote, "status": anchor.Status, "start": anchor.Start, "end": anchor.End,
					"reason": anchor.Reason, "page": anchor.Page, "element_id": anchor.ElementID,
				},
			}
		}
	}
	var observations []any
	if review.Observations != nil {
		observations = make([]any, len(review.Observations))
		for i, observation := range review.Observations {
			observations[i] = map[string]any{
				"round": observation.Round, "call_id": observation.CallID, "gap_id": observation.GapID,
				"tool_id": observation.ToolID, "reported_relation": observation.Relation,
				"reason_code": observation.ReasonCode, "summary": observation.Summary,
				"claim_status": observation.ClaimStatus, "fact_ids": observation.FactIDs,
				"located_evidence_ids": observation.EvidenceIDs, "truncated": observation.Truncated,
			}
		}
	}
	return map[string]any{
		"attempt_id": nilString(review.AttemptID), "status": nilString(review.Status), "rulepack": rulepack,
		"scope": scope, "domains": domains, "gaps": gaps, "evidence": evidence,
		"unresolved_gap_ids": review.UnresolvedGapIDs, "observations": observations,
	}
}

func businessAuditJSON(events []store.AuditRecord) []any {
	out := make([]any, len(events))
	for i, event := range events {
		out[i] = map[string]any{
			"event_id": event.EventID, "run_id": event.RunID, "actor": event.Actor,
			"seq": event.Seq, "event_type": event.EventType, "correlation_ids": event.CorrelationIDs,
		}
	}
	return out
}

func reviewIdentityJSON(ws store.Workspace) map[string]any {
	var attemptID any
	if ws.Execution != nil {
		attemptID = ws.Execution.Attempt.ID
	}
	return map[string]any{"id": ws.View.Run.ID, "attempt_id": attemptID}
}

func revisionsJSON(items []store.Revision, docs map[string]store.Interpreted) []any {
	out := make([]any, len(items))
	for i, item := range items {
		evidence := make([]any, len(item.Anchors))
		for j, anchor := range item.Anchors {
			evidence[j] = anchorJSON(anchor, anchorDocument(anchor, docs))
		}
		var prior any
		if item.Prior != nil {
			prior = map[string]any{
				"id": item.Prior.ID, "action": item.Prior.Action, "reason": item.Prior.Reason,
				"actor": item.Prior.ActorName, "decided_at": item.Prior.CreatedAt,
			}
		}
		out[i] = map[string]any{
			"mark": item.Mark, "finding_id": nilString(item.FindingID),
			"previous_finding_id": nilString(item.PreviousFindingID),
			"domain":              item.Domain, "relation": item.Relation, "claim": item.Claim,
			"evidence": evidence, "prior_decision": prior,
		}
	}
	return out
}
