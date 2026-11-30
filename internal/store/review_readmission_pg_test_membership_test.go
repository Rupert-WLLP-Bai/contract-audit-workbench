// File metadata (manifest mirror):
// Purpose: Review receipt current membership authorization and immutable command origin organization acceptance tests.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/model"

	"github.com/jackc/pgx/v5"
)

func TestReviewReceiptCurrentMembershipPostgres(t *testing.T) {
	env, ok := newDurableRoleEnvironment(t)
	if !ok {
		t.Skip("isolated PostgreSQL and restricted roles required")
	}
	core, document, execution := env.openRole(t, "core"), env.openRole(t, "document"), env.openRole(t, "execution")
	document.UseOperationAuthority(durableTestOperationAuthority{core: core})
	execution.UseOperationAuthority(durableTestOperationAuthority{core: core})
	execution.UseDocumentPreparer(document)
	execution.UseModels(&frozenOCRModel{})
	profile := accounts.User{ID: "review-recovery-owner", DisplayName: "Review owner", Role: "clerk", TenantID: "directory", OrgID: "directory", Enabled: true, Issuer: "https://review-identity.invalid", Subject: "owner"}
	raw, err := json.Marshal(map[string]any{"users": []accounts.User{profile}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "directory.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := accounts.ConfigureDirectory(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = accounts.ConfigureDirectory("") })
	const principal = "22700000-0000-4000-8000-000000000001"
	const memberA = "22700000-0000-4000-8000-000000000002"
	const memberOtherOrg = "22700000-0000-4000-8000-000000000003"
	const memberOtherTenant = "22700000-0000-4000-8000-000000000004"
	mapping := IdentityCrosswalk{
		Version:    1,
		Tenants:    []IdentityTenantMap{{ID: "review-tenant-a", DisplayName: "Tenant A", Status: "active"}, {ID: "review-tenant-b", DisplayName: "Tenant B", Status: "active"}},
		OrgUnits:   []IdentityOrgUnitMap{{TenantID: "review-tenant-a", ID: "org-a", DisplayName: "Org A", Status: "active"}, {TenantID: "review-tenant-a", ID: "org-b", DisplayName: "Org B", Status: "active"}, {TenantID: "review-tenant-b", ID: "org-c", DisplayName: "Org C", Status: "active"}},
		Principals: []IdentityPrincipalMap{{ID: principal, ActorID: profile.ID, Issuer: profile.Issuer, Subject: profile.Subject, Status: "active"}},
		Memberships: []IdentityMembershipMap{
			{ID: memberA, ActorID: profile.ID, TenantID: "review-tenant-a", OrgUnitID: "org-a", RoleCode: "clerk", Grants: []access.Grant{{Role: "case_owner", Scope: "tenant"}}, Status: "active"},
			{ID: memberOtherOrg, ActorID: profile.ID, TenantID: "review-tenant-a", OrgUnitID: "org-b", RoleCode: "clerk", Grants: []access.Grant{{Role: "case_owner", Scope: "tenant"}}, Status: "active"},
			{ID: memberOtherTenant, ActorID: profile.ID, TenantID: "review-tenant-b", OrgUnitID: "org-c", RoleCode: "clerk", Grants: []access.Grant{{Role: "case_owner", Scope: "tenant"}}, Status: "active"},
		},
	}
	cfg, err := pgx.ParseConfig(env.harness.sel.TestDSN)
	if err != nil {
		t.Fatal(err)
	}
	base := context.Background()
	importMapping := func() {
		t.Helper()
		if _, err := ImportIdentityCrosswalk(base, env.harness.sel.TestDSN, env.harness.schema, cfg.Database, mapping, true); err != nil {
			t.Fatal(err)
		}
	}
	importMapping()
	login := func(member string) (context.Context, accounts.User) {
		t.Helper()
		result, err := core.ResolveVerifiedOIDC(base, profile, "client")
		if err != nil {
			t.Fatal(err)
		}
		if result.PendingToken != "" {
			result, err = core.ConsumePendingMembership(base, result.PendingToken, member, "client")
			if err != nil {
				t.Fatal(err)
			}
		}
		user, _, err := core.AuthenticateSession(base, result.SessionToken)
		if err != nil || user.MembershipID != member {
			t.Fatalf("login membership: %v", err)
		}
		return WithAdmissionSessionToken(base, result.SessionToken), user
	}
	ctxA, actorA := login(memberA)
	caseID, err := core.CreateCase(actorA, "企业成员受理恢复", "procurement_ict")
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct{ role, body string }{{"procurement", "采购要求质保三年。"}, {"draft_contract", "合同约定质保两年。"}} {
		if _, err := document.AddDocument(ctxA, actorA, caseID, item.role, item.role+".txt", "text/plain", []byte(item.body)); err != nil {
			t.Fatal(err)
		}
	}
	original, err := execution.StartReviewAsync(WithReviewIdempotency(ctxA, "member-key"), actorA, caseID)
	if err != nil {
		t.Fatal(err)
	}
	var originalStamp, originalDigest string
	var originalVersion int64
	var originalBody []byte
	if err := env.harness.pool.QueryRow(base, `SELECT command_session,command_version,request_digest,response_json FROM execution_write_receipts WHERE case_id=$1 AND idempotency_key='member-key'`, caseID).Scan(&originalStamp, &originalVersion, &originalDigest, &originalBody); err != nil {
		t.Fatal(err)
	}
	route := "POST /api/cases/" + caseID + "/reviews"
	for _, member := range []string{memberOtherOrg, memberOtherTenant} {
		ctx, foreign := login(member)
		if member == memberOtherOrg {
			seen, err := execution.snapshotAs(foreign)
			if err != nil {
				t.Fatal(err)
			}
			item, ok := seen.caseByID(caseID)
			if !ok || !authorizeCase(item, foreign, access.Review) {
				t.Fatal("other organization did not retain its tenant-wide Review grant")
			}
		}
		tx, err := execution.beginContextTx(commandContext(ctx, foreign), pgx.TxOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if err := setLocalScope(ctx, tx, userScope(foreign)); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `SELECT set_config('app.review_receipt_route',$1,true),set_config('app.review_receipt_key','member-key',true)`, route); err != nil {
			t.Fatal(err)
		}
		var count int
		err = tx.QueryRow(ctx, `SELECT count(*) FROM execution_write_receipts WHERE case_id=$1`, caseID).Scan(&count)
		_ = tx.Rollback(ctx)
		if err != nil || count != 0 {
			t.Fatalf("other membership saw receipt: count=%d err=%v", count, err)
		}
		_, err = execution.StartReviewAsync(WithReviewIdempotency(ctx, "member-key"), foreign, caseID)
		if err == nil {
			t.Fatal("other organization or tenant replayed receipt")
		}
		if member == memberOtherOrg && !isConflictFault(err) {
			t.Fatalf("authorized cross-org collision must be a controlled conflict: %v", err)
		}
		var runs, attempts, jobs, outbox, receipts int
		var stamp, digest string
		var version int64
		var body []byte
		err = env.harness.pool.QueryRow(base, `SELECT command_session,command_version,request_digest,response_json,
			(SELECT count(*) FROM review_runs WHERE case_id=$1),
			(SELECT count(*) FROM review_attempts WHERE run_id IN (SELECT id FROM review_runs WHERE case_id=$1)),
			(SELECT count(*) FROM worker_jobs WHERE case_id=$1),
			(SELECT count(*) FROM outbox_events WHERE case_id=$1),
			(SELECT count(*) FROM execution_write_receipts WHERE case_id=$1)
			FROM execution_write_receipts WHERE case_id=$1 AND idempotency_key='member-key'`, caseID).
			Scan(&stamp, &version, &digest, &body, &runs, &attempts, &jobs, &outbox, &receipts)
		if err != nil || runs != 1 || attempts != 1 || jobs != 1 || outbox != 1 || receipts != 1 || stamp != originalStamp || version != originalVersion || digest != originalDigest || !bytes.Equal(body, originalBody) {
			t.Fatalf("other membership changed receipt or created facts: runs=%d attempts=%d jobs=%d outbox=%d receipts=%d err=%v", runs, attempts, jobs, outbox, receipts, err)
		}
	}
	// A fresh reviewer membership with a current case-review grant may replay.
	mapping.Memberships[0].RoleCode = "reviewer"
	mapping.Memberships[0].Grants = []access.Grant{{Role: "reviewer", Scope: "tenant"}}
	importMapping()
	ctxB, actorB := login(memberA)
	if replay, err := execution.StartReviewAsync(WithReviewIdempotency(ctxB, "member-key"), actorB, caseID); err != nil || replay != original {
		t.Fatalf("current reviewer grant cannot replay: %+v %v", replay, err)
	}
	for _, grant := range []access.Grant{{Role: "viewer", Scope: "tenant"}, {Role: "reviewer", Scope: "tenant", ExpiresAt: time.Now().UTC().Add(-time.Hour)}} {
		mapping.Memberships[0].Grants = []access.Grant{grant}
		importMapping()
		if _, err := execution.StartReviewAsync(WithReviewIdempotency(ctxB, "member-key"), actorB, caseID); err == nil {
			t.Fatal("stale membership replayed")
		}
		ctx, actor := login(memberA)
		if _, err := execution.StartReviewAsync(WithReviewIdempotency(ctx, "member-key"), actor, caseID); err == nil {
			t.Fatalf("revoked or expired grant replayed: %+v", grant)
		}
	}
}

func TestReviewReceiptOriginDiffersFromCaseOrganizationPostgres(t *testing.T) {
	env, ok := newDurableRoleEnvironment(t)
	if !ok {
		t.Skip("isolated PostgreSQL and restricted roles required")
	}
	core, document, execution := env.openRole(t, "core"), env.openRole(t, "document"), env.openRole(t, "execution")
	document.UseOperationAuthority(durableTestOperationAuthority{core: core})
	execution.UseOperationAuthority(durableTestOperationAuthority{core: core})
	execution.UseDocumentPreparer(document)
	execution.UseModels(&frozenOCRModel{})
	profile := accounts.User{ID: "review-cross-org-origin", DisplayName: "Review owner", Role: "clerk", TenantID: "directory", OrgID: "directory", Enabled: true, Issuer: "https://origin-identity.invalid", Subject: "owner"}
	otherProfile := accounts.User{ID: "review-other-actor", DisplayName: "Other reviewer", Role: "clerk", TenantID: "directory", OrgID: "directory", Enabled: true, Issuer: profile.Issuer, Subject: "other"}
	raw, err := json.Marshal(map[string]any{"users": []accounts.User{profile, otherProfile}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "directory.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := accounts.ConfigureDirectory(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = accounts.ConfigureDirectory("") })
	const principal = "33700000-0000-4000-8000-000000000001"
	const memberA = "33700000-0000-4000-8000-000000000002"
	const memberB = "33700000-0000-4000-8000-000000000003"
	const memberOtherTenant = "33700000-0000-4000-8000-000000000004"
	const otherPrincipal = "33700000-0000-4000-8000-000000000005"
	const memberOtherActor = "33700000-0000-4000-8000-000000000006"
	mapping := IdentityCrosswalk{
		Version:    1,
		Tenants:    []IdentityTenantMap{{ID: "origin-tenant", DisplayName: "Origin tenant", Status: "active"}, {ID: "other-tenant", DisplayName: "Other tenant", Status: "active"}},
		OrgUnits:   []IdentityOrgUnitMap{{TenantID: "origin-tenant", ID: "org-a", DisplayName: "Case organization", Status: "active"}, {TenantID: "origin-tenant", ID: "org-b", DisplayName: "Origin organization", Status: "active"}, {TenantID: "other-tenant", ID: "org-c", DisplayName: "Other tenant", Status: "active"}},
		Principals: []IdentityPrincipalMap{{ID: principal, ActorID: profile.ID, Issuer: profile.Issuer, Subject: profile.Subject, Status: "active"}, {ID: otherPrincipal, ActorID: otherProfile.ID, Issuer: otherProfile.Issuer, Subject: otherProfile.Subject, Status: "active"}},
		Memberships: []IdentityMembershipMap{
			{ID: memberA, ActorID: profile.ID, TenantID: "origin-tenant", OrgUnitID: "org-a", RoleCode: "clerk", Grants: []access.Grant{{Role: "case_owner", Scope: "tenant"}}, Status: "active"},
			{ID: memberB, ActorID: profile.ID, TenantID: "origin-tenant", OrgUnitID: "org-b", RoleCode: "clerk", Grants: []access.Grant{{Role: "case_owner", Scope: "tenant"}}, Status: "active"},
			{ID: memberOtherTenant, ActorID: profile.ID, TenantID: "other-tenant", OrgUnitID: "org-c", RoleCode: "clerk", Grants: []access.Grant{{Role: "case_owner", Scope: "tenant"}}, Status: "active"},
			{ID: memberOtherActor, ActorID: otherProfile.ID, TenantID: "origin-tenant", OrgUnitID: "org-a", RoleCode: "clerk", Grants: []access.Grant{{Role: "case_owner", Scope: "tenant"}}, Status: "active"},
		},
	}
	cfg, err := pgx.ParseConfig(env.harness.sel.TestDSN)
	if err != nil {
		t.Fatal(err)
	}
	base := context.Background()
	importMapping := func() {
		t.Helper()
		if _, err := ImportIdentityCrosswalk(base, env.harness.sel.TestDSN, env.harness.schema, cfg.Database, mapping, true); err != nil {
			t.Fatal(err)
		}
	}
	importMapping()
	loginFor := func(person accounts.User, member string) (context.Context, accounts.User, string) {
		t.Helper()
		result, err := core.ResolveVerifiedOIDC(base, person, "client")
		if err != nil {
			t.Fatal(err)
		}
		if result.PendingToken != "" {
			result, err = core.ConsumePendingMembership(base, result.PendingToken, member, "client")
			if err != nil {
				t.Fatal(err)
			}
		}
		user, _, err := core.AuthenticateSession(base, result.SessionToken)
		if err != nil || user.MembershipID != member {
			t.Fatalf("login membership: %v", err)
		}
		return WithAdmissionSessionToken(base, result.SessionToken), user, result.SessionToken
	}
	login := func(member string) (context.Context, accounts.User, string) { return loginFor(profile, member) }
	ctxA, actorA, _ := login(memberA)
	caseID, err := core.CreateCase(actorA, "跨组织原命令回执", "procurement_ict")
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct{ role, body string }{{"procurement", "采购要求质保三年。"}, {"draft_contract", "合同约定质保两年。"}} {
		if _, err := document.AddDocument(ctxA, actorA, caseID, item.role, item.role+".txt", "text/plain", []byte(item.body)); err != nil {
			t.Fatal(err)
		}
	}
	ctxB, actorB, tokenB := login(memberB)
	seen, err := execution.snapshotAs(actorB)
	if err != nil {
		t.Fatal(err)
	}
	item, found := seen.caseByID(caseID)
	if !found || item.OwnerOrgID != "org-a" || actorB.OrgID != "org-b" || !authorizeCase(item, actorB, access.Review) {
		t.Fatal("fixture lacks cross-organization review authority")
	}
	original, err := execution.StartReviewAsync(WithReviewIdempotency(ctxB, "origin-key"), actorB, caseID)
	if err != nil {
		t.Fatalf("authorized origin command: %v", err)
	}
	keyConflict := func(ctx context.Context, actor accounts.User, requestedActor, key string) (bool, error) {
		t.Helper()
		tx, err := execution.beginContextTx(commandContext(ctx, actor), pgx.TxOptions{})
		if err != nil {
			return false, err
		}
		defer tx.Rollback(context.Background())
		if err := setLocalScope(ctx, tx, userScope(actor)); err != nil {
			return false, err
		}
		route := "POST /api/cases/" + caseID + "/reviews"
		if _, err := tx.Exec(ctx, `SELECT set_config('app.review_receipt_route',$1,true),set_config('app.review_receipt_key',$2,true)`, route, key); err != nil {
			return false, err
		}
		var unavailable bool
		err = tx.QueryRow(ctx, `SELECT tenant_review_receipt_key_conflict($1,$2,$3,$4,$5,$6)`, "origin-tenant", "org-a", caseID, requestedActor, route, key).Scan(&unavailable)
		return unavailable, err
	}
	t.Run("same_origin_new_session", func(t *testing.T) {
		ctx, actor, _ := login(memberB)
		if unavailable, err := keyConflict(ctx, actor, profile.ID, "origin-key"); err != nil || unavailable {
			t.Fatalf("same-origin committed row must not become a conflict: %t %v", unavailable, err)
		}
		replay, err := execution.StartReviewAsync(WithReviewIdempotency(ctx, "origin-key"), actor, caseID)
		if err != nil || replay != original {
			t.Fatalf("same origin must replay: original=%+v replay=%+v error=%v", original, replay, err)
		}
		if _, err := execution.StartReviewAsyncScope(WithReviewIdempotency(ctx, "origin-key"), actor, caseID, "", "", ReviewScopeSingleContract); !isConflictFault(err) {
			t.Fatalf("same key with different body must conflict: %v", err)
		}
	})
	t.Run("case_organization_must_not_replay", func(t *testing.T) {
		ctx, actor, _ := login(memberA)
		if unavailable, err := keyConflict(ctx, actor, profile.ID, "origin-key"); err != nil || !unavailable {
			t.Fatalf("other-origin key was not identified as unavailable: %t %v", unavailable, err)
		}
		if unavailable, err := keyConflict(ctx, actor, profile.ID, "unknown-key"); err != nil || unavailable {
			t.Fatalf("another key was reported as unavailable: %t %v", unavailable, err)
		}
		replay, err := execution.StartReviewAsync(WithReviewIdempotency(ctx, "origin-key"), actor, caseID)
		if err == nil {
			t.Fatalf("other organization replayed original acceptance: %+v", replay)
		}
		detail, err := core.GetCase(actorA, caseID)
		if err != nil || len(detail.MaterialSelection.DocumentIDs) < 2 {
			t.Fatalf("cross-org readiness fixture: %v", err)
		}
		if err := document.ConfirmMaterialSelection(ctxA, actorA, caseID, detail.MaterialSelection.Version, detail.MaterialSelection.DocumentIDs[:1]); err != nil {
			t.Fatal(err)
		}
		if _, err := execution.StartReviewAsync(WithReviewIdempotency(ctx, "origin-key"), actor, caseID); !isConflictFault(err) || !strings.Contains(err.Error(), "查看既有审查记录") {
			t.Fatalf("other-origin conflict must precede changed readiness: %v", err)
		}
		if replay, err := execution.StartReviewAsync(WithReviewIdempotency(ctxB, "origin-key"), actorB, caseID); err != nil || replay != original {
			t.Fatalf("origin lost its receipt after readiness changed: %+v %v", replay, err)
		}
	})
	t.Run("other_tenant_and_other_actor_cannot_read_receipt", func(t *testing.T) {
		for _, candidate := range []struct {
			person accounts.User
			member string
		}{{profile, memberOtherTenant}, {otherProfile, memberOtherActor}} {
			ctx, actor, _ := loginFor(candidate.person, candidate.member)
			if unavailable, err := keyConflict(ctx, actor, profile.ID, "origin-key"); err != nil || unavailable {
				t.Fatalf("foreign tenant or actor learned key occupancy: %t %v", unavailable, err)
			}
			if candidate.member == memberOtherActor {
				seen, err := execution.snapshotAs(actor)
				if err != nil {
					t.Fatal(err)
				}
				item, ok := seen.caseByID(caseID)
				if !ok || !authorizeCase(item, actor, access.Review) {
					t.Fatal("other actor lacks its independent case Review grant")
				}
			}
			tx, err := execution.beginContextTx(commandContext(ctx, actor), pgx.TxOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if err := setLocalScope(ctx, tx, userScope(actor)); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, `SELECT set_config('app.review_receipt_route',$1,true),set_config('app.review_receipt_key','origin-key',true)`, "POST /api/cases/"+caseID+"/reviews"); err != nil {
				t.Fatal(err)
			}
			var count int
			err = tx.QueryRow(ctx, `SELECT count(*) FROM execution_write_receipts WHERE case_id=$1 AND idempotency_key='origin-key'`, caseID).Scan(&count)
			_ = tx.Rollback(ctx)
			if err != nil || count != 0 {
				t.Fatalf("foreign tenant or actor saw origin receipt: count=%d err=%v", count, err)
			}
		}
	})
	t.Run("origin_is_immutable_after_switch_and_logout", func(t *testing.T) {
		var caseOrg, originOrg, stamp string
		var version int64
		if err := env.harness.pool.QueryRow(base, `SELECT org_id,command_origin_org,command_session,command_version FROM execution_write_receipts WHERE case_id=$1 AND idempotency_key='origin-key'`, caseID).Scan(&caseOrg, &originOrg, &stamp, &version); err != nil || caseOrg != "org-a" || originOrg != "org-b" || stamp != accounts.SessionTokenDigest(tokenB) || version != 1 {
			t.Fatalf("incorrect frozen origin or session: case_org=%q origin=%q version=%d err=%v", caseOrg, originOrg, version, err)
		}
		// A caller-supplied origin is overwritten from the validated DB session.
		tx, err := execution.beginContextTx(commandContext(ctxB, actorB), pgx.TxOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if err := setLocalScope(ctxB, tx, userScope(actorB)); err != nil {
			t.Fatal(err)
		}
		var derived string
		err = tx.QueryRow(ctxB, `INSERT INTO execution_write_receipts(tenant_id,org_id,actor_id,route,idempotency_key,request_digest,case_id,response_json,command_origin_org)
			VALUES($1,$2,$3,$4,'origin-spoof',repeat('a',64),$5,'{}'::jsonb,'org-a') RETURNING command_origin_org`, actorB.TenantID, caseOrg, actorB.ID, "POST /api/cases/"+caseID+"/reviews", caseID).Scan(&derived)
		_ = tx.Rollback(ctxB)
		if err != nil || derived != "org-b" {
			t.Fatalf("caller-supplied origin was trusted: origin=%q err=%v", derived, err)
		}
		for _, stmt := range []string{`UPDATE execution_write_receipts SET command_origin_org='org-a' WHERE case_id=$1`, `DELETE FROM execution_write_receipts WHERE case_id=$1`} {
			if _, err := env.harness.pool.Exec(base, stmt, caseID); err == nil {
				t.Fatal("append-only receipt origin was rewritten")
			}
		}
		if err := core.SwitchSessionContext(base, tokenB, "1", memberA); err != nil {
			t.Fatal(err)
		}
		switched, _, err := core.AuthenticateSession(base, tokenB)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := execution.StartReviewAsync(WithReviewIdempotency(WithAdmissionSessionToken(base, tokenB), "origin-key"), switched, caseID); !isConflictFault(err) {
			t.Fatalf("switched source session must not replay in org-a: %v", err)
		}
		freshCtx, fresh, _ := login(memberB)
		if replay, err := execution.StartReviewAsync(WithReviewIdempotency(freshCtx, "origin-key"), fresh, caseID); err != nil || replay != original {
			t.Fatalf("same origin could not replay after original session switched: %+v %v", replay, err)
		}
		if err := core.Logout(tokenB); err != nil {
			t.Fatal(err)
		}
		var sessionExists bool
		if err := env.harness.pool.QueryRow(base, `SELECT EXISTS(SELECT 1 FROM sessions WHERE token=$1)`, accounts.SessionTokenDigest(tokenB)).Scan(&sessionExists); err != nil || sessionExists {
			t.Fatalf("original session was not deleted: exists=%t err=%v", sessionExists, err)
		}
		if replay, err := execution.StartReviewAsync(WithReviewIdempotency(freshCtx, "origin-key"), fresh, caseID); err != nil || replay != original {
			t.Fatalf("same origin could not replay after original session logout: %+v %v", replay, err)
		}
		var after string
		if err := env.harness.pool.QueryRow(base, `SELECT command_origin_org FROM execution_write_receipts WHERE case_id=$1 AND idempotency_key='origin-key'`, caseID).Scan(&after); err != nil || after != originOrg {
			t.Fatalf("frozen origin changed: %q %v", after, err)
		}
	})
	t.Run("subtree_authorized_readmission", func(t *testing.T) {
		mapping.Memberships[1].Grants = []access.Grant{{Role: "case_owner", Scope: "org_subtree", ResolvedOrgIDs: []string{"org-a"}}}
		importMapping()
		ctxA, owner, _ := login(memberA)
		caseID, err := core.CreateCase(owner, "跨组织子树授权重新受理", "procurement_ict")
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range []struct{ role, body string }{{"procurement", "采购文件"}, {"draft_contract", "拟签合同"}} {
			if _, err := document.AddDocument(ctxA, owner, caseID, item.role, item.role+".txt", "text/plain", []byte(item.body)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := document.AddDocument(ctxA, owner, caseID, "attachment", "scan.png", "image/png", model.SampleWarrantyPNG); err != nil {
			t.Fatal(err)
		}
		ctxB, actor, token := login(memberB)
		seen, err := execution.snapshotAs(actor)
		if err != nil {
			t.Fatal(err)
		}
		item, ok := seen.caseByID(caseID)
		if !ok || !authorizeCase(item, actor, access.Review) {
			t.Fatal("org subtree did not grant Review on case organization")
		}
		first, err := execution.StartReviewAsync(ctxB, actor, caseID)
		if err != nil {
			t.Fatal(err)
		}
		if err := execution.CancelReview(ctxB, actor, caseID, first.RunID); err != nil {
			t.Fatal(err)
		}
		otherExecution := env.openRole(t, "execution")
		otherExecution.UseOperationAuthority(durableTestOperationAuthority{core: core})
		otherExecution.UseDocumentPreparer(document)
		otherExecution.UseModels(&frozenOCRModel{})
		initialCtx, initialActor, initialToken := login(memberB)
		var initial [2]JobAcceptance
		var initialErrs [2]error
		var initialGroup sync.WaitGroup
		for i, call := range []struct {
			st   *Store
			ctx  context.Context
			user accounts.User
		}{{execution, ctxB, actor}, {otherExecution, initialCtx, initialActor}} {
			initialGroup.Add(1)
			go func(i int, call struct {
				st   *Store
				ctx  context.Context
				user accounts.User
			}) {
				defer initialGroup.Done()
				initial[i], initialErrs[i] = call.st.StartReviewAsync(readmissionContext(call.ctx, "subtree-origin", first), call.user, caseID)
			}(i, call)
		}
		initialGroup.Wait()
		if initialErrs[0] != nil || initialErrs[1] != nil || initial[0] != initial[1] {
			t.Fatalf("cross-organization concurrent first admission: values=%+v errors=%v", initial, initialErrs)
		}
		accepted := initial[0]
		var winningStamp string
		if err := env.harness.pool.QueryRow(base, `SELECT command_session FROM execution_write_receipts WHERE case_id=$1 AND idempotency_key='subtree-origin'`, caseID).Scan(&winningStamp); err != nil {
			t.Fatal(err)
		}
		if winningStamp == accounts.SessionTokenDigest(initialToken) {
			token = initialToken
		} else if winningStamp != accounts.SessionTokenDigest(token) {
			t.Fatal("receipt was not stamped with an admitting session")
		}
		freshCtx, fresh, _ := login(memberB)
		otherCtx, other, _ := login(memberB)
		var values [2]JobAcceptance
		var errs [2]error
		var group sync.WaitGroup
		for i, call := range []struct {
			ctx  context.Context
			user accounts.User
		}{{freshCtx, fresh}, {otherCtx, other}} {
			group.Add(1)
			go func(i int, call struct {
				ctx  context.Context
				user accounts.User
			}) {
				defer group.Done()
				values[i], errs[i] = execution.StartReviewAsync(readmissionContext(call.ctx, "subtree-origin", first), call.user, caseID)
			}(i, call)
		}
		group.Wait()
		if errs[0] != nil || errs[1] != nil || values[0] != accepted || values[1] != accepted {
			t.Fatalf("cross-session subtree replays: values=%+v errs=%v", values, errs)
		}
		if _, err := execution.StartReviewAsync(WithReviewIdempotency(freshCtx, "subtree-origin"), fresh, caseID); !isConflictFault(err) {
			t.Fatalf("changed request must conflict: %v", err)
		}
		if _, err := execution.StartReviewAsync(readmissionContext(freshCtx, "other-new-intent", first), fresh, caseID); !isConflictFault(err) {
			t.Fatalf("different key must revalidate the target: %v", err)
		}
		caseCtx, caseActor, _ := login(memberA)
		if _, err := execution.StartReviewAsync(readmissionContext(caseCtx, "subtree-origin", first), caseActor, caseID); !isConflictFault(err) {
			t.Fatalf("case organization must not replay subtree command: %v", err)
		}
		if err := core.SwitchSessionContext(base, token, "1", memberA); err != nil {
			t.Fatal(err)
		}
		if err := core.Logout(token); err != nil {
			t.Fatal(err)
		}
		var sessionExists bool
		if err := env.harness.pool.QueryRow(base, `SELECT EXISTS(SELECT 1 FROM sessions WHERE token=$1)`, accounts.SessionTokenDigest(token)).Scan(&sessionExists); err != nil || sessionExists {
			t.Fatalf("original readmission session was not deleted: exists=%t err=%v", sessionExists, err)
		}
		if replay, err := execution.StartReviewAsync(readmissionContext(freshCtx, "subtree-origin", first), fresh, caseID); err != nil || replay != accepted {
			t.Fatalf("subtree origin lost after original session switch and logout: %+v %v", replay, err)
		}
		var caseOrg, originOrg string
		var runs, attempts, jobs, outbox, receipts int
		err = env.harness.pool.QueryRow(base, `SELECT org_id,command_origin_org,
			(SELECT count(*) FROM review_runs WHERE case_id=$1),
			(SELECT count(*) FROM review_attempts WHERE run_id IN (SELECT id FROM review_runs WHERE case_id=$1)),
			(SELECT count(*) FROM worker_jobs WHERE case_id=$1),
			(SELECT count(*) FROM outbox_events WHERE case_id=$1),
			(SELECT count(*) FROM execution_write_receipts WHERE case_id=$1)
			FROM execution_write_receipts WHERE case_id=$1 AND idempotency_key='subtree-origin'`, caseID).Scan(&caseOrg, &originOrg, &runs, &attempts, &jobs, &outbox, &receipts)
		if err != nil || caseOrg != "org-a" || originOrg != "org-b" || runs != 2 || attempts != 2 || jobs != 2 || outbox != 2 || receipts != 1 {
			t.Fatalf("subtree facts: case_org=%q origin=%q runs=%d attempts=%d jobs=%d outbox=%d receipts=%d err=%v", caseOrg, originOrg, runs, attempts, jobs, outbox, receipts, err)
		}
		state, err := execution.snapshotScoped(freshCtx, userScope(fresh))
		if err != nil {
			t.Fatal(err)
		}
		old, ok := state.attemptByID(first.AttemptID)
		if !ok || old.State != "cancelled" || old.ErrorCode == nil || *old.ErrorCode != "cancelled_by_user" {
			t.Fatalf("cancelled history changed: %+v", old)
		}
	})
}
