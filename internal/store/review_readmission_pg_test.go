// File metadata (manifest mirror):
// Purpose: Verifies fresh admissions, immutable command origin organizations, exact receipt replay across sessions, scoped conflict detection, current authorization and tenant epochs, and legacy migration preservation with restricted PostgreSQL roles.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-04
// Updated: 2026-11-30
// Revision: r8
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func readmissionContext(ctx context.Context, key string, a JobAcceptance) context.Context {
	ctx = WithReviewIdempotency(ctx, key)
	return WithReviewReadmission(ctx, ReviewReadmission{RunID: a.RunID, AttemptID: a.AttemptID})
}

// Reconstruct a historical receipt policy only inside an isolated test schema.
func restoreReviewReceiptVersionForTest(t *testing.T, ctx context.Context, pool *pgxpool.Pool, schema string, version int) {
	t.Helper()
	if version != 41 && version != 42 {
		t.Fatalf("unsupported historical fixture version: %d", version)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	var database string
	if err := tx.QueryRow(ctx, `SELECT current_database()`).Scan(&database); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `ALTER POLICY command_receipt_context ON execution_write_receipts
		USING (NULLIF(current_setting('app.command_digest',true),'') IS NULL OR command_session=current_setting('app.command_digest',true) AND command_version=NULLIF(current_setting('app.command_version',true),'')::bigint);
		DROP TRIGGER review_receipt_origin ON execution_write_receipts;
		DROP FUNCTION tenant_review_receipt_key_conflict(text,text,text,text,text,text);
		DROP FUNCTION tenant_review_receipt_recovery_allowed(text,text,text,text,text,text,text);
		DROP FUNCTION stamp_review_receipt_origin()`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `REVOKE SELECT (tenant_id,org_id,case_id,actor_id,route,idempotency_key,command_session,command_version,command_origin_org) ON execution_write_receipts FROM `+pgx.Identifier{tenantIdentityOwnerName(database, schema)}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `ALTER TABLE execution_write_receipts DROP COLUMN command_origin_org`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `ALTER POLICY command_receipt_context ON core_write_receipts
		USING (NULLIF(current_setting('app.command_digest',true),'') IS NULL OR command_session=current_setting('app.command_digest',true) AND command_version=NULLIF(current_setting('app.command_version',true),'')::bigint)
		WITH CHECK (NULLIF(current_setting('app.command_digest',true),'') IS NULL OR command_session=current_setting('app.command_digest',true) AND command_version=NULLIF(current_setting('app.command_version',true),'')::bigint);
		DROP TRIGGER report_receipt_origin ON core_write_receipts;
		DROP FUNCTION tenant_report_receipt_key_conflict(text,text,text,text,text,text);
		DROP FUNCTION tenant_report_receipt_recovery_allowed(text,text,text,text,text,text,text);
		DROP FUNCTION stamp_report_receipt_origin()`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `REVOKE SELECT (tenant_id,org_id,case_id,actor_id,route,idempotency_key,command_session,command_version,command_origin_org)
		ON core_write_receipts FROM `+pgx.Identifier{tenantIdentityOwnerName(database, schema)}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `ALTER TABLE core_write_receipts DROP COLUMN command_origin_org`); err != nil {
		t.Fatal(err)
	}
	if version == 42 {
		catalog, err := migrationCatalog()
		if err != nil {
			t.Fatal(err)
		}
		if err := executeMigrationSQL(ctx, tx, schema, catalog[41].sql); err != nil {
			t.Fatal(err)
		}
		rows, err := tx.Query(ctx, `SELECT role_name FROM service_database_roles`)
		if err != nil {
			t.Fatal(err)
		}
		var roles []string
		for rows.Next() {
			var role string
			if err := rows.Scan(&role); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			roles = append(roles, role)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		rows.Close()
		if _, err := tx.Exec(ctx, `SET LOCAL ROLE `+pgx.Identifier{tenantIdentityOwnerName(database, schema)}.Sanitize()); err != nil {
			t.Fatal(err)
		}
		for _, role := range roles {
			if _, err := tx.Exec(ctx, `GRANT EXECUTE ON FUNCTION `+pgx.Identifier{schema}.Sanitize()+`.tenant_review_receipt_recovery_allowed(text,text,text,text,text,text) TO `+pgx.Identifier{role}.Sanitize()); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := tx.Exec(ctx, `RESET ROLE`); err != nil {
			t.Fatal(err)
		}
	}
	// Reconstruct the pre-47 generation and Knowledge schema before replay.
	if _, err := tx.Exec(ctx, `ALTER TABLE business_generations DROP COLUMN template_digest;
		ALTER TABLE governed_knowledge_versions DROP CONSTRAINT governed_knowledge_versions_kind_check;
		ALTER TABLE governed_knowledge_versions ADD CONSTRAINT governed_knowledge_versions_kind_check CHECK (kind IN ('policy','guidance','exception','experience','legal'))`); err != nil {
		t.Fatal(err)
	}
	// Remove migration 46 objects before replaying from the historical version.
	if _, err := tx.Exec(ctx, `DROP FUNCTION fulfillment_reminder_enqueue(text,uuid,uuid,text,text,text,bigint,text,text,integer,integer,integer,integer,boolean);
        DROP FUNCTION fulfillment_reminder_cancel_job(text,uuid,uuid);
        DROP FUNCTION fulfillment_reminder_lock_claim(text,text,text,text,bigint,boolean);
        DROP FUNCTION fulfillment_reminder_finish_claim(text,text,text,text,bigint,boolean);
        DROP TABLE clm_fulfillment_reminder_attempts, clm_fulfillment_reminder_deliveries, clm_fulfillment_reminder_history, clm_fulfillment_reminders;
        DROP FUNCTION guard_fulfillment_reminder();
        ALTER TABLE worker_jobs DROP CONSTRAINT worker_jobs_kind_identity;
        ALTER TABLE worker_jobs ALTER COLUMN case_id SET NOT NULL;
        ALTER TABLE worker_jobs ADD CONSTRAINT worker_jobs_kind_identity CHECK (
          (kind='review' AND run_id IS NOT NULL AND run_id<>'' AND attempt_id IS NOT NULL AND attempt_id<>'') OR
          (kind='experience_distill' AND run_id IS NULL AND attempt_id IS NULL));`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SET LOCAL ROLE `+pgx.Identifier{tenantIdentityOwnerName(database, schema)}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `DROP FUNCTION tenant_reminder_member(text,text)`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `RESET ROLE`); err != nil {
		t.Fatal(err)
	}
	// The historical fixture must remove objects introduced after its target
	// version before their migrations are replayed.
	if _, err := tx.Exec(ctx, `DROP TABLE execution_agent_step_checkpoints; DROP FUNCTION guard_execution_agent_step_checkpoint()`); err != nil {
		t.Fatal(err)
	}
	// Remove migration 49 objects before replaying the clause proposal schema.
	if _, err := tx.Exec(ctx, `DROP TABLE clm_clause_proposal_receipts, clm_clause_proposal_decisions, clm_clause_proposals`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM schema_migrations WHERE version>$1`, version); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}
