//go:build browser && live

// File metadata (manifest mirror):
// Purpose: Runs the real authenticated OIDC ledger browser profile against isolated PostgreSQL roles and a loopback identity issuer.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package e2e_test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/config"
	"contractaudit/internal/httpapi"
	"contractaudit/internal/identity"
	"contractaudit/internal/store"
	"contractaudit/internal/testsupport/oidcfixture"
	"github.com/jackc/pgx/v5"
)

// TestBrowserCoreLedgerOIDC uses an isolated identity directory and a loopback
// issuer; contracts and approvals still traverse the real HTTP and database paths.
func TestBrowserCoreLedgerOIDC(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CAW_APPROVAL_CREDENTIAL_KEY", base64.StdEncoding.EncodeToString(key))
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("TEST_DATABASE_URL required")
	}
	st, err := store.OpenTest(t.TempDir(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	roleNames := []string{}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("close schema: %v", err)
		}
		conn, err := pgx.Connect(context.Background(), dsn)
		if err != nil {
			t.Errorf("connect for role cleanup: %v", err)
			return
		}
		defer conn.Close(context.Background())
		for _, role := range roleNames {
			if _, err := conn.Exec(context.Background(), "DROP ROLE IF EXISTS "+pgx.Identifier{role}.Sanitize()); err != nil {
				t.Errorf("drop test role: %v", err)
			}
		}
	})
	t.Setenv("DATABASE_SCHEMA", st.SchemaName())
	t.Setenv("MIGRATOR_DATABASE_URL", dsn)
	roleDSNs := map[string]string{}
	for _, service := range []string{"core", "document", "execution", "model", "tool"} {
		secret := make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			t.Fatal(err)
		}
		role := "it_" + service + "_" + hex.EncodeToString(secret[:8])
		parsed, err := url.Parse(dsn)
		if err != nil {
			t.Fatal(err)
		}
		parsed.User = url.UserPassword(role, hex.EncodeToString(secret))
		roleDSNs[service] = parsed.String()
		roleNames = append(roleNames, role)
		t.Setenv(strings.ToUpper(service)+"_DATABASE_URL", parsed.String())
	}
	if err := store.MigrateServiceRoles(context.Background()); err != nil {
		t.Fatal(err)
	}
	openRole := func(service string) *store.Store {
		selection, err := config.Select(config.Environ{AppEnv: config.ModeTest, TestDatabaseURL: roleDSNs[service]})
		if err != nil {
			t.Fatal(err)
		}
		roleStore, err := store.OpenApplicationSelection(t.TempDir(), selection)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = roleStore.Close() })
		if err := roleStore.UseServiceOwner(service); err != nil {
			t.Fatal(err)
		}
		if err := roleStore.ValidateServiceDatabaseRole(context.Background(), service); err != nil {
			t.Fatal(err)
		}
		return roleStore
	}
	pgcfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	clientPort, adminPort := freePort(t), freePort(t)
	web, adminWeb := "http://127.0.0.1:"+clientPort, "http://127.0.0.1:"+adminPort
	issuer := oidcfixture.New(t, oidcfixture.Config{ClientRedirectURL: web + "/api/auth/oidc/callback", AdminRedirectURL: adminWeb + "/api/auth/oidc/callback"})
	type actor struct{ id, subject, role, grant, principal, membership string }
	actors := []actor{
		{"ledger-initiator", "initiator-subject", "clerk", "case_owner", "30000000-0000-4000-8000-000000000001", "40000000-0000-4000-8000-000000000001"},
		{"ledger-admin", "admin-subject", "admin", "case_owner", "30000000-0000-4000-8000-000000000002", "40000000-0000-4000-8000-000000000002"},
		{"ledger-reviewer", "client-subject", "reviewer", "reviewer", "30000000-0000-4000-8000-000000000003", "40000000-0000-4000-8000-000000000003"},
	}
	users := []accounts.User{}
	crosswalk := store.IdentityCrosswalk{Version: 1, Tenants: []store.IdentityTenantMap{{ID: "local-demo", DisplayName: "合成租户", Status: "active"}}, OrgUnits: []store.IdentityOrgUnitMap{{TenantID: "local-demo", ID: "demo-org", DisplayName: "合成组织", Status: "active"}}}
	for _, a := range actors {
		users = append(users, accounts.User{ID: a.id, DisplayName: a.id, Role: a.role, TenantID: "local-demo", OrgID: "demo-org", Enabled: true, Issuer: issuer.URL(), Subject: a.subject, Grants: []access.Grant{{Role: a.grant, Scope: "tenant"}}})
		crosswalk.Principals = append(crosswalk.Principals, store.IdentityPrincipalMap{ID: a.principal, ActorID: a.id, Issuer: issuer.URL(), Subject: a.subject, Status: "active"})
		crosswalk.Memberships = append(crosswalk.Memberships, store.IdentityMembershipMap{ID: a.membership, ActorID: a.id, TenantID: "local-demo", OrgUnitID: "demo-org", RoleCode: a.role, Grants: []access.Grant{{Role: a.grant, Scope: "tenant"}}, Status: "active"})
	}
	raw, err := json.Marshal(struct {
		Users []accounts.User `json:"users"`
	}{users})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "directory.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := accounts.ConfigureDirectory(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = accounts.ConfigureDirectory("") })
	if _, err := store.ImportIdentityCrosswalk(context.Background(), dsn, st.SchemaName(), pgcfg.Database, crosswalk, true); err != nil {
		t.Fatal(err)
	}
	manager, err := identity.NewManager(identity.Config{Issuer: issuer.URL(), ClientID: "oidc-client-id", ClientSecret: "oidc-client-secret", AdminClientID: "oidc-admin-client-id", AdminClientSecret: "oidc-admin-client-secret", RedirectURL: web + "/api/auth/oidc/callback", AdminRedirectURL: adminWeb + "/api/auth/oidc/callback", StateEncryptionKey: []byte(strings.Repeat("x", 32)), HTTPClient: issuer.HTTPClient()}, accounts.BySubject, st)
	if err != nil {
		t.Fatal(err)
	}
	core := openRole("core")
	execution := openRole("execution")
	options := httpapi.Options{OIDC: manager, Durable: true, CORSOrigins: []string{web, adminWeb}}
	standardHandler, reminderHandler := httpapi.Handler(st, options), httpapi.Handler(core, options)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/reminders" || strings.Contains(r.URL.Path, "/reminders") {
			reminderHandler.ServeHTTP(w, r)
			return
		}
		standardHandler.ServeHTTP(w, r)
	}))
	t.Cleanup(api.Close)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			claim, err := execution.ClaimNextJob(ctx, "ledger-reminder-worker", time.Minute)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				if ctx.Err() == nil {
					t.Errorf("claim reminder: %v", err)
				}
				return
			}
			if claim.Kind != "fulfillment_reminder" {
				t.Errorf("unexpected job kind: %s", claim.Kind)
				return
			}
			wire := store.ReminderClaim{TenantID: claim.TenantID, OrgID: claim.OrgID, JobID: claim.JobID, WorkerID: claim.WorkerID, Generation: claim.Generation}
			if err := core.DeliverReminderClaim(ctx, wire); err != nil {
				if ctx.Err() == nil {
					t.Errorf("deliver reminder: %v", err)
				}
				return
			}
		}
	}()
	t.Cleanup(func() { cancel(); <-done })
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Clean(filepath.Join("..", "web"))
	for _, site := range []struct{ mode, port string }{{"client", clientPort}, {"admin", adminPort}} {
		vite := exec.Command(bun, "run", "dev", "--", "--mode", site.mode, "--port", site.port, "--strictPort", "--host", "127.0.0.1")
		vite.Dir = root
		vite.Env = append(os.Environ(), "VITE_DEV_API_PROXY="+api.URL)
		vite.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		if err := vite.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { stopGroup(vite) })
		entry := "/"
		if site.mode == "admin" {
			entry = "/admin/admin.html"
		}
		waitHTTP(t, "http://127.0.0.1:"+site.port+entry)
	}
	issuer.SetNextClaims("initiator-subject", "")
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("E2E_REPORT_PROFILE", "oidc")
	if os.Getenv("E2E_RUN_ID") == "" {
		t.Setenv("E2E_RUN_ID", "oidc-"+time.Now().Format("20060102T150405.000000000"))
	}
	started := time.Now()
	command := exec.Command(node, "node_modules/playwright/cli.js", "test", "--config", "playwright.functional.config.ts", "--grep", "@core-approval-oidc")
	command.Dir = root
	command.Env = append(os.Environ(), "E2E_WEB="+web, "E2E_ADMIN="+adminWeb+"/admin/admin.html", "E2E_API="+api.URL, "E2E_FUNCTIONAL_GREP=@core-approval-oidc")
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	if err := command.Run(); err != nil {
		t.Fatal(err)
	}
	reportPath := functionalReportPath()
	info, err := os.Stat(reportPath)
	if err != nil || info.ModTime().Before(started) {
		t.Fatal("Playwright did not produce a current OIDC feature report")
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Status   string            `json:"suite_status"`
		Features []json.RawMessage `json:"features"`
		Counts   map[string]int    `json:"counts"`
	}
	if err := json.Unmarshal(data, &report); err != nil || report.Status != "passed" || len(report.Features) == 0 || report.Counts["PASS"] != len(report.Features) {
		t.Fatal("OIDC feature outcomes are empty, failed, or unexecuted")
	}
}
