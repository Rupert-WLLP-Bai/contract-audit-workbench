// File metadata (manifest mirror):
// Purpose: Reads per-table state rows (sessions, cases, documents, parse artifacts, runs, attempts, findings, evaluations, decisions, events, activity, idempotency, snapshots, audits) with strict artifact validation, plus small SQL/JSON helpers.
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
	"encoding/json"
	"errors"
	"fmt"
	"net/url"

	"contractaudit/internal/audit"
	"contractaudit/internal/execution"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type queryer interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func loadSessions(ctx context.Context, q queryer) ([]session, error) {
	rows, err := q.Query(ctx, `SELECT token, actor_id, issuer, subject, tenant_id, org_id, audience, expires_at FROM sessions WHERE token COLLATE "C" ~ '^sha256:[0-9a-f]{64}$' ORDER BY seq`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []session
	for rows.Next() {
		var item session
		if err := rows.Scan(&item.Token, &item.ActorID, &item.Issuer, &item.Subject, &item.TenantID, &item.OrgID, &item.Audience, &item.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func loadCases(ctx context.Context, q queryer) ([]Case, error) {
	rows, err := q.Query(ctx, `SELECT id, tenant_id, org_id, business_line, scenario, business_status, archived_at, title, contract_type, owner_id, member_ids, created_at, updated_at FROM cases ORDER BY seq`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Case
	for rows.Next() {
		var item Case
		var raw string
		if err := rows.Scan(&item.ID, &item.TenantID, &item.OwnerOrgID, &item.BusinessLine, &item.Scenario, &item.BusinessStatus,
			&item.ArchivedAt, &item.Title, &item.ContractType, &item.OwnerID, &raw, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &item.MemberIDs); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func loadDocuments(ctx context.Context, q queryer) ([]Document, error) {
	rows, err := q.Query(ctx, `SELECT id, tenant_id, org_id, case_id, role, filename, media_type, digest, size, origin, storage_backend, created_at FROM documents ORDER BY seq`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Document
	for rows.Next() {
		var item Document
		if err := rows.Scan(&item.ID, &item.TenantID, &item.OrgID, &item.CaseID, &item.Role, &item.Filename, &item.MediaType, &item.Digest, &item.Size, &item.Origin, &item.StorageBackend, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// parsedRow is one persisted parse artifact as recorded in its columns.
type parsedRow struct {
	id                   string
	selectionOrder       int64
	documentID           string
	originalDigest       string
	parserID             string
	parserVersion        string
	configHash           string
	normalizationVersion string
	normalizedDigest     *string
	irDigest             *string
	artifactDigest       string
	createdAt            string
	status               string
	payload              string
}

// decode returns the artifact only when its canonical payload agrees with every
// recorded column and with the original it belongs to.
func (row parsedRow) decode(byID map[string]Document) (ParsedDocument, error) {
	parsed, err := parsePayload(row.payload)
	if err != nil {
		return ParsedDocument{}, fmt.Errorf("parsed artifact %s: %w", row.id, err)
	}
	wantNormalized, wantIR := "", ""
	if row.normalizedDigest != nil {
		wantNormalized = *row.normalizedDigest
	}
	if row.irDigest != nil {
		wantIR = *row.irDigest
	}
	if parsed.ID != row.id || parsed.SelectionOrder != row.selectionOrder || parsed.DocumentID != row.documentID || parsed.OriginalDigest != row.originalDigest ||
		parsed.ParserID != row.parserID || parsed.ParserVersion != row.parserVersion || parsed.ConfigHash != row.configHash ||
		parsed.NormalizationVersion != row.normalizationVersion || parsed.NormalizedDigest != wantNormalized ||
		parsed.IRDigest != wantIR || parsed.ArtifactDigest != row.artifactDigest || parsed.CreatedAt != row.createdAt || parsed.Status != row.status {
		return ParsedDocument{}, fmt.Errorf("parsed artifact %s metadata does not match its canonical payload", row.id)
	}
	doc, ok := byID[row.documentID]
	if !ok {
		return ParsedDocument{}, fmt.Errorf("parsed artifact %s references a missing document", row.id)
	}
	if err := verifyParsed(parsed, doc); err != nil {
		return ParsedDocument{}, fmt.Errorf("parsed artifact %s integrity check: %w", row.id, err)
	}
	return parsed, nil
}

// unverified is the placeholder kept for an artifact whose payload could not be
// trusted. It carries only the recorded identity and never the stored text, so it
// can neither pass verifyParsed nor be mistaken for a usable artifact.
func (row parsedRow) unverified() ParsedDocument {
	parsed := ParsedDocument{
		ID: row.id, SelectionOrder: row.selectionOrder, DocumentID: row.documentID,
		OriginalDigest: row.originalDigest, ParserID: row.parserID, ParserVersion: row.parserVersion,
		ConfigHash: row.configHash, NormalizationVersion: row.normalizationVersion,
		ArtifactDigest: row.artifactDigest, CreatedAt: row.createdAt, Status: row.status,
	}
	if row.normalizedDigest != nil {
		parsed.NormalizedDigest = *row.normalizedDigest
	}
	if row.irDigest != nil {
		parsed.IRDigest = *row.irDigest
	}
	return parsed
}

// loadParsedDocuments reads every persisted parse artifact. A strict load is the
// startup and write boundary and rejects an artifact whose payload disagrees with
// its recorded identity, so corrupted bytes can never be served or written over. A
// lenient load backs per-request reads: it keeps such an artifact as an unverified
// placeholder instead of failing the whole request, so the owning document reports a
// parse failure while every identity check downstream keeps rejecting the artifact.
func loadParsedDocuments(ctx context.Context, q queryer, documents []Document, strict bool) ([]ParsedDocument, error) {
	byID := make(map[string]Document, len(documents))
	for _, doc := range documents {
		byID[doc.ID] = doc
	}
	rows, err := q.Query(ctx, `SELECT id, selection_order, document_id, original_digest, parser_id, parser_version, config_hash, normalization_version, normalized_digest, ir_digest, artifact_digest, created_at, status, payload FROM parsed_documents ORDER BY seq`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ParsedDocument
	for rows.Next() {
		var row parsedRow
		if err := rows.Scan(&row.id, &row.selectionOrder, &row.documentID, &row.originalDigest, &row.parserID, &row.parserVersion, &row.configHash,
			&row.normalizationVersion, &row.normalizedDigest, &row.irDigest, &row.artifactDigest, &row.createdAt, &row.status, &row.payload); err != nil {
			return nil, err
		}
		parsed, err := row.decode(byID)
		if err != nil {
			if strict {
				return nil, err
			}
			parsed = row.unverified()
		}
		out = append(out, parsed)
	}
	return out, rows.Err()
}

func loadRuns(ctx context.Context, q queryer) ([]Run, error) {
	rows, err := q.Query(ctx, `SELECT id, case_id, state, model_ref, partial_reason, failure_message, created_at, updated_at FROM review_runs ORDER BY seq`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		var item Run
		if err := rows.Scan(&item.ID, &item.CaseID, &item.State, &item.ModelRef, &item.PartialReason, &item.FailureMessage, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func loadAttempts(ctx context.Context, q queryer, caseID ...string) ([]Attempt, error) {
	rows, err := queryCaseRows(ctx, q, `SELECT id, run_id, ordinal, retry_of_attempt_id, state, accepted_at, started_at, finished_at, input_hash, output_hash, error_code, history_kind, actor_id, rule_pack_snapshot, rule_pack_hash, rule_pack_snapshot_digest, rule_pack_compiler_ref, rule_pack_id, rule_pack_version, rule_pack_pointer_revision, planner_configuration_id, planner_configuration, tenant_live_epoch FROM review_attempts`, `run_id IN (SELECT id FROM review_runs WHERE case_id=$1)`, ` ORDER BY run_id, ordinal`, caseID...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Attempt
	for rows.Next() {
		var item Attempt
		var plannerPayload []byte
		if err := rows.Scan(&item.ID, &item.RunID, &item.Ordinal, &item.RetryOfAttemptID, &item.State, &item.AcceptedAt, &item.StartedAt, &item.FinishedAt, &item.InputHash, &item.OutputHash, &item.ErrorCode, &item.HistoryKind, &item.ActorID, &item.RulePackSnapshot, &item.RulePackHash, &item.RulePackSnapshotDigest, &item.RulePackCompilerRef,
			&item.RulePackID, &item.RulePackVersion, &item.RulePackPointerRevision, &item.PlannerConfigurationID, &plannerPayload, &item.TenantLiveEpoch); err != nil {
			return nil, err
		}
		if len(plannerPayload) > 0 {
			item.PlannerConfiguration = append(json.RawMessage(nil), plannerPayload...)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func loadAttemptInputs(ctx context.Context, q queryer, caseID ...string) ([]AttemptInput, error) {
	rows, err := queryCaseRows(ctx, q, `SELECT attempt_id, run_id, input_hash, frozen_at, documents FROM review_attempt_inputs`, `run_id IN (SELECT id FROM review_runs WHERE case_id=$1)`, ` ORDER BY attempt_id`, caseID...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AttemptInput
	for rows.Next() {
		var item AttemptInput
		var raw string
		if err := rows.Scan(&item.AttemptID, &item.RunID, &item.InputHash, &item.FrozenAt, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &item.Documents); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func loadAttemptParseSelections(ctx context.Context, q queryer, caseID ...string) ([]AttemptParseSelection, error) {
	rows, err := queryCaseRows(ctx, q, `SELECT attempt_id, run_id, document_id, original_digest, parsed_document_id, selection_order, parser_id, parser_version, config_hash, normalization_version, artifact_digest FROM review_attempt_parse_selections`, `run_id IN (SELECT id FROM review_runs WHERE case_id=$1)`, ` ORDER BY seq`, caseID...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AttemptParseSelection
	for rows.Next() {
		var item AttemptParseSelection
		if err := rows.Scan(&item.AttemptID, &item.RunID, &item.DocumentID, &item.OriginalDigest, &item.ParsedDocumentID,
			&item.SelectionOrder, &item.ParserID, &item.ParserVersion, &item.ConfigHash, &item.NormalizationVersion, &item.ArtifactDigest); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func loadExecutionEvents(ctx context.Context, q queryer, caseID ...string) ([]ExecutionEvent, error) {
	rows, err := queryCaseRows(ctx, q, `SELECT attempt_id, event_seq, span_id, parent_span_id, node_kind, phase, event_type, occurred_at, duration_ms, status, error_code, model_ref, usage, trace, recorded_at, event_key, generation FROM execution_events`, `attempt_id IN (SELECT a.id FROM review_attempts a JOIN review_runs r ON r.id=a.run_id WHERE r.case_id=$1)`, ` ORDER BY attempt_id, event_seq`, caseID...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ExecutionEvent
	for rows.Next() {
		var item ExecutionEvent
		var raw, traceJSON *string
		if err := rows.Scan(&item.AttemptID, &item.Seq, &item.SpanID, &item.ParentSpanID, &item.NodeKind, &item.Phase, &item.EventType, &item.At, &item.DurationMS, &item.Status, &item.ErrorCode, &item.ModelRef, &raw, &traceJSON, &item.RecordedAt, &item.EventKey, &item.Generation); err != nil {
			return nil, err
		}
		if raw != nil {
			var usage UsageObservation
			if err := json.Unmarshal([]byte(*raw), &usage); err != nil {
				return nil, err
			}
			item.Usage = &usage
		}
		if traceJSON != nil {
			var trace execution.ModelCallTrace
			if err := json.Unmarshal([]byte(*traceJSON), &trace); err != nil {
				return nil, err
			}
			item.Trace = &trace
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func loadFindings(ctx context.Context, q queryer, caseID ...string) ([]Finding, error) {
	rows, err := queryCaseRows(ctx, q, `SELECT id, run_id, attempt_id, case_id, origin, domain, rule_id, capability_id, object_ref, claim, relation, disposition_suggestion, unverified_reason, version, severity, severity_source, anchors, created_at FROM findings`, `case_id=$1`, ` ORDER BY seq`, caseID...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Finding
	for rows.Next() {
		var item Finding
		var severitySourceJSON, anchorsJSON []byte
		if err := rows.Scan(&item.ID, &item.RunID, &item.AttemptID, &item.CaseID, &item.Origin, &item.Domain, &item.RuleID, &item.CapabilityID, &item.ObjectRef, &item.Claim, &item.Relation, &item.DispositionSuggestion, &item.UnverifiedReason, &item.Version, &item.Severity, &severitySourceJSON, &anchorsJSON, &item.CreatedAt); err != nil {
			return nil, err
		}
		if len(severitySourceJSON) > 0 {
			var source FindingSeveritySource
			if err := json.Unmarshal(severitySourceJSON, &source); err != nil {
				return nil, err
			}
			item.SeveritySource = &source
		}
		if err := json.Unmarshal(anchorsJSON, &item.Anchors); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
func loadEvaluations(ctx context.Context, q queryer, caseID ...string) ([]ConstraintEval, error) {
	rows, err := queryCaseRows(ctx, q, `SELECT id, run_id, attempt_id, case_id, domain, relation, rule_version, reason, finding_id, rule_id, capability_id, reason_code, fact_ids, object_refs, mandatory, evidence FROM constraint_evaluations`, `case_id=$1`, ` ORDER BY seq`, caseID...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ConstraintEval
	for rows.Next() {
		var item ConstraintEval
		var factIDs, objectRefs string
		var evidenceJSON []byte
		if err := rows.Scan(&item.ID, &item.RunID, &item.AttemptID, &item.CaseID, &item.Domain, &item.Relation, &item.RuleVersion, &item.Reason, &item.FindingID, &item.RuleID, &item.CapabilityID, &item.ReasonCode, &factIDs, &objectRefs, &item.Mandatory, &evidenceJSON); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(factIDs), &item.FactIDs); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(objectRefs), &item.ObjectRefs); err != nil {
			return nil, err
		}
		if len(evidenceJSON) > 0 {
			if err := json.Unmarshal(evidenceJSON, &item.Evidence); err != nil {
				return nil, err
			}
		}
		if len(item.Evidence) == 0 {
			item.Evidence = nil
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func loadDecisions(ctx context.Context, q queryer, caseID ...string) ([]Decision, error) {
	rows, err := queryCaseRows(ctx, q, `SELECT id, finding_id, run_id, case_id, actor_id, actor_name, action, reason, old_disposition, new_disposition, created_at FROM decisions`, `case_id=$1`, ` ORDER BY seq`, caseID...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Decision
	for rows.Next() {
		var item Decision
		if err := rows.Scan(&item.ID, &item.FindingID, &item.RunID, &item.CaseID, &item.ActorID, &item.ActorName, &item.Action, &item.Reason, &item.OldDisposition, &item.NewDisposition, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func loadEvents(ctx context.Context, q queryer, caseID ...string) ([]Event, error) {
	var rows pgx.Rows
	var err error
	if len(caseID) == 0 {
		rows, err = q.Query(ctx, `SELECT run_id,event_seq,event_type,state FROM run_events UNION ALL SELECT run_id,event_seq,event_type,state FROM business_run_events ORDER BY run_id,event_seq`)
	} else {
		rows, err = q.Query(ctx, `SELECT run_id,event_seq,event_type,state FROM (SELECT run_id,event_seq,event_type,state FROM run_events UNION ALL SELECT run_id,event_seq,event_type,state FROM business_run_events) AS event_rows WHERE run_id IN (SELECT id FROM review_runs WHERE case_id=$1) ORDER BY run_id,event_seq`, caseID[0])
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var item Event
		if err := rows.Scan(&item.RunID, &item.Seq, &item.Type, &item.State); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func loadActivity(ctx context.Context, q queryer, caseID ...string) ([]Activity, error) {
	var rows pgx.Rows
	var err error
	if len(caseID) == 0 {
		rows, err = q.Query(ctx, `SELECT id,case_id,occurred_at,summary FROM activity UNION ALL SELECT id,case_id,occurred_at,summary FROM document_activity UNION ALL SELECT id,case_id,occurred_at,summary FROM execution_activity ORDER BY occurred_at,id`)
	} else {
		rows, err = q.Query(ctx, `SELECT id,case_id,occurred_at,summary FROM (SELECT id,case_id,occurred_at,summary FROM activity UNION ALL SELECT id,case_id,occurred_at,summary FROM document_activity UNION ALL SELECT id,case_id,occurred_at,summary FROM execution_activity) AS activity_rows WHERE case_id=$1 ORDER BY occurred_at,id`, caseID[0])
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Activity
	for rows.Next() {
		var item Activity
		if err := rows.Scan(&item.ID, &item.CaseID, &item.At, &item.Summary); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func loadIdempotency(ctx context.Context, q queryer) ([]Idem, error) {
	rows, err := q.Query(ctx, `SELECT actor_id, idem_key, finding_id, decision_id, action, reason, expected_version FROM idempotency ORDER BY seq`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Idem
	for rows.Next() {
		var item Idem
		if err := rows.Scan(&item.ActorID, &item.Key, &item.FindingID, &item.DecisionID, &item.Action, &item.Reason, &item.ExpectedVersion); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func loadSnapshots(ctx context.Context, q queryer, caseID ...string) ([]RunSnapshot, error) {
	rows, err := queryCaseRows(ctx, q, `SELECT run_id, document_ids, rule_set_hash, playbook_hash, model_ref, comparator_ref, model_configuration_id, parsed_document_ids, parse_selection_hash, parser_configuration_id, rule_pack_compiler_ref, rule_pack_id, rule_pack_version, rule_pack_hash, rule_pack_digest, rule_pack_snapshot, planner_configuration_id, planner_configuration, cloud_policy_snapshot, cloud_policy_digest, governed_knowledge, party_context, party_context_hash, service_object_context, service_object_context_hash, adopted_tenant_config_version_id, adopted_tenant_config_digest, input_hash_version FROM review_run_snapshots`, `run_id IN (SELECT id FROM review_runs WHERE case_id=$1)`, ` ORDER BY run_id`, caseID...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RunSnapshot
	for rows.Next() {
		var item RunSnapshot
		var raw, parsedRaw string
		var snapshot, plannerPayload, policySnapshot, knowledge, partyContext, serviceObjectContext []byte
		if err := rows.Scan(&item.RunID, &raw, &item.RuleSetHash, &item.PlaybookHash, &item.ModelRef,
			&item.ComparatorRef, &item.ModelConfigurationID, &parsedRaw, &item.ParseSelectionHash, &item.ParserConfigurationID, &item.RulePackCompilerRef,
			&item.RulePackID, &item.RulePackVersion, &item.RulePackHash, &item.RulePackDigest, &snapshot, &item.PlannerConfigurationID, &plannerPayload,
			&policySnapshot, &item.CloudPolicyDigest, &knowledge, &partyContext, &item.PartyContextHash,
			&serviceObjectContext, &item.ServiceObjectContextHash, &item.AdoptedTenantConfigVersionID, &item.AdoptedTenantConfigDigest, &item.InputHashVersion); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &item.DocumentIDs); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(parsedRaw), &item.ParsedDocumentIDs); err != nil {
			return nil, err
		}
		if len(snapshot) > 0 {
			item.RulePackSnapshot = append([]byte(nil), snapshot...)
		}
		if len(plannerPayload) > 0 {
			item.PlannerConfiguration = append(json.RawMessage(nil), plannerPayload...)
		}
		if len(policySnapshot) > 0 {
			item.CloudPolicySnapshot = append(json.RawMessage(nil), policySnapshot...)
		}
		item.PartyContext, err = decodePartyContext(partyContext, item.PartyContextHash)
		if err != nil {
			return nil, fmt.Errorf("invalid party context snapshot for run %s: %w", item.RunID, err)
		}
		item.ServiceObjectContext, err = decodeServiceObjectReviewContext(serviceObjectContext, item.ServiceObjectContextHash)
		if err != nil {
			return nil, fmt.Errorf("invalid service object context snapshot for run %s: %w", item.RunID, err)
		}
		item.GovernedKnowledge, err = decodeGovernedKnowledge(knowledge)
		if err != nil {
			return nil, err
		}
		if _, err := copyGovernedKnowledge(item); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func loadAudits(ctx context.Context, q queryer, caseID ...string) ([]AuditRecord, error) {
	return readAuditRecords(ctx, q, caseID...)
}

// plannerPayloadValue persists the exact frozen planner configuration as bytea,
// or nil when a legacy run predates the field.
func plannerPayloadValue(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	return raw
}

func snapshotValue(item RunSnapshot) audit.Snapshot {
	return audit.Snapshot{
		DocumentIDs:              append([]string(nil), item.DocumentIDs...),
		ParsedDocumentIDs:        append([]string(nil), item.ParsedDocumentIDs...),
		PartyContextHash:         item.PartyContextHash,
		ServiceObjectContextHash: item.ServiceObjectContextHash,
		ParseSelectionHash:       item.ParseSelectionHash, ParserConfigurationID: item.ParserConfigurationID,
		RuleSetHash: item.RuleSetHash, PlaybookHash: item.PlaybookHash,
		ModelRef: item.ModelRef, ModelConfigurationID: item.ModelConfigurationID, ComparatorRef: item.ComparatorRef,
		RulePackCompilerRef: item.RulePackCompilerRef,
		RulePackID:          item.RulePackID, RulePackVersion: item.RulePackVersion,
		RulePackHash: item.RulePackHash, RulePackDigest: item.RulePackDigest,
		PlannerConfigurationID: item.PlannerConfigurationID,
	}
}

func jsonText(v any) (string, error) {
	if v == nil {
		return "[]", nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func quoteIdent(name string) (string, error) {
	if !identRE.MatchString(name) {
		return "", fmt.Errorf("invalid sql identifier %q", name)
	}
	return `"` + name + `"`, nil
}

func withDatabase(dsn, name string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", err
	}
	u.Path = "/" + name
	return u.String(), nil
}

func duplicateDatabase(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "42P04" ||
		(pgErr.Code == "23505" && pgErr.ConstraintName == "pg_database_datname_index"))
}
