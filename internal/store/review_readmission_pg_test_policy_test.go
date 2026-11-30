// File metadata (manifest mirror):
// Purpose: Review receipt policy projection execute requirements, legacy migration preservation, and rejected changed epochs.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"contractaudit/internal/accounts"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestReviewReceiptPolicyProjectionExecuteRequirement(t *testing.T) {
	env, ok := newDurableRoleEnvironment(t)
	if !ok {
		t.Skip("isolated PostgreSQL and restricted roles required")
	}
	tool := env.openRole(t, "tool")
	var database string
	if err := env.harness.pool.QueryRow(context.Background(), `SELECT current_database()`).Scan(&database); err != nil {
		t.Fatal(err)
	}
	owner := tenantIdentityOwnerName(database, env.harness.schema)
	var canReadDigest, canReadBody bool
	if err := env.harness.pool.QueryRow(context.Background(), `SELECT has_column_privilege($1,'execution_write_receipts','request_digest','SELECT'),has_column_privilege($1,'execution_write_receipts','response_json','SELECT')`, owner).Scan(&canReadDigest, &canReadBody); err != nil || canReadDigest || canReadBody {
		t.Fatalf("AUTH owner can read receipt payload: digest=%t body=%t err=%v", canReadDigest, canReadBody, err)
	}
	conflictFunction := pgx.Identifier{env.harness.schema}.Sanitize() + `.tenant_review_receipt_key_conflict(text,text,text,text,text,text)`
	for _, service := range []string{"execution", "core", "document", "model", "tool"} {
		cfg, err := pgx.ParseConfig(env.roleDSNs[service])
		if err != nil {
			t.Fatal(err)
		}
		var allowed bool
		if err := env.harness.pool.QueryRow(context.Background(), `SELECT has_function_privilege($1,$2,'EXECUTE')`, cfg.User, conflictFunction).Scan(&allowed); err != nil || allowed != (service == "execution") {
			t.Fatalf("%s conflict function execute=%t err=%v", service, allowed, err)
		}
	}
	var forbiddenResult bool
	denied := tool.pool.QueryRow(context.Background(), `SELECT tenant_review_receipt_key_conflict('','','','','','')`).Scan(&forbiddenResult)
	var permission *pgconn.PgError
	if !errors.As(denied, &permission) || permission.Code != "42501" {
		t.Fatalf("actual Tool login could call conflict function: %v", denied)
	}
	cfg, err := pgx.ParseConfig(env.roleDSNs["tool"])
	if err != nil {
		t.Fatal(err)
	}
	qualified := pgx.Identifier{env.harness.schema}.Sanitize() + `.tenant_review_receipt_recovery_allowed(text,text,text,text,text,text,text)`
	role := pgx.Identifier{cfg.User}.Sanitize()
	ctx := context.Background()
	if _, err := env.harness.pool.Exec(ctx, `REVOKE EXECUTE ON FUNCTION `+qualified+` FROM `+role); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := env.harness.pool.Exec(ctx, `GRANT EXECUTE ON FUNCTION `+qualified+` TO `+role); err != nil {
			t.Errorf("restore projection ACL: %v", err)
		}
	})
	var count int
	err = tool.pool.QueryRow(ctx, `SELECT count(*) FROM execution_write_receipts`).Scan(&count)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("projection requires policy EXECUTE, got %v", err)
	}
	t.Log("actual Tool projection without policy EXECUTE: SQLSTATE 42501")
	if _, err := env.harness.pool.Exec(ctx, `GRANT EXECUTE ON FUNCTION `+qualified+` TO `+role+`; GRANT EXECUTE ON FUNCTION `+qualified+` TO PUBLIC`); err != nil {
		t.Fatal(err)
	}
	if err := MigrateServiceRoles(ctx); err == nil {
		t.Fatal("unexpected PUBLIC policy function grant accepted")
	}
	if _, err := env.harness.pool.Exec(ctx, `REVOKE EXECUTE ON FUNCTION `+qualified+` FROM PUBLIC`); err != nil {
		t.Fatal(err)
	}
	if err := MigrateServiceRoles(ctx); err != nil {
		t.Fatalf("exact service function grants should be accepted: %v", err)
	}
	stamp := pgx.Identifier{env.harness.schema}.Sanitize() + `.stamp_review_receipt_origin()`
	if _, err := env.harness.pool.Exec(ctx, `GRANT EXECUTE ON FUNCTION `+stamp+` TO PUBLIC`); err != nil {
		t.Fatal(err)
	}
	if err := MigrateServiceRoles(ctx); err == nil {
		t.Fatal("unexpected PUBLIC origin trigger function grant accepted")
	}
	if _, err := env.harness.pool.Exec(ctx, `REVOKE EXECUTE ON FUNCTION `+stamp+` FROM PUBLIC`); err != nil {
		t.Fatal(err)
	}
	if err := MigrateServiceRoles(ctx); err != nil {
		t.Fatalf("exact origin function grants should be accepted: %v", err)
	}
	if _, err := env.harness.pool.Exec(ctx, `GRANT EXECUTE ON FUNCTION `+conflictFunction+` TO PUBLIC`); err != nil {
		t.Fatal(err)
	}
	if err := MigrateServiceRoles(ctx); err == nil {
		t.Fatal("unexpected PUBLIC conflict function grant accepted")
	}
	if _, err := env.harness.pool.Exec(ctx, `REVOKE EXECUTE ON FUNCTION `+conflictFunction+` FROM PUBLIC`); err != nil {
		t.Fatal(err)
	}
	if err := MigrateServiceRoles(ctx); err != nil {
		t.Fatalf("exact conflict function grants should be accepted: %v", err)
	}
	if _, err := env.harness.pool.Exec(ctx, `GRANT EXECUTE ON FUNCTION `+conflictFunction+` TO `+role); err != nil {
		t.Fatal(err)
	}
	if err := MigrateServiceRoles(ctx); err == nil {
		t.Fatal("unexpected Tool conflict function grant accepted")
	}
	if _, err := env.harness.pool.Exec(ctx, `REVOKE EXECUTE ON FUNCTION `+conflictFunction+` FROM `+role); err != nil {
		t.Fatal(err)
	}
	if err := MigrateServiceRoles(ctx); err != nil {
		t.Fatalf("exact conflict grants after Tool revocation: %v", err)
	}
}

func TestReviewReceiptLegacyMigrationPreservesPostgres(t *testing.T) {
	for _, oldVersion := range []int{41, 42} {
		t.Run(fmt.Sprintf("schema=%d", oldVersion), func(t *testing.T) {
			f, ok := newDurableCaseFixture(t)
			if !ok {
				t.Skip("isolated PostgreSQL and restricted roles required")
			}
			ctxA := WithAdmissionSessionToken(context.Background(), f.sessionToken)
			execution := f.environment.openRole(t, "execution")
			execution.UseOperationAuthority(durableTestOperationAuthority{core: f.core})
			execution.UseDocumentPreparer(f.document)
			execution.UseModels(&frozenOCRModel{})
			original, err := execution.StartReviewAsync(WithReviewIdempotency(ctxA, "pre-upgrade"), f.admin, f.caseID)
			if err != nil {
				t.Fatal(err)
			}
			var stamp, digest string
			var version int64
			var response []byte
			if err := f.environment.harness.pool.QueryRow(ctxA, `SELECT command_session,command_version,request_digest,response_json FROM execution_write_receipts WHERE case_id=$1`, f.caseID).Scan(&stamp, &version, &digest, &response); err != nil {
				t.Fatal(err)
			}
			// Reconstruct the old policy without inventing a historical origin.
			restoreReviewReceiptVersionForTest(t, ctxA, f.environment.harness.pool, f.environment.harness.schema, oldVersion)
			var beforeCheck string
			if err := f.environment.harness.pool.QueryRow(ctxA, `SELECT pg_get_expr(polwithcheck,polrelid) FROM pg_policy WHERE polrelid='execution_write_receipts'::regclass AND polname='command_receipt_context'`).Scan(&beforeCheck); err != nil {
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
			tx, err := execution.beginContextTx(commandContext(ctxB, actor), pgx.TxOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if err := setLocalScope(ctxB, tx, userScope(actor)); err != nil {
				t.Fatal(err)
			}
			var before int
			err = tx.QueryRow(ctxB, `SELECT count(*) FROM execution_write_receipts WHERE case_id=$1`, f.caseID).Scan(&before)
			_ = tx.Rollback(ctxB)
			if err != nil || before != 0 {
				t.Fatalf("historical schema did not retain its old session fence: %d %v", before, err)
			}
			if err := migrate(ctxB, f.environment.harness.pool, f.environment.harness.schema); err != nil {
				t.Fatal(err)
			}
			if err := MigrateServiceRoles(ctxB); err != nil {
				t.Fatal(err)
			}
			var afterCheck string
			if err := f.environment.harness.pool.QueryRow(ctxB, `SELECT pg_get_expr(polwithcheck,polrelid) FROM pg_policy WHERE polrelid='execution_write_receipts'::regclass AND polname='command_receipt_context'`).Scan(&afterCheck); err != nil || afterCheck != beforeCheck {
				t.Fatalf("upgrade changed the original receipt write check: %v", err)
			}
			if replay, err := execution.StartReviewAsync(WithReviewIdempotency(ctxA, "pre-upgrade"), f.admin, f.caseID); err != nil || replay != original {
				t.Fatalf("legacy receipt must replay in its original session: %+v %v", replay, err)
			}
			for _, candidate := range []struct {
				ctx  context.Context
				user accounts.User
				want bool
			}{{ctxA, f.admin, false}, {ctxB, actor, true}} {
				tx, err := execution.beginContextTx(commandContext(candidate.ctx, candidate.user), pgx.TxOptions{})
				if err != nil {
					t.Fatal(err)
				}
				if err := setLocalScope(candidate.ctx, tx, userScope(candidate.user)); err != nil {
					t.Fatal(err)
				}
				route := "POST /api/cases/" + f.caseID + "/reviews"
				if _, err := tx.Exec(candidate.ctx, `SELECT set_config('app.review_receipt_route',$1,true),set_config('app.review_receipt_key','pre-upgrade',true)`, route); err != nil {
					t.Fatal(err)
				}
				var conflict bool
				err = tx.QueryRow(candidate.ctx, `SELECT tenant_review_receipt_key_conflict($1,$2,$3,$4,$5,'pre-upgrade')`, candidate.user.TenantID, candidate.user.OrgID, f.caseID, candidate.user.ID, route).Scan(&conflict)
				_ = tx.Rollback(candidate.ctx)
				if err != nil || conflict != candidate.want {
					t.Fatalf("legacy original session conflict=%t want=%t err=%v", conflict, candidate.want, err)
				}
			}
			if _, err := execution.StartReviewAsync(WithReviewIdempotency(ctxB, "pre-upgrade"), actor, f.caseID); !isConflictFault(err) {
				t.Fatalf("legacy receipt without frozen origin must reject a new session: %v", err)
			}
			detail, err := f.core.GetCase(f.admin, f.caseID)
			if err != nil || len(detail.MaterialSelection.DocumentIDs) < 2 {
				t.Fatalf("legacy readiness fixture: %v", err)
			}
			if err := f.document.ConfirmMaterialSelection(ctxA, f.admin, f.caseID, detail.MaterialSelection.Version, detail.MaterialSelection.DocumentIDs[:1]); err != nil {
				t.Fatal(err)
			}
			if _, err := execution.StartReviewAsync(WithReviewIdempotency(ctxB, "pre-upgrade"), actor, f.caseID); !isConflictFault(err) || !strings.Contains(err.Error(), "查看既有审查记录") {
				t.Fatalf("legacy conflict must precede changed readiness: %v", err)
			}
			if replay, err := execution.StartReviewAsync(WithReviewIdempotency(ctxA, "pre-upgrade"), f.admin, f.caseID); err != nil || replay != original {
				t.Fatalf("same original session lost its receipt after readiness changed: %+v %v", replay, err)
			}
			if _, err := f.environment.harness.pool.Exec(ctxA, `UPDATE sessions SET context_version=context_version+1 WHERE token=$1`, accounts.SessionTokenDigest(f.sessionToken)); err != nil {
				t.Fatal(err)
			}
			rebound, _, err := f.core.AuthenticateSession(context.Background(), f.sessionToken)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := execution.StartReviewAsync(WithReviewIdempotency(ctxA, "pre-upgrade"), rebound, f.caseID); !isConflictFault(err) {
				t.Fatalf("legacy receipt must reject the original session after its version changed: %v", err)
			}
			var afterStamp, afterDigest string
			var afterVersion int64
			var afterResponse []byte
			var afterOrigin *string
			if err := f.environment.harness.pool.QueryRow(ctxB, `SELECT command_session,command_version,request_digest,response_json,command_origin_org FROM execution_write_receipts WHERE case_id=$1`, f.caseID).Scan(&afterStamp, &afterVersion, &afterDigest, &afterResponse, &afterOrigin); err != nil || stamp != afterStamp || version != afterVersion || digest != afterDigest || !bytes.Equal(response, afterResponse) || afterOrigin != nil {
				t.Fatalf("upgrade rewrote the original receipt: %v", err)
			}
			if err := f.core.Logout(f.sessionToken); err != nil {
				t.Fatal(err)
			}
			if _, err := execution.StartReviewAsync(WithReviewIdempotency(ctxB, "pre-upgrade"), actor, f.caseID); !isConflictFault(err) {
				t.Fatalf("deleted old session must not supply an inferred origin: %v", err)
			}
			var runs, attempts, jobs, outbox, receipts int
			err = f.environment.harness.pool.QueryRow(ctxB, `SELECT
				(SELECT count(*) FROM review_runs WHERE case_id=$1),
				(SELECT count(*) FROM review_attempts WHERE run_id IN (SELECT id FROM review_runs WHERE case_id=$1)),
				(SELECT count(*) FROM worker_jobs WHERE case_id=$1),
				(SELECT count(*) FROM outbox_events WHERE case_id=$1),
				(SELECT count(*) FROM execution_write_receipts WHERE case_id=$1)`, f.caseID).Scan(&runs, &attempts, &jobs, &outbox, &receipts)
			if err != nil || runs != 1 || attempts != 1 || jobs != 1 || outbox != 1 || receipts != 1 {
				t.Fatalf("legacy retry created facts: runs=%d attempts=%d jobs=%d outbox=%d receipts=%d err=%v", runs, attempts, jobs, outbox, receipts, err)
			}
		})
	}
}

func TestReviewReceiptRejectsChangedEpochPostgres(t *testing.T) {
	f, ok := newDurableCaseFixture(t)
	if !ok {
		t.Skip("isolated PostgreSQL and restricted roles required")
	}
	ctxA := WithAdmissionSessionToken(context.Background(), f.sessionToken)
	if _, err := f.environment.harness.pool.Exec(ctxA, `INSERT INTO identity_tenants(tenant_id,display_name,status) VALUES($1,'receipt epoch','active')`, f.admin.TenantID); err != nil {
		t.Fatal(err)
	}
	execution := f.environment.openRole(t, "execution")
	execution.UseOperationAuthority(durableTestOperationAuthority{core: f.core})
	execution.UseDocumentPreparer(f.document)
	execution.UseModels(&frozenOCRModel{})
	accepted, err := execution.StartReviewAsync(WithReviewIdempotency(ctxA, "epoch"), f.admin, f.caseID)
	if err != nil {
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
	_, err = f.environment.harness.pool.Exec(ctxB, `UPDATE worker_jobs SET tenant_live_epoch=tenant_live_epoch+1 WHERE id=$1`, accepted.JobID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "P0001" {
		t.Fatalf("the accepted job epoch must be immutable: %v", err)
	}
	if replayed, err := execution.StartReviewAsync(WithReviewIdempotency(ctxB, "epoch"), actor, f.caseID); err != nil || replayed != accepted {
		t.Fatalf("current target epoch must replay: %+v %v", replayed, err)
	}
	if _, err := f.environment.harness.pool.Exec(ctxB, `UPDATE identity_tenants SET live_epoch=live_epoch+1 WHERE tenant_id=$1`, actor.TenantID); err != nil {
		t.Fatal(err)
	}
	if _, err := execution.StartReviewAsync(WithReviewIdempotency(ctxB, "epoch"), actor, f.caseID); err == nil {
		t.Fatal("old attempt epoch replayed after tenant epoch changed")
	}
}
