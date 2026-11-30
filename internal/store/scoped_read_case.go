// File metadata (manifest mirror):
// Purpose: Case-scoped read bootstrap and snapshots: beginCaseRead, loadCaseSummaries, and the case list/detail/original/report snapshot entry points.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"context"

	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"

	"github.com/jackc/pgx/v5"
)

// beginCaseRead resolves the principal before reading the case and checks the
// current case grant before any case contents are fetched. The repeatable-read
// transaction keeps the authorization and the resulting projection consistent.
func (s *Store) beginCaseRead(ctx context.Context, user accounts.User, caseID string) (pgx.Tx, accounts.User, Case, error) {
	ctx = commandContext(ctx, user)
	current, err := trustedUser(user)
	if err != nil {
		return nil, accounts.User{}, Case{}, err
	}
	tx, err := s.beginContextTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, accounts.User{}, Case{}, err
	}
	if err := setLocalScope(ctx, tx, userScope(current)); err != nil {
		_ = tx.Rollback(ctx)
		return nil, accounts.User{}, Case{}, err
	}
	cases, err := loadCases(ctx, readRows(tx, "id=$1", caseID))
	if err != nil {
		_ = tx.Rollback(ctx)
		return nil, accounts.User{}, Case{}, err
	}
	if len(cases) != 1 || !authorizeCase(cases[0], current, access.Read) {
		_ = tx.Rollback(ctx)
		return nil, accounts.User{}, Case{}, fault.NotFound("没有找到对应记录")
	}
	return tx, current, cases[0], nil
}

// loadCaseSummaries loads only metadata needed for the case list and summary.
// In particular, SQL extracts the parse-error bit from a frozen input instead
// of transferring its text and IR to the application.
func loadCaseSummaries(ctx context.Context, tx pgx.Tx, cases []Case, withStatus bool) (state, error) {
	st := state{Cases: cases}
	if len(cases) == 0 {
		return st, nil
	}
	caseIDs := make([]string, 0, len(cases))
	for _, item := range cases {
		caseIDs = append(caseIDs, item.ID)
	}
	var err error
	if st.Documents, err = loadDocuments(ctx, readRows(tx, "case_id=ANY($1)", caseIDs)); err != nil {
		return state{}, err
	}
	if st.Runs, err = loadRuns(ctx, readRows(tx, "case_id=ANY($1)", caseIDs)); err != nil {
		return state{}, err
	}
	runIDs := make([]string, 0, len(st.Runs))
	for _, run := range st.Runs {
		runIDs = append(runIDs, run.ID)
	}
	if len(runIDs) != 0 && withStatus {
		rows, err := tx.Query(ctx, `SELECT id,run_id,ordinal,state,error_code,history_kind,accepted_at,started_at,finished_at FROM review_attempts WHERE run_id=ANY($1) ORDER BY run_id,ordinal`, runIDs)
		if err != nil {
			return state{}, err
		}
		for rows.Next() {
			var item Attempt
			if err := rows.Scan(&item.ID, &item.RunID, &item.Ordinal, &item.State, &item.ErrorCode, &item.HistoryKind, &item.AcceptedAt, &item.StartedAt, &item.FinishedAt); err != nil {
				rows.Close()
				return state{}, err
			}
			st.Attempts = append(st.Attempts, item)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return state{}, err
		}
		rows.Close()
		latestIDs := make([]string, 0, len(runIDs))
		for _, runID := range runIDs {
			if attempt, ok := st.latestAttempt(runID); ok {
				latestIDs = append(latestIDs, attempt.ID)
			}
		}
		if len(latestIDs) != 0 {
			rows, err = tx.Query(ctx, `SELECT attempt_id,run_id,EXISTS (
				SELECT 1 FROM jsonb_array_elements(CASE WHEN jsonb_typeof(documents::jsonb)='null' THEN '[]'::jsonb ELSE documents::jsonb END) AS document
				WHERE COALESCE(document->>'parse_error','') <> ''
			) FROM review_attempt_inputs WHERE attempt_id=ANY($1)`, latestIDs)
			if err != nil {
				return state{}, err
			}
			for rows.Next() {
				var item AttemptInput
				var failed bool
				if err := rows.Scan(&item.AttemptID, &item.RunID, &failed); err != nil {
					rows.Close()
					return state{}, err
				}
				if failed {
					item.Documents = []FrozenDocument{{ParseError: "failed"}}
				}
				st.AttemptInputs = append(st.AttemptInputs, item)
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return state{}, err
			}
			rows.Close()
		}
		rows, err = tx.Query(ctx, `SELECT id,run_id,attempt_id,case_id,relation,version,severity FROM findings WHERE case_id=ANY($1) ORDER BY seq`, caseIDs)
		if err != nil {
			return state{}, err
		}
		for rows.Next() {
			var item Finding
			if err := rows.Scan(&item.ID, &item.RunID, &item.AttemptID, &item.CaseID, &item.Relation, &item.Version, &item.Severity); err != nil {
				rows.Close()
				return state{}, err
			}
			st.Findings = append(st.Findings, item)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return state{}, err
		}
		rows.Close()
	}
	rows, err := tx.Query(ctx, `SELECT finding_id,case_id,created_at FROM decisions WHERE case_id=ANY($1) ORDER BY seq`, caseIDs)
	if err != nil {
		return state{}, err
	}
	for rows.Next() {
		var item Decision
		if err := rows.Scan(&item.FindingID, &item.CaseID, &item.CreatedAt); err != nil {
			rows.Close()
			return state{}, err
		}
		st.Decisions = append(st.Decisions, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return state{}, err
	}
	rows.Close()
	rows, err = tx.Query(ctx, `SELECT id,case_id,occurred_at,summary FROM activity WHERE case_id=ANY($1)
		UNION ALL SELECT id,case_id,occurred_at,summary FROM document_activity WHERE case_id=ANY($1)
		UNION ALL SELECT id,case_id,occurred_at,summary FROM execution_activity WHERE case_id=ANY($1)
		ORDER BY occurred_at,id`, caseIDs)
	if err != nil {
		return state{}, err
	}
	for rows.Next() {
		var item Activity
		if err := rows.Scan(&item.ID, &item.CaseID, &item.At, &item.Summary); err != nil {
			rows.Close()
			return state{}, err
		}
		st.Activity = append(st.Activity, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return state{}, err
	}
	rows.Close()
	rows, err = tx.Query(ctx, `SELECT p.document_id,MAX(p.created_at) FROM parsed_documents p JOIN documents d ON d.id=p.document_id
		WHERE d.case_id=ANY($1) GROUP BY p.document_id`, caseIDs)
	if err != nil {
		return state{}, err
	}
	for rows.Next() {
		var item ParsedDocument
		if err := rows.Scan(&item.DocumentID, &item.CreatedAt); err != nil {
			rows.Close()
			return state{}, err
		}
		st.ParsedDocuments = append(st.ParsedDocuments, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return state{}, err
	}
	rows.Close()
	rows, err = tx.Query(ctx, `SELECT case_id,created_at FROM business_generations WHERE case_id=ANY($1)`, caseIDs)
	if err != nil {
		return state{}, err
	}
	for rows.Next() {
		var item generationRecord
		if err := rows.Scan(&item.CaseID, &item.Record.CreatedAt); err != nil {
			rows.Close()
			return state{}, err
		}
		st.Generations = append(st.Generations, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return state{}, err
	}
	rows.Close()
	applyReadProjections(&st)
	return st, nil
}

func (s *Store) snapshotCaseList(ctx context.Context, user accounts.User) (state, error) {
	ctx = commandContext(ctx, user)
	current, err := trustedUser(user)
	if err != nil {
		return state{}, err
	}
	tx, err := s.beginContextTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return state{}, err
	}
	defer tx.Rollback(ctx)
	if err := setLocalScope(ctx, tx, userScope(current)); err != nil {
		return state{}, err
	}
	cases, err := loadCases(ctx, tx)
	if err != nil {
		return state{}, err
	}
	visible := make([]Case, 0, len(cases))
	for _, item := range cases {
		if authorizeCase(item, current, access.Read) {
			visible = append(visible, item)
		}
	}
	st, err := loadCaseSummaries(ctx, tx, visible, true)
	if err != nil {
		return state{}, err
	}
	if len(visible) > 0 {
		ids := make([]string, 0, len(visible))
		for _, item := range visible {
			ids = append(ids, item.ID)
		}
		st.Profiles, err = loadWorkbenchProfiles(ctx, readRows(tx, "case_id=ANY($1)", ids))
		if err != nil {
			return state{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return state{}, err
	}
	return st, nil
}

func (s *Store) snapshotCaseDetail(ctx context.Context, user accounts.User, caseID string) (state, error) {
	ctx = commandContext(ctx, user)
	tx, _, item, err := s.beginCaseRead(ctx, user, caseID)
	if err != nil {
		return state{}, err
	}
	defer tx.Rollback(ctx)
	st, err := loadCaseSummaries(ctx, tx, []Case{item}, true)
	if err != nil {
		return state{}, err
	}
	q := readRows(tx, "case_id=$1", caseID)
	if st.Materials, st.MaterialVersions, st.MaterialChains, err = loadMaterialState(ctx, q); err != nil {
		return state{}, err
	}
	if st.Generations, err = loadBusinessGenerations(ctx, readRows(tx, "g.case_id=$1", caseID)); err != nil {
		return state{}, err
	}
	if st.Remediations, err = loadBusinessRemediations(ctx, q); err != nil {
		return state{}, err
	}
	if st.Archives, err = loadBusinessArchives(ctx, q); err != nil {
		return state{}, err
	}
	rows, err := tx.Query(ctx, `SELECT id,tenant_id,org_id,case_id,run_id,attempt_id,version,input_hash,output_hash,decision_snapshot_hash,digest,created_at FROM business_reports WHERE case_id=$1 ORDER BY seq`, caseID)
	if err != nil {
		return state{}, err
	}
	for rows.Next() {
		var report frozenReport
		if err := rows.Scan(&report.Record.ID, &report.TenantID, &report.OrgID, &report.CaseID, &report.Record.RunID, &report.Record.AttemptID, &report.Record.Version, &report.Record.InputHash, &report.Record.OutputHash, &report.Record.DecisionSnapshotHash, &report.Record.Digest, &report.Record.CreatedAt); err != nil {
			rows.Close()
			return state{}, err
		}
		st.Reports = append(st.Reports, report)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return state{}, err
	}
	rows.Close()
	subjects, err := loadSubjectCaseState(ctx, tx, item.TenantID, item.OwnerOrgID, caseID)
	if err != nil {
		return state{}, err
	}
	st.Subjects, st.SubjectVersions = subjects.Subjects, subjects.SubjectVersions
	st.CaseSubjectRoles, st.CaseSubjectRoleVersions = subjects.CaseSubjectRoles, subjects.CaseSubjectRoleVersions
	st.SubjectChangeRequests, st.SubjectChangeDecisions = subjects.SubjectChangeRequests, subjects.SubjectChangeDecisions
	st.SubjectSourceSnapshots = subjects.SubjectSourceSnapshots
	if run, ok := st.latestRun(caseID); ok {
		if st.Snapshots, err = loadSnapshots(ctx, readRows(tx, "run_id=$1", run.ID)); err != nil {
			return state{}, err
		}
		if attempt, ok := st.latestAttempt(run.ID); ok {
			if st.AttemptParseSelections, err = loadAttemptParseSelections(ctx, readRows(tx, "attempt_id=$1", attempt.ID)); err != nil {
				return state{}, err
			}
		}
	}
	docIDs := make([]string, 0, len(st.Documents))
	for _, doc := range st.Documents {
		docIDs = append(docIDs, doc.ID)
	}
	st.ParsedDocuments = nil
	if len(docIDs) != 0 {
		st.ParsedDocuments, err = loadParsedDocuments(ctx, readRows(tx, `id IN (SELECT DISTINCT ON (document_id) id FROM parsed_documents WHERE document_id=ANY($1) ORDER BY document_id,selection_order DESC,seq ASC)`, docIDs), st.Documents, false)
		if err != nil {
			return state{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return state{}, err
	}
	return st, nil
}

func (s *Store) snapshotCaseOriginal(ctx context.Context, user accounts.User, caseID, docID string) (state, error) {
	ctx = commandContext(ctx, user)
	tx, _, item, err := s.beginCaseRead(ctx, user, caseID)
	if err != nil {
		return state{}, err
	}
	defer tx.Rollback(ctx)
	documents, err := loadDocuments(ctx, readRows(tx, "case_id=$1 AND id=$2", caseID, docID))
	if err != nil {
		return state{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return state{}, err
	}
	return state{Cases: []Case{item}, Documents: documents}, nil
}

func (s *Store) snapshotCaseReport(ctx context.Context, user accounts.User, caseID, reportID string) (state, error) {
	ctx = commandContext(ctx, user)
	tx, current, item, err := s.beginCaseRead(ctx, user, caseID)
	if err != nil {
		return state{}, err
	}
	defer tx.Rollback(ctx)
	if err := requireCaseAction(item, current, access.Export); err != nil {
		return state{}, err
	}
	reports, err := loadBusinessReports(ctx, readRows(tx, "case_id=$1 AND id=$2", caseID, reportID))
	if err != nil {
		return state{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return state{}, err
	}
	return state{Cases: []Case{item}, Reports: reports}, nil
}
