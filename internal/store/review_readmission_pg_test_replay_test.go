// File metadata (manifest mirror):
// Purpose: Review receipt replay acceptance tests: replay after a new session, concurrent sessions, and session and service boundary projections.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"contractaudit/internal/accounts"
	"contractaudit/internal/model"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// An accepted command must retain its receipt when the same actor logs in
// again after the original response was lost.
func TestReviewReceiptReplayAfterNewSessionPostgres(t *testing.T) {
	for _, readmit := range []bool{false, true} {
		t.Run(fmt.Sprintf("readmit=%v", readmit), func(t *testing.T) {
			f, ok := newDurableCaseFixture(t)
			if !ok {
				t.Skip("isolated PostgreSQL and restricted roles required")
			}
			ctxA := WithAdmissionSessionToken(context.Background(), f.sessionToken)
			execution := f.environment.openRole(t, "execution")
			execution.UseOperationAuthority(durableTestOperationAuthority{core: f.core})
			execution.UseDocumentPreparer(f.document)
			execution.UseModels(&frozenOCRModel{})
			scan, err := f.document.AddDocument(ctxA, f.admin, f.caseID, "attachment", "scan.png", "image/png", model.SampleWarrantyPNG)
			if err != nil {
				t.Fatal(err)
			}
			var target JobAcceptance
			if readmit {
				var err error
				target, err = execution.StartReviewAsync(ctxA, f.admin, f.caseID)
				if err != nil {
					t.Fatal(err)
				}
				if err = execution.CancelReview(ctxA, f.admin, f.caseID, target.RunID); err != nil {
					t.Fatal(err)
				}
			}
			command := func(ctx context.Context) context.Context {
				if readmit {
					return readmissionContext(ctx, "lost-response", target)
				}
				return WithReviewIdempotency(ctx, "lost-response")
			}
			original, err := execution.StartReviewAsync(command(ctxA), f.admin, f.caseID)
			if err != nil {
				t.Fatalf("session A acceptance: %v", err)
			}
			token, err := f.core.EstablishSession(f.admin, "client")
			if err != nil {
				t.Fatal(err)
			}
			actor, _, err := f.core.AuthenticateSession(context.Background(), token)
			if err != nil {
				t.Fatal(err)
			}
			ctxB := WithAdmissionSessionToken(context.Background(), token)
			replayed, err := execution.StartReviewAsync(command(ctxB), actor, f.caseID)
			if err != nil || replayed != original {
				t.Fatalf("session B must replay original acceptance: original=%+v replay=%+v error=%v", original, replayed, err)
			}
			if _, err := execution.StartReviewAsyncScope(command(ctxB), actor, f.caseID, "", "", ReviewScopeSingleContract); !isConflictFault(err) {
				t.Fatalf("same key with different body must conflict: %v", err)
			}
			detail, err := f.core.GetCase(actor, f.caseID)
			if err != nil {
				t.Fatal(err)
			}
			if err := f.document.ConfirmMaterialSelection(ctxB, actor, f.caseID, detail.MaterialSelection.Version, []string{scan}); err != nil {
				t.Fatal(err)
			}
			replayed, err = execution.StartReviewAsync(command(ctxB), actor, f.caseID)
			if err != nil || replayed != original {
				t.Fatalf("changed readiness must still replay original: %+v %v", replayed, err)
			}
			if _, err := execution.StartReviewAsync(WithReviewIdempotency(ctxB, "new-intent"), actor, f.caseID); err == nil {
				t.Fatal("new intent ignored current material readiness")
			}
			var stamp string
			var version int64
			var runs, attempts, jobs, outbox, receipts int
			err = f.environment.harness.pool.QueryRow(ctxB, `SELECT command_session,command_version,
				(SELECT count(*) FROM review_runs WHERE case_id=$1),
				(SELECT count(*) FROM review_attempts WHERE run_id IN (SELECT id FROM review_runs WHERE case_id=$1)),
				(SELECT count(*) FROM worker_jobs WHERE case_id=$1),
				(SELECT count(*) FROM outbox_events WHERE case_id=$1),
				(SELECT count(*) FROM execution_write_receipts WHERE case_id=$1)
				FROM execution_write_receipts WHERE case_id=$1 AND idempotency_key='lost-response'`, f.caseID).
				Scan(&stamp, &version, &runs, &attempts, &jobs, &outbox, &receipts)
			want := 1
			if readmit {
				want = 2
			}
			if err != nil || stamp != accounts.SessionTokenDigest(f.sessionToken) || version != 1 || runs != want || attempts != want || jobs != want || outbox != want || receipts != 1 {
				t.Fatalf("replay changed command stamp or duplicated facts: version=%d runs=%d attempts=%d jobs=%d outbox=%d receipts=%d err=%v", version, runs, attempts, jobs, outbox, receipts, err)
			}
		})
	}
}

func TestReviewReceiptConcurrentSessionsPostgres(t *testing.T) {
	for _, scenario := range []struct{ readmit, differentKeys bool }{{false, false}, {true, false}, {true, true}} {
		t.Run(fmt.Sprintf("readmit=%v/different_keys=%v", scenario.readmit, scenario.differentKeys), func(t *testing.T) {
			f, ok := newDurableCaseFixture(t)
			if !ok {
				t.Skip("isolated PostgreSQL and restricted roles required")
			}
			ctxA := WithAdmissionSessionToken(context.Background(), f.sessionToken)
			first := f.environment.openRole(t, "execution")
			second := f.environment.openRole(t, "execution")
			for _, st := range []*Store{first, second} {
				st.UseOperationAuthority(durableTestOperationAuthority{core: f.core})
				st.UseDocumentPreparer(f.document)
				st.UseModels(&frozenOCRModel{})
			}
			var target JobAcceptance
			if scenario.readmit {
				if _, err := f.document.AddDocument(ctxA, f.admin, f.caseID, "attachment", "scan.png", "image/png", model.SampleWarrantyPNG); err != nil {
					t.Fatal(err)
				}
				var err error
				target, err = first.StartReviewAsync(ctxA, f.admin, f.caseID)
				if err != nil {
					t.Fatal(err)
				}
				if err := first.CancelReview(ctxA, f.admin, f.caseID, target.RunID); err != nil {
					t.Fatal(err)
				}
			}
			token, err := f.core.EstablishSession(f.admin, "client")
			if err != nil {
				t.Fatal(err)
			}
			actor, _, err := f.core.AuthenticateSession(context.Background(), token)
			if err != nil {
				t.Fatal(err)
			}
			ctxB := WithAdmissionSessionToken(context.Background(), token)
			var values [2]JobAcceptance
			var errs [2]error
			var group sync.WaitGroup
			for i, call := range []struct {
				st   *Store
				ctx  context.Context
				user accounts.User
			}{{first, ctxA, f.admin}, {second, ctxB, actor}} {
				group.Add(1)
				go func(i int, call struct {
					st   *Store
					ctx  context.Context
					user accounts.User
				}) {
					defer group.Done()
					key := "concurrent-sessions"
					if scenario.differentKeys {
						key = fmt.Sprintf("concurrent-sessions-%d", i)
					}
					ctx := WithReviewIdempotency(call.ctx, key)
					if scenario.readmit {
						ctx = WithReviewReadmission(ctx, ReviewReadmission{target.RunID, target.AttemptID})
					}
					values[i], errs[i] = call.st.StartReviewAsync(ctx, call.user, f.caseID)
				}(i, call)
			}
			group.Wait()
			if scenario.differentKeys {
				successes, conflicts := 0, 0
				for _, err := range errs {
					if err == nil {
						successes++
					} else if isConflictFault(err) {
						conflicts++
					}
				}
				if successes != 1 || conflicts != 1 {
					t.Fatalf("different new intents: values=%+v errors=%v", values, errs)
				}
			} else if errs[0] != nil || errs[1] != nil || values[0] != values[1] {
				t.Fatalf("concurrent sessions must receive one acceptance: values=%+v errors=%v", values, errs)
			}
			var runs, attempts, jobs, outbox, receipts int
			err = f.environment.harness.pool.QueryRow(ctxA, `SELECT
				(SELECT count(*) FROM review_runs WHERE case_id=$1),
				(SELECT count(*) FROM review_attempts WHERE run_id IN (SELECT id FROM review_runs WHERE case_id=$1)),
				(SELECT count(*) FROM worker_jobs WHERE case_id=$1),
				(SELECT count(*) FROM outbox_events WHERE case_id=$1),
				(SELECT count(*) FROM execution_write_receipts WHERE case_id=$1 AND idempotency_key LIKE 'concurrent-sessions%')`, f.caseID).
				Scan(&runs, &attempts, &jobs, &outbox, &receipts)
			want := 1
			if scenario.readmit {
				want = 2
			}
			if err != nil || runs != want || attempts != want || jobs != want || outbox != want || receipts != 1 {
				t.Fatalf("concurrent facts: runs=%d attempts=%d jobs=%d outbox=%d receipts=%d err=%v", runs, attempts, jobs, outbox, receipts, err)
			}
		})
	}
}

func TestReviewReceiptSessionAndServiceBoundariesPostgres(t *testing.T) {
	f, ok := newDurableCaseFixture(t)
	if !ok {
		t.Skip("isolated PostgreSQL and restricted roles required")
	}
	ctxA := WithAdmissionSessionToken(context.Background(), f.sessionToken)
	execution := f.environment.openRole(t, "execution")
	execution.UseOperationAuthority(durableTestOperationAuthority{core: f.core})
	execution.UseDocumentPreparer(f.document)
	execution.UseModels(&frozenOCRModel{})
	if _, err := execution.StartReviewAsync(WithReviewIdempotency(ctxA, "boundary"), f.admin, f.caseID); err != nil {
		t.Fatal(err)
	}
	token, err := f.core.EstablishSession(f.admin, "client")
	if err != nil {
		t.Fatal(err)
	}
	actor, _, err := f.core.AuthenticateSession(context.Background(), token)
	if err != nil {
		t.Fatal(err)
	}
	ctxB := WithAdmissionSessionToken(context.Background(), token)
	route := "POST /api/cases/" + f.caseID + "/reviews"
	query := func(st *Store, user accounts.User, ctx context.Context, route, key string) (int, error) {
		t.Helper()
		tx, err := st.beginContextTx(commandContext(ctx, user), pgx.TxOptions{})
		if err != nil {
			return 0, err
		}
		defer tx.Rollback(context.Background())
		if err = setLocalScope(ctx, tx, userScope(user)); err != nil {
			return 0, err
		}
		if _, err = tx.Exec(ctx, `SELECT set_config('app.review_receipt_route',$1,true),set_config('app.review_receipt_key',$2,true)`, route, key); err != nil {
			return 0, err
		}
		var count int
		err = tx.QueryRow(ctx, `SELECT count(*) FROM execution_write_receipts WHERE case_id=$1`, f.caseID).Scan(&count)
		return count, err
	}
	for _, role := range []string{"execution", "core", "document", "model", "tool"} {
		st := execution
		if role != "execution" {
			st = f.environment.openRole(t, role)
		}
		var sessionUser, currentUser string
		if err := st.pool.QueryRow(ctxB, `SELECT session_user,current_user`).Scan(&sessionUser, &currentUser); err != nil || sessionUser != currentUser {
			t.Fatalf("%s actual login: %v", role, err)
		}
		count, err := query(st, actor, ctxB, route, "boundary")
		want := 0
		if role == "execution" {
			want = 1
		}
		if err != nil || count != want {
			t.Fatalf("%s projection count=%d want=%d err=%v", role, count, want, err)
		}
	}
	for _, selector := range []struct{ route, key string }{{route, "wrong"}, {route + "/other", "boundary"}, {"POST /api/cases/other/reviews", "boundary"}} {
		if count, err := query(execution, actor, ctxB, selector.route, selector.key); err != nil || count != 0 {
			t.Fatalf("wrong selector read=%d err=%v", count, err)
		}
	}
	for _, statement := range []string{`UPDATE execution_write_receipts SET response_json='{}'::jsonb WHERE case_id=$1`, `DELETE FROM execution_write_receipts WHERE case_id=$1`} {
		tx, err := execution.beginContextTx(commandContext(ctxB, actor), pgx.TxOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if err := setLocalScope(ctxB, tx, userScope(actor)); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctxB, `SELECT set_config('app.review_receipt_route',$1,true),set_config('app.review_receipt_key','boundary',true)`, route); err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctxB, statement, f.caseID)
		_ = tx.Rollback(ctxB)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Fatalf("execution role could rewrite a receipt: %v", err)
		}
	}
	execution.UseReadOnly(true)
	if _, err := execution.StartReviewAsync(WithReviewIdempotency(ctxB, "boundary"), actor, f.caseID); err == nil {
		t.Fatal("read-only replay accepted")
	}
	execution.UseReadOnly(false)
	if _, err := f.environment.harness.pool.Exec(ctxB, `UPDATE cases SET business_status='archived',archived_at=clock_timestamp()::text WHERE id=$1`, f.caseID); err != nil {
		t.Fatal(err)
	}
	if count, err := query(execution, actor, ctxB, route, "boundary"); err != nil || count != 0 {
		t.Fatalf("archived selector read=%d err=%v", count, err)
	}
	if _, err := execution.StartReviewAsync(WithReviewIdempotency(ctxB, "boundary"), actor, f.caseID); err == nil {
		t.Fatal("archived replay accepted")
	}
	if _, err := f.environment.harness.pool.Exec(ctxB, `UPDATE cases SET business_status='active',archived_at=NULL,member_ids='[]' WHERE id=$1`, f.caseID); err != nil {
		t.Fatal(err)
	}
	if count, err := query(execution, actor, ctxB, route, "boundary"); err != nil || count != 0 {
		t.Fatalf("revoked selector read=%d err=%v", count, err)
	}
	if _, err := execution.StartReviewAsync(WithReviewIdempotency(ctxB, "boundary"), actor, f.caseID); err == nil {
		t.Fatal("revoked replay accepted")
	}
	if _, err := f.environment.harness.pool.Exec(ctxB, `UPDATE cases SET member_ids=$2 WHERE id=$1`, f.caseID, fmt.Sprintf(`["%s"]`, actor.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.environment.harness.pool.Exec(ctxB, `UPDATE sessions SET context_version=context_version+1 WHERE token=$1`, accounts.SessionTokenDigest(token)); err != nil {
		t.Fatal(err)
	}
	if _, err := execution.StartReviewAsync(WithReviewIdempotency(ctxB, "boundary"), actor, f.caseID); err == nil {
		t.Fatal("stale context replay accepted")
	}
	actor, _, err = f.core.AuthenticateSession(context.Background(), token)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.environment.harness.pool.Exec(ctxB, `UPDATE sessions SET expires_at='2000-01-01T00:00:00Z' WHERE token=$1`, accounts.SessionTokenDigest(token)); err != nil {
		t.Fatal(err)
	}
	if _, err := execution.StartReviewAsync(WithReviewIdempotency(ctxB, "boundary"), actor, f.caseID); err == nil {
		t.Fatal("expired session replay accepted")
	}
}
