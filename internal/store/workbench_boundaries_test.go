// File metadata (manifest mirror):
// Purpose: Exercises the `store` package behavior through TestWorkbenchProfileTenantNumberOwnershipAndVersionBoundaries, TestWorkbenchTaskAuthorizationReferencesAndOptimisticUpdates, TestWorkbenchRelationsRequireBothVisibleEndpointsAndRejectReverseDuplicates, TestWorkbenchMutationsPreserveStateWhenReadOnlyOrArchived, TestWorkbenchKnowledgeVersionsAreImmutableIdempotentAndTenantScoped; these checks pin observable state, error handling, or wire/database compatibility for this module. Test cases include read only/, archived/.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-30
// Revision: r4
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
)

type workbenchBoundaryActors struct {
	owner, clerk, reviewer, viewer accounts.User
	otherOrg, foreign, disabled    accounts.User
}

func workbenchBoundaryDirectory(t *testing.T) workbenchBoundaryActors {
	t.Helper()
	lookup := func(id string) accounts.User {
		user, ok := accounts.ByID(id)
		if !ok {
			t.Fatalf("missing test actor %q", id)
		}
		return user
	}
	actors := workbenchBoundaryActors{
		owner: lookup("demo-admin"), clerk: lookup("demo-clerk"),
		reviewer: lookup("demo-reviewer"), viewer: lookup("demo-viewer"),
	}
	users := accounts.List()
	for i := range users {
		users[i].Issuer, users[i].Subject = "https://workbench-directory.invalid", users[i].ID
		role, scope := "case_owner", "self"
		if users[i].Role == "reviewer" || users[i].Role == "viewer" {
			role, scope = users[i].Role, "tenant"
		}
		users[i].Grants = []access.Grant{{Role: role, Scope: scope}}
	}
	for _, spec := range []struct {
		id, tenant, org string
		enabled         bool
	}{
		{"workbench-other-org", actors.owner.TenantID, "other-branch", true},
		{"workbench-foreign", "workbench-other-tenant", "foreign-branch", true},
		{"workbench-disabled", actors.owner.TenantID, actors.owner.OrgID, false},
	} {
		users = append(users, accounts.User{
			ID: spec.id, DisplayName: spec.id, Role: "clerk", TenantID: spec.tenant, OrgID: spec.org,
			Enabled: spec.enabled, Issuer: "https://workbench-directory.invalid", Subject: spec.id,
			Grants: []access.Grant{{Role: "case_owner", Scope: "self"}},
		})
	}
	body, err := json.Marshal(map[string]any{"users": users})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "directory.json")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := accounts.ConfigureDirectory(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := accounts.ConfigureDirectory(""); err != nil {
			t.Errorf("restore demo directory: %v", err)
		}
	})
	actors.otherOrg = lookup("workbench-other-org")
	actors.foreign = lookup("workbench-foreign")
	actors.disabled = users[len(users)-1]
	return actors
}

func workbenchBoundaryCase(t *testing.T, st *Store, user accounts.User, title string) string {
	t.Helper()
	id, err := st.CreateCase(user, title, "procurement_ict")
	if err != nil {
		t.Fatalf("create %s: %v", title, err)
	}
	return id
}

func workbenchBoundaryState(t *testing.T, st *Store, user accounts.User) state {
	t.Helper()
	loaded, err := st.snapshotAs(user)
	if err != nil {
		t.Fatalf("load persisted workbench: %v", err)
	}
	return loaded
}

func workbenchBoundaryFault(t *testing.T, err error, status int, code string) {
	t.Helper()
	var apiErr *fault.Error
	if !errors.As(err, &apiErr) || apiErr.Status != status || apiErr.Code != code {
		t.Fatalf("error = %v, want %d %s", err, status, code)
	}
}

func workbenchBoundaryUnchanged(t *testing.T, st *Store, user accounts.User, before state) {
	t.Helper()
	after := workbenchBoundaryState(t, st, user)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("rejected operation changed persisted business data or appended activity/audit")
	}
}

func workbenchBoundaryGrant(t *testing.T, userID, caseID string) {
	t.Helper()
	users := accounts.List()
	found := false
	for i := range users {
		if users[i].ID == userID {
			users[i].Grants = append(users[i].Grants, access.Grant{Role: "case_owner", Scope: "case", CaseID: caseID})
			found = true
		}
	}
	if !found {
		t.Fatalf("cannot grant case access to missing actor %q", userID)
	}
	body, err := json.Marshal(map[string]any{"users": users})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "granted-directory.json")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := accounts.ConfigureDirectory(path); err != nil {
		t.Fatal(err)
	}
}

func workbenchBoundaryRun(t *testing.T, st *Store, user accounts.User, caseID, runID, runState, created string, attempts ...Attempt) {
	t.Helper()
	ctx := context.Background()
	tx, err := st.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err := setLocalScope(ctx, tx, userScope(user)); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO review_runs (id,tenant_id,org_id,case_id,state,created_at,updated_at) VALUES ($1,$2,$3,$4,$5,$6,$6)`,
		runID, user.TenantID, user.OrgID, caseID, runState, created); err != nil {
		t.Fatalf("seed persisted review run: %v", err)
	}
	for _, attempt := range attempts {
		if _, err := tx.Exec(ctx, `INSERT INTO review_attempts (id,tenant_id,org_id,run_id,ordinal,state,accepted_at,started_at,finished_at,history_kind,actor_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
			attempt.ID, user.TenantID, user.OrgID, runID, attempt.Ordinal, attempt.State, created, attempt.StartedAt, attempt.FinishedAt, "legacy_unfrozen", user.ID); err != nil {
			t.Fatalf("seed persisted review attempt: %v", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func workbenchBoundaryFinding(t *testing.T, st *Store, user accounts.User, caseID, runID, attemptID, findingID string, severity *string) {
	t.Helper()
	if _, err := st.pool.Exec(context.Background(), `INSERT INTO findings
		(id,tenant_id,org_id,case_id,run_id,attempt_id,origin,domain,claim,relation,version,severity,anchors,created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		findingID, user.TenantID, user.OrgID, caseID, runID, attemptID, "comparator", "commercial", "需复核合同条款。", "conflict", 1, severity, "[]", "2026-04-01T00:00:00Z"); err != nil {
		t.Fatalf("seed persisted finding: %v", err)
	}
}

func workbenchBoundaryRemediation(t *testing.T, st *Store, user accounts.User, caseID, runID, attemptID, id, status string) {
	t.Helper()
	ctx := context.Background()
	record := Remediation{ID: id, CaseID: caseID, RunID: runID, AttemptID: attemptID, FindingIDs: []string{}, DocumentIDs: []string{},
		Measure: "补充审查依据", Status: status, Version: 1, CreatedAt: "2026-04-01T00:00:00Z", UpdatedAt: "2026-04-01T00:00:00Z"}
	body, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := st.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO business_remediations
		(id,tenant_id,org_id,case_id,run_id,attempt_id,measure,status,version,reason,created_at,updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$11)`,
		id, user.TenantID, user.OrgID, caseID, runID, attemptID, record.Measure, status, 1, "", record.CreatedAt); err != nil {
		t.Fatalf("seed persisted remediation: %v", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO business_remediation_revisions
		(id,tenant_id,org_id,case_id,remediation_id,version,recorded_at,record_json) VALUES ($1,$2,$3,$4,$1,$5,$6,$7)`,
		id, user.TenantID, user.OrgID, caseID, 1, record.CreatedAt, body); err != nil {
		t.Fatalf("seed persisted remediation history: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}
