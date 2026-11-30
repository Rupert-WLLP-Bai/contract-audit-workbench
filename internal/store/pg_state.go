// File metadata (manifest mirror):
// Purpose: Loads the authoritative review state and persists approved deltas in one transaction: load/loadState canonicalization, replaceRows row migration, and snapshot/audit synchronization.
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

	"contractaudit/internal/config"
	platformpostgres "contractaudit/internal/platform/postgres"
	subjectPostgres "contractaudit/internal/subject/postgres"

	"github.com/jackc/pgx/v5"
)

func (s *Store) load(ctx context.Context, scope dbScope) error {
	tx, err := s.beginContextTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := setLocalScope(ctx, tx, scope); err != nil {
		return err
	}
	st, err := loadState(ctx, tx, true)
	if err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	s.st = st
	return nil
}

// canonicalizeLoadedRows rewrites the few row fields whose JSON round trip is
// lossy, so a freshly loaded state is structurally equal to its own clone when
// nothing changed. Without it every later write would see these rows as changed
// and attempt to persist them, which a service that does not own the table
// must not do. Only fields tagged omitempty need this: the clone drops them when
// empty and unmarshals them back as nil.
func canonicalizeLoadedRows(st *state) {
	for i := range st.Materials {
		st.Materials[i].CreatedAt = st.Materials[i].CreatedAt.UTC().Round(0)
	}
	for i := range st.MaterialVersions {
		st.MaterialVersions[i].CreatedAt = st.MaterialVersions[i].CreatedAt.UTC().Round(0)
	}
	for i := range st.MaterialChains {
		st.MaterialChains[i].CreatedAt = st.MaterialChains[i].CreatedAt.UTC().Round(0)
		st.MaterialChains[i].UpdatedAt = st.MaterialChains[i].UpdatedAt.UTC().Round(0)
	}
	for i := range st.UploadIdempotency {
		st.UploadIdempotency[i].CreatedAt = st.UploadIdempotency[i].CreatedAt.UTC().Round(0)
	}
	for i := range st.Evaluations {
		st.Evaluations[i].FactIDs = emptyStringsToNil(st.Evaluations[i].FactIDs)
		st.Evaluations[i].ObjectRefs = emptyStringsToNil(st.Evaluations[i].ObjectRefs)
	}
	for i := range st.Snapshots {
		st.Snapshots[i].ParsedDocumentIDs = emptyStringsToNil(st.Snapshots[i].ParsedDocumentIDs)
	}
}

func emptyStringsToNil(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	return values
}

// loadState excludes event and audit timelines; callers load the case, run or
// attempt history they need in the same transaction. strict rejects corrupted
// parse artifacts during startup and writes; read snapshots degrade per item.
func loadState(ctx context.Context, q queryer, strict bool) (state, error) {
	var st state
	var err error
	if st.Sessions, err = loadSessions(ctx, q); err != nil {
		return state{}, err
	}
	if st.Cases, err = loadCases(ctx, q); err != nil {
		return state{}, err
	}
	if st.Documents, err = loadDocuments(ctx, q); err != nil {
		return state{}, err
	}
	if st.Materials, st.MaterialVersions, st.MaterialChains, err = loadMaterialState(ctx, q); err != nil {
		return state{}, err
	}
	if st.UploadIdempotency, err = loadUploadIdempotency(ctx, q); err != nil {
		return state{}, err
	}
	subjectState, err := loadSubjectState(ctx, q)
	if err != nil {
		return state{}, err
	}
	st.Subjects = subjectState.Subjects
	st.SubjectVersions = subjectState.SubjectVersions
	st.CaseSubjectRoles = subjectState.CaseSubjectRoles
	st.CaseSubjectRoleVersions = subjectState.CaseSubjectRoleVersions
	st.SubjectChangeRequests = subjectState.SubjectChangeRequests
	st.SubjectChangeDecisions = subjectState.SubjectChangeDecisions
	st.SubjectIdempotency = subjectState.SubjectIdempotency
	st.SubjectSourceSnapshots = subjectState.SubjectSourceSnapshots
	if st.ParsedDocuments, err = loadParsedDocuments(ctx, q, st.Documents, strict); err != nil {
		return state{}, err
	}
	if st.Runs, err = loadRuns(ctx, q); err != nil {
		return state{}, err
	}
	if st.Attempts, err = loadAttempts(ctx, q); err != nil {
		return state{}, err
	}
	if st.AttemptInputs, err = loadAttemptInputs(ctx, q); err != nil {
		return state{}, err
	}
	if st.AttemptParseSelections, err = loadAttemptParseSelections(ctx, q); err != nil {
		return state{}, err
	}
	if st.Findings, err = loadFindings(ctx, q); err != nil {
		return state{}, err
	}
	if st.Evaluations, err = loadEvaluations(ctx, q); err != nil {
		return state{}, err
	}
	if st.Decisions, err = loadDecisions(ctx, q); err != nil {
		return state{}, err
	}
	if st.Activity, err = loadActivity(ctx, q); err != nil {
		return state{}, err
	}
	if st.Idempotency, err = loadIdempotency(ctx, q); err != nil {
		return state{}, err
	}
	if st.Snapshots, err = loadSnapshots(ctx, q); err != nil {
		return state{}, err
	}
	for _, attempt := range st.Attempts {
		if err := validateGovernedAttemptSnapshot(attempt, st.snapshotOf(attempt.RunID)); err != nil {
			return state{}, fmt.Errorf("load governed attempt %q: %w", attempt.ID, err)
		}
	}
	if st.Jobs, err = loadJobs(ctx, q); err != nil {
		return state{}, err
	}
	if st.Outbox, err = loadOutbox(ctx, q); err != nil {
		return state{}, err
	}
	if err := loadBusinessState(ctx, q, &st); err != nil {
		return state{}, err
	}
	// Canonicalize the rows the state clone cannot round-trip: a slice field
	// tagged omitempty comes back as nil from the clone's JSON round trip, so a
	// row loaded from PostgreSQL with an empty array would otherwise look
	// changed on every later write and turn a no-op into a spurious delta that a
	// non-owning service must not persist.
	canonicalizeLoadedRows(&st)
	st.normalize()
	applyReadProjections(&st)
	return st, nil
}

func (s *Store) persist(ctx context.Context, tx pgx.Tx, previous, next state, expectedAttemptVersion *int64) error {
	old, changed, err := stateDelta(previous, next)
	if err != nil {
		return err
	}
	if err := s.validateServiceDelta(old, changed); err != nil {
		return err
	}
	if err := replaceRows(ctx, tx, previous, changed, s.serviceOwner, expectedAttemptVersion); err != nil {
		return err
	}
	if err := syncBusinessRows(ctx, tx, previous, old, changed); err != nil {
		return err
	}
	if err := syncSnapshots(ctx, tx, changed.Snapshots); err != nil {
		return err
	}
	if err := syncAudits(ctx, tx, changed.Audits, s.serviceOwner); err != nil {
		return err
	}
	if err := syncJobs(ctx, tx, changed.Jobs, s.sel.Mode != config.ModeProduction); err != nil {
		return err
	}
	if err := s.admitNewJobs(ctx, tx, old.Jobs, changed.Jobs); err != nil {
		return err
	}
	return syncOutbox(ctx, tx, changed.Outbox)
}

func replaceRows(ctx context.Context, tx pgx.Tx, previous, st state, owner string, expectedAttemptVersion *int64) error {
	// Sessions are written only by the session APIs (EstablishSession/Logout),
	// which are token-keyed single-row writes with their own authority checks. A
	// session delta reaching the generic persistence path would let a stale
	// snapshot resurrect a revoked session, so it fails closed instead.
	if len(st.Sessions) > 0 {
		return errors.New("session changes must use the session APIs")
	}
	for _, item := range st.Cases {
		raw, err := jsonText(item.MemberIDs)
		if err != nil {
			return err
		}
		var expectedCaseVersion any
		if _, exists := previous.caseByID(item.ID); exists {
			var version int64
			if err := tx.QueryRow(ctx, `SELECT entity_version FROM cases WHERE id=$1`, item.ID).Scan(&version); err != nil {
				return err
			}
			expectedCaseVersion = version
		}
		tag, err := tx.Exec(ctx, `INSERT INTO cases (id, tenant_id, org_id, business_line, scenario, business_status, archived_at, title, contract_type, owner_id, member_ids, created_at, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
			ON CONFLICT (id) DO UPDATE SET title=EXCLUDED.title, contract_type=EXCLUDED.contract_type, owner_id=EXCLUDED.owner_id, member_ids=EXCLUDED.member_ids,
			business_line=EXCLUDED.business_line, scenario=EXCLUDED.scenario, business_status=EXCLUDED.business_status, archived_at=EXCLUDED.archived_at, updated_at=EXCLUDED.updated_at, entity_version=cases.entity_version+1
			WHERE cases.entity_version=$14`,
			item.ID, item.TenantID, item.OwnerOrgID, item.BusinessLine, item.Scenario, item.BusinessStatus, item.ArchivedAt, item.Title, item.ContractType, item.OwnerID, raw, item.CreatedAt, item.UpdatedAt, expectedCaseVersion)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errors.New("case entity version changed during persistence")
		}
	}
	for _, item := range st.Documents {
		if _, err := tx.Exec(ctx, `INSERT INTO documents (id, tenant_id, org_id, case_id, role, filename, media_type, digest, size, origin, storage_backend, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
			ON CONFLICT (id) DO NOTHING`, item.ID, item.TenantID, item.OrgID, item.CaseID, item.Role, item.Filename, item.MediaType, item.Digest, item.Size, item.Origin, item.StorageBackend, item.CreatedAt); err != nil {
			return err
		}
	}
	for _, item := range st.Materials {
		if _, err := tx.Exec(ctx, `INSERT INTO material_entities (tenant_id,org_id,case_id,material_id,role,purpose,legacy_status,legacy_selected,current_document_id,current_version,created_by,created_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
			ON CONFLICT (tenant_id,org_id,case_id,material_id) DO UPDATE SET legacy_status=EXCLUDED.legacy_status, legacy_selected=EXCLUDED.legacy_selected,
			current_document_id=EXCLUDED.current_document_id,current_version=EXCLUDED.current_version`,
			item.TenantID, item.OrgID, item.CaseID, item.ID, item.Role, item.Purpose, item.LegacyStatus, item.LegacySelected, item.CurrentDocumentID, item.CurrentVersion, item.CreatedBy, item.CreatedAt); err != nil {
			return err
		}
	}
	for _, item := range st.MaterialVersions {
		if _, err := tx.Exec(ctx, `INSERT INTO material_versions (tenant_id,org_id,case_id,material_id,version,document_id,previous_document_id,created_by,created_at)
			VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),$8,$9) ON CONFLICT (tenant_id,org_id,case_id,material_id,version) DO NOTHING`,
			item.TenantID, item.OrgID, item.CaseID, item.MaterialID, item.Version, item.DocumentID, item.PreviousDocument, item.CreatedBy, item.CreatedAt); err != nil {
			return err
		}
	}
	for _, item := range st.MaterialChains {
		selected, err := jsonText(item.SelectedDocumentIDs)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO case_contract_chains (tenant_id,org_id,case_id,primary_material_id,legacy_selected_document_id,legacy_selection_status,selection_version,selected_document_ids,created_at,updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
			ON CONFLICT (tenant_id,org_id,case_id) DO UPDATE SET primary_material_id=EXCLUDED.primary_material_id,legacy_selected_document_id=EXCLUDED.legacy_selected_document_id,legacy_selection_status=EXCLUDED.legacy_selection_status,selection_version=EXCLUDED.selection_version,selected_document_ids=EXCLUDED.selected_document_ids,updated_at=EXCLUDED.updated_at`,
			item.TenantID, item.OrgID, item.CaseID, item.PrimaryMaterialID, item.LegacySelectedDocumentID, item.LegacySelectionStatus, item.SelectionVersion, selected, item.CreatedAt, item.UpdatedAt); err != nil {
			return err
		}
	}
	for _, item := range st.UploadIdempotency {
		if _, err := tx.Exec(ctx, `INSERT INTO document_upload_idempotency (tenant_id,org_id,case_id,actor_id,idempotency_key,request_hash,document_id,material_id,created_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (tenant_id,org_id,case_id,actor_id,idempotency_key) DO NOTHING`, item.TenantID, item.OrgID, item.CaseID, item.ActorID, item.Key, item.RequestHash, item.DocumentID, item.MaterialID, item.CreatedAt); err != nil {
			return err
		}
	}
	if err := subjectPostgres.PersistRows(ctx, platformpostgres.Bind(tx), subjectPersistenceSnapshot(st)); err != nil {
		return err
	}
	for _, item := range st.ParsedDocuments {
		payload, err := item.canonicalJSON()
		if err != nil {
			return err
		}
		var normalized, irDigest any
		if item.NormalizedDigest != "" {
			normalized = item.NormalizedDigest
		}
		if item.IRDigest != "" {
			irDigest = item.IRDigest
		}
		if _, err := tx.Exec(ctx, `INSERT INTO parsed_documents (selection_order, id, document_id, original_digest, parser_id, parser_version, config_hash, normalization_version, normalized_digest, ir_digest, artifact_digest, created_at, status, payload)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) ON CONFLICT (id) DO NOTHING`,
			item.SelectionOrder, item.ID, item.DocumentID, item.OriginalDigest, item.ParserID, item.ParserVersion, item.ConfigHash, item.NormalizationVersion,
			normalized, irDigest, item.ArtifactDigest, item.CreatedAt, item.Status, payload); err != nil {
			return err
		}
	}
	for _, item := range st.Runs {
		if _, err := tx.Exec(ctx, `INSERT INTO review_runs (id, case_id, state, model_ref, partial_reason, failure_message, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
			ON CONFLICT (id) DO UPDATE SET case_id=EXCLUDED.case_id, state=EXCLUDED.state, model_ref=EXCLUDED.model_ref, partial_reason=EXCLUDED.partial_reason, failure_message=EXCLUDED.failure_message, updated_at=EXCLUDED.updated_at`,
			item.ID, item.CaseID, item.State, item.ModelRef, item.PartialReason, item.FailureMessage, item.CreatedAt, item.UpdatedAt); err != nil {
			return err
		}
	}
	for _, item := range st.Attempts {
		var expectedVersion any
		if expectedAttemptVersion != nil {
			expectedVersion = *expectedAttemptVersion
		}
		tag, err := tx.Exec(ctx, `INSERT INTO review_attempts (id, run_id, ordinal, retry_of_attempt_id, state, accepted_at, started_at, finished_at, input_hash, output_hash, error_code, history_kind, actor_id, rule_pack_snapshot, rule_pack_hash, rule_pack_snapshot_digest, rule_pack_compiler_ref, rule_pack_id, rule_pack_version, rule_pack_pointer_revision, planner_configuration_id, planner_configuration, tenant_live_epoch)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$24)
			ON CONFLICT (id) DO UPDATE SET state=EXCLUDED.state, started_at=EXCLUDED.started_at, finished_at=EXCLUDED.finished_at, input_hash=EXCLUDED.input_hash, output_hash=EXCLUDED.output_hash, error_code=EXCLUDED.error_code, history_kind=EXCLUDED.history_kind,
			rule_pack_snapshot=EXCLUDED.rule_pack_snapshot, rule_pack_hash=EXCLUDED.rule_pack_hash, rule_pack_snapshot_digest=EXCLUDED.rule_pack_snapshot_digest, rule_pack_compiler_ref=EXCLUDED.rule_pack_compiler_ref,
			rule_pack_id=EXCLUDED.rule_pack_id, rule_pack_version=EXCLUDED.rule_pack_version, rule_pack_pointer_revision=EXCLUDED.rule_pack_pointer_revision,
			planner_configuration_id=EXCLUDED.planner_configuration_id, planner_configuration=EXCLUDED.planner_configuration,
			entity_version=review_attempts.entity_version+1
			WHERE review_attempts.state IN ('accepted','running')
				AND ($23::bigint IS NULL OR review_attempts.entity_version=$23)
				AND ((review_attempts.rule_pack_snapshot IS NULL AND review_attempts.rule_pack_hash='' AND review_attempts.rule_pack_snapshot_digest='' AND review_attempts.rule_pack_compiler_ref='') OR
					(review_attempts.rule_pack_snapshot IS NOT DISTINCT FROM EXCLUDED.rule_pack_snapshot AND review_attempts.rule_pack_hash=EXCLUDED.rule_pack_hash AND review_attempts.rule_pack_snapshot_digest=EXCLUDED.rule_pack_snapshot_digest AND review_attempts.rule_pack_compiler_ref=EXCLUDED.rule_pack_compiler_ref))
				AND review_attempts.tenant_live_epoch IS NOT DISTINCT FROM EXCLUDED.tenant_live_epoch
				AND review_attempts.planner_configuration_id=EXCLUDED.planner_configuration_id
				AND review_attempts.planner_configuration IS NOT DISTINCT FROM EXCLUDED.planner_configuration`,
			item.ID, item.RunID, item.Ordinal, item.RetryOfAttemptID, item.State, item.AcceptedAt, item.StartedAt, item.FinishedAt, item.InputHash, item.OutputHash, item.ErrorCode, item.HistoryKind, item.ActorID, []byte(item.RulePackSnapshot), item.RulePackHash, item.RulePackSnapshotDigest, item.RulePackCompilerRef,
			item.RulePackID, item.RulePackVersion, item.RulePackPointerRevision, item.PlannerConfigurationID, plannerPayloadValue(item.PlannerConfiguration), expectedVersion, item.TenantLiveEpoch)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errors.New("attempt state or entity version changed during persistence")
		}
	}
	for _, item := range st.AttemptParseSelections {
		if _, err := tx.Exec(ctx, `INSERT INTO review_attempt_parse_selections (attempt_id, run_id, document_id, original_digest, parsed_document_id, selection_order, parser_id, parser_version, config_hash, normalization_version, artifact_digest)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT (attempt_id,document_id) DO NOTHING`,
			item.AttemptID, item.RunID, item.DocumentID, item.OriginalDigest, item.ParsedDocumentID, item.SelectionOrder,
			item.ParserID, item.ParserVersion, item.ConfigHash, item.NormalizationVersion, item.ArtifactDigest); err != nil {
			return err
		}
	}

	for _, item := range st.AttemptInputs {
		raw, err := jsonText(item.Documents)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO review_attempt_inputs (attempt_id, run_id, input_hash, frozen_at, documents) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (attempt_id) DO NOTHING`, item.AttemptID, item.RunID, item.InputHash, item.FrozenAt, raw); err != nil {
			return err
		}
	}
	for _, item := range st.ExecutionEvents {
		var usage, trace any
		if item.Usage != nil {
			encoded, err := jsonText(item.Usage)
			if err != nil {
				return err
			}
			usage = encoded
		}
		if item.Trace != nil {
			encoded, err := jsonText(item.Trace)
			if err != nil {
				return err
			}
			trace = encoded
		}
		if _, err := tx.Exec(ctx, `INSERT INTO execution_events (attempt_id, event_seq, span_id, parent_span_id, node_kind, phase, event_type, occurred_at, duration_ms, status, error_code, model_ref, usage, trace, recorded_at, event_key, generation)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) ON CONFLICT (attempt_id,event_seq) DO NOTHING`,
			item.AttemptID, item.Seq, item.SpanID, item.ParentSpanID, item.NodeKind, item.Phase, item.EventType, item.At, item.DurationMS, item.Status, item.ErrorCode, item.ModelRef, usage, trace, item.RecordedAt, item.EventKey, item.Generation); err != nil {
			return err
		}
	}
	for _, item := range st.Findings {
		anchorsJSON, err := jsonText(item.Anchors)
		if err != nil {
			return err
		}
		var severitySource any
		if item.SeveritySource != nil {
			encoded, err := jsonText(item.SeveritySource)
			if err != nil {
				return err
			}
			severitySource = encoded
		}
		if _, err := tx.Exec(ctx, `INSERT INTO findings (id, run_id, attempt_id, case_id, origin, domain, rule_id, capability_id, object_ref, claim, relation, disposition_suggestion, unverified_reason, version, severity, severity_source, anchors, created_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)
			ON CONFLICT (id) DO UPDATE SET rule_id=EXCLUDED.rule_id, capability_id=EXCLUDED.capability_id, object_ref=EXCLUDED.object_ref, version=EXCLUDED.version, disposition_suggestion=EXCLUDED.disposition_suggestion, unverified_reason=EXCLUDED.unverified_reason, severity=EXCLUDED.severity, severity_source=EXCLUDED.severity_source, anchors=EXCLUDED.anchors`,
			item.ID, item.RunID, item.AttemptID, item.CaseID, item.Origin, item.Domain, item.RuleID, item.CapabilityID, item.ObjectRef, item.Claim, item.Relation, item.DispositionSuggestion, item.UnverifiedReason, item.Version, item.Severity, severitySource, anchorsJSON, item.CreatedAt); err != nil {
			return err
		}
	}
	for _, item := range st.Evaluations {
		factIDs := item.FactIDs
		if factIDs == nil {
			factIDs = []string{}
		}
		objectRefs := item.ObjectRefs
		if objectRefs == nil {
			objectRefs = []string{}
		}
		factsJSON, err := jsonText(factIDs)
		if err != nil {
			return err
		}
		objectsJSON, err := jsonText(objectRefs)
		if err != nil {
			return err
		}
		var evidenceJSON any
		if len(item.Evidence) > 0 {
			encoded, err := jsonText(item.Evidence)
			if err != nil {
				return err
			}
			evidenceJSON = encoded
		}
		if _, err := tx.Exec(ctx, `INSERT INTO constraint_evaluations (id, run_id, attempt_id, case_id, domain, relation, rule_version, reason, finding_id, rule_id, capability_id, reason_code, fact_ids, object_refs, mandatory, evidence)
            VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) ON CONFLICT (id) DO NOTHING`,
			item.ID, item.RunID, item.AttemptID, item.CaseID, item.Domain, item.Relation, item.RuleVersion, item.Reason, item.FindingID, item.RuleID, item.CapabilityID, item.ReasonCode, factsJSON, objectsJSON, item.Mandatory, evidenceJSON); err != nil {
			return err
		}
	}
	for _, item := range st.Decisions {
		if _, err := tx.Exec(ctx, `INSERT INTO decisions (id, finding_id, run_id, case_id, actor_id, actor_name, action, reason, old_disposition, new_disposition, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
			ON CONFLICT (id) DO NOTHING`,
			item.ID, item.FindingID, item.RunID, item.CaseID, item.ActorID, item.ActorName, item.Action, item.Reason, item.OldDisposition, item.NewDisposition, item.CreatedAt); err != nil {
			return err
		}
	}
	eventTable := runEventTableFor(owner)
	for _, item := range st.Events {
		if _, err := tx.Exec(ctx, `INSERT INTO `+eventTable+` (run_id, event_seq, event_type, state) VALUES ($1,$2,$3,$4)`, item.RunID, item.Seq, item.Type, item.State); err != nil {
			return err
		}
	}
	activityTable := activityTableFor(owner)
	for _, item := range st.Activity {
		if _, err := tx.Exec(ctx, `INSERT INTO `+activityTable+` (id, case_id, occurred_at, summary) VALUES ($1,$2,$3,$4)`, item.ID, item.CaseID, item.At, item.Summary); err != nil {
			return err
		}
	}
	for _, item := range st.Idempotency {
		if _, err := tx.Exec(ctx, `INSERT INTO idempotency (actor_id, idem_key, finding_id, decision_id, action, reason, expected_version) VALUES ($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (actor_id,idem_key) DO NOTHING`,
			item.ActorID, item.Key, item.FindingID, item.DecisionID, item.Action, item.Reason, item.ExpectedVersion); err != nil {
			return err
		}
	}
	return nil
}

func syncSnapshots(ctx context.Context, tx pgx.Tx, items []RunSnapshot) error {
	for _, item := range items {
		if err := validatePartyContextSnapshot(item); err != nil {
			return err
		}
		raw, err := jsonText(item.DocumentIDs)
		if err != nil {
			return err
		}
		parsedRaw, err := jsonText(item.ParsedDocumentIDs)
		if err != nil {
			return err
		}
		var knowledge []byte
		if item.GovernedKnowledge != nil {
			if _, err := copyGovernedKnowledge(item); err != nil {
				return err
			}
			knowledge, err = json.Marshal(item.GovernedKnowledge)
			if err != nil {
				return err
			}
		}
		var partyContext []byte
		if len(item.PartyContext) > 0 {
			partyContext, err = json.Marshal(item.PartyContext)
			if err != nil {
				return err
			}
		}
		serviceObjectContext, err := encodeServiceObjectReviewContext(item)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO review_run_snapshots (run_id, document_ids, rule_set_hash, playbook_hash, model_ref, comparator_ref, model_configuration_id, parsed_document_ids, parse_selection_hash, parser_configuration_id, rule_pack_compiler_ref, rule_pack_id, rule_pack_version, rule_pack_hash, rule_pack_digest, rule_pack_snapshot, planner_configuration_id, planner_configuration, cloud_policy_snapshot, cloud_policy_digest, governed_knowledge, party_context, party_context_hash, service_object_context, service_object_context_hash, adopted_tenant_config_version_id, adopted_tenant_config_digest, input_hash_version) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28)`,
			item.RunID, raw, item.RuleSetHash, item.PlaybookHash, item.ModelRef, item.ComparatorRef, item.ModelConfigurationID,
			parsedRaw, item.ParseSelectionHash, item.ParserConfigurationID, item.RulePackCompilerRef,
			item.RulePackID, item.RulePackVersion, item.RulePackHash, item.RulePackDigest,
			[]byte(item.RulePackSnapshot), item.PlannerConfigurationID, plannerPayloadValue(item.PlannerConfiguration),
			[]byte(item.CloudPolicySnapshot), item.CloudPolicyDigest, knowledge, partyContext, item.PartyContextHash,
			serviceObjectContext, item.ServiceObjectContextHash, item.AdoptedTenantConfigVersionID, item.AdoptedTenantConfigDigest, inputHashVersion(item)); err != nil {
			return err
		}
	}
	return nil
}

func syncAudits(ctx context.Context, tx pgx.Tx, items []AuditRecord, owner string) error {
	return persistAuditRecords(ctx, tx, items, owner)
}
