// File metadata (manifest mirror):
// Purpose: Tests protocol-boundary worker claims: invalid headers, strict claim types, scope mismatches, authority rechecks, and replayed request budgets.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package toolgateway

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"contractaudit/internal/accounts"
	"contractaudit/internal/store"
	"contractaudit/internal/toolcontract"
)

func TestProtocolBoundaryRejectsInvalidWorkerHeadersBeforeReadingEvidence(t *testing.T) {
	for _, test := range []struct {
		name    string
		mutate  func(*http.Request)
		options Options
	}{
		{"duplicate claim headers", func(r *http.Request) { r.Header.Add("X-Contract-Job-Context", "{}") }, Options{WorkerCredential: toolGatewayTestCredential}},
		{"empty claim header", func(r *http.Request) { r.Header.Set("X-Contract-Job-Context", "") }, Options{WorkerCredential: toolGatewayTestCredential}},
		{"claim cannot list tools", func(r *http.Request) {
			other := protocolRequest(t, "tools/list", nil)
			r.Body = other.Body
			r.Header.Set("Mcp-Method", "tools/list")
			r.Header.Del("Mcp-Name")
		}, Options{WorkerCredential: toolGatewayTestCredential}},
		{"missing service credential", func(r *http.Request) { r.Header.Del("X-Contract-Service-Key") }, Options{WorkerCredential: toolGatewayTestCredential}},
		{"duplicate service credential", func(r *http.Request) { r.Header.Add("X-Contract-Service-Key", toolGatewayTestCredential) }, Options{WorkerCredential: toolGatewayTestCredential}},
		{"incorrect service credential", func(r *http.Request) { r.Header.Set("X-Contract-Service-Key", "private-wrong-service-key") }, Options{WorkerCredential: toolGatewayTestCredential}},
		{"unconfigured worker support", func(r *http.Request) {}, Options{}},
		{"short configured service credential", func(r *http.Request) { r.Header.Set("X-Contract-Service-Key", "short") }, Options{WorkerCredential: "short"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := &protocolBoundaryResolver{gatewayFakeStore: testBackend(t)}
			request := protocolWorkerRequest(t, backend.gatewayFakeStore, nil)
			test.mutate(request)
			response := httptest.NewRecorder()
			NewHandler(backend, test.options).ServeHTTP(response, request)
			protocolFailure(t, response, 401, codeUnauthenticated, "unauthenticated")
			if backend.userCalls != 0 || backend.resolveCalls != 0 || backend.workspaceCalls != 0 {
				t.Fatal("an invalid worker header fell back to a browser session or reached evidence")
			}
			if strings.Contains(response.Body.String(), toolGatewayTestCredential) {
				t.Fatal("worker refusal exposed its service credential")
			}
		})
	}
}

func TestProtocolBoundaryRejectsStrictWorkerClaimTypesAndScopeMismatch(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"unknown claim field", func(c map[string]any) { c["role"] = "admin" }},
		{"missing tenant", func(c map[string]any) { delete(c, "tenant_id") }},
		{"blank organization", func(c map[string]any) { c["org_id"] = " " }},
		{"missing job", func(c map[string]any) { delete(c, "job_id") }},
		{"blank worker", func(c map[string]any) { c["worker_id"] = "\t" }},
		{"null generation", func(c map[string]any) { c["generation"] = nil }},
		{"negative generation", func(c map[string]any) { c["generation"] = -1 }},
		{"string generation", func(c map[string]any) { c["generation"] = "1" }},
		{"missing attempt", func(c map[string]any) { delete(c, "attempt_id") }},
		{"claim attempt mismatch", func(c map[string]any) { c["attempt_id"] = "another-attempt" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := &protocolBoundaryResolver{gatewayFakeStore: testBackend(t)}
			request := protocolWorkerRequest(t, backend.gatewayFakeStore, test.mutate)
			response := httptest.NewRecorder()
			NewHandler(backend, Options{WorkerCredential: toolGatewayTestCredential}).ServeHTTP(response, request)
			protocolFailure(t, response, 400, codeInvalidParams, "")
			if backend.resolveCalls != 0 || backend.reserveCalls != 0 {
				t.Fatal("invalid worker claim was treated as database authority")
			}
		})
	}
	for _, raw := range []string{"{} {}", "null", strings.Repeat(" ", (4<<10)+1)} {
		t.Run(fmt.Sprintf("invalid raw claim length %d", len(raw)), func(t *testing.T) {
			backend := &protocolBoundaryResolver{gatewayFakeStore: testBackend(t)}
			request := protocolWorkerRequest(t, backend.gatewayFakeStore, nil)
			request.Header.Set("X-Contract-Job-Context", raw)
			response := httptest.NewRecorder()
			NewHandler(backend, Options{WorkerCredential: toolGatewayTestCredential}).ServeHTTP(response, request)
			protocolFailure(t, response, 400, codeInvalidParams, "")
			if backend.resolveCalls != 0 {
				t.Fatal("malformed or oversized claim reached authority resolution")
			}
		})
	}
	t.Run("backend without resolver", func(t *testing.T) {
		backend := testBackend(t)
		request := protocolWorkerRequest(t, backend, nil)
		response := httptest.NewRecorder()
		NewHandler(backend, Options{WorkerCredential: toolGatewayTestCredential}).ServeHTTP(response, request)
		protocolFailure(t, response, 501, codeMethodNotFound, "")
		if backend.workspaceCalls != 0 || backend.userCalls != 0 {
			t.Fatal("unsupported job-scoped backend fell back to session authority")
		}
	})
}

func TestProtocolBoundaryRechecksWorkerAuthorityBeforeDeliveringEvidence(t *testing.T) {
	for _, test := range []struct {
		name   string
		failAt int
		err    error
		status int
		code   int
	}{
		{"claim already stale", 1, toolcontract.ErrScopeUnavailable, 409, codeInvalidRequest},
		{"claim revoked after read", 2, toolcontract.ErrScopeUnavailable, 409, codeInvalidRequest},
		{"authority storage fails after read", 2, errors.New("private-worker-store-failure"), 500, codeInternalError},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := &protocolBoundaryResolver{gatewayFakeStore: testBackend(t)}
			backend.resolve = func(call int, in toolcontract.InvocationContext) (toolcontract.Authority, error) {
				if in.TenantID != backend.user.TenantID || in.OrgID != backend.user.OrgID || in.JobID != "job-1" ||
					in.WorkerID != "worker-1" || in.Generation != 1 || in.CaseID != "case-1" || in.RunID != "run-1" || in.AttemptID != "attempt-1" {
					t.Error("worker authority resolution did not bind all claim and request identities")
				}
				if call == test.failAt {
					return toolcontract.Authority{}, test.err
				}
				return toolcontract.Authority{User: backend.user}, nil
			}
			request := protocolWorkerRequest(t, backend.gatewayFakeStore, nil)
			response := httptest.NewRecorder()
			NewHandler(backend, Options{WorkerCredential: toolGatewayTestCredential}).ServeHTTP(response, request)
			protocolFailure(t, response, test.status, test.code, "")
			if backend.resolveCalls != test.failAt || backend.userCalls != 0 || strings.Contains(response.Body.String(), "最低保障带宽") || strings.Contains(response.Body.String(), "job-1") {
				t.Fatal("worker authority was not rechecked or the refusal disclosed evidence or job identity")
			}
			if test.failAt == 1 && backend.reserveCalls != 0 {
				t.Fatal("an already stale claim consumed tool budget")
			}
		})
	}
}

func TestProtocolBoundaryReplayedHTTPRequestsConsumeSharedBudgetAndHonorSessionRevocation(t *testing.T) {
	if strings.TrimSpace(os.Getenv("TEST_DATABASE_URL")) == "" {
		t.Skip("TEST_DATABASE_URL is required for isolated PostgreSQL replay and budget checks")
	}
	st, err := store.OpenTest(t.TempDir(), "")
	if err != nil {
		t.Fatalf("open isolated protocol boundary schema: %v", err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("close isolated protocol boundary schema: %v", err)
		}
	})
	user, found := accounts.ByID("demo-admin")
	if !found {
		t.Fatal("demo admin is unavailable")
	}
	st.UseModels(gatewayConsumerModels{})
	seedGatewayGovernance(t, st, user)
	fixture := createGatewayClaimFixture(t, st, user, "protocol-budget-worker")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := st.RunClaimedJob(ctx, fixture.claim); err != nil {
		t.Fatalf("freeze review attempt for HTTP replay: %v", err)
	}
	token, err := st.EstablishSession(user, "client")
	if err != nil {
		t.Fatalf("establish client session: %v", err)
	}
	requestForAttempt := func() *http.Request {
		request := protocolRequest(t, "tools/call", func(b map[string]any) {
			args := b["params"].(map[string]any)["arguments"].(map[string]any)
			args["case_id"], args["run_id"], args["attempt_id"] = fixture.caseID, fixture.acceptance.RunID, fixture.acceptance.AttemptID
		})
		request.Header.Del("Cookie")
		request.AddCookie(&http.Cookie{Name: "session", Value: token})
		return request
	}
	replayed := requestForAttempt()
	replayBody, err := io.ReadAll(replayed.Body)
	if err != nil {
		t.Fatal(err)
	}
	handlers := []http.Handler{NewHandler(st, Options{}), NewHandler(st, Options{})}
	var firstResponse string
	for index := 0; index <= 32; index++ {
		request := requestForAttempt()
		if index < 2 {
			request.Body = io.NopCloser(strings.NewReader(string(replayBody)))
		}
		response := httptest.NewRecorder()
		handlers[index%len(handlers)].ServeHTTP(response, request)
		if index == 32 {
			protocolFailure(t, response, 429, codeInternalError, "tool_quota_exceeded")
			if response.Body.Len() > 1024 {
				t.Fatal("budget refusal exposed an unbounded response")
			}
			continue
		}
		evidence := protocolEvidence(t, response)
		if evidence.CaseID != fixture.caseID || evidence.RunID != fixture.acceptance.RunID || evidence.AttemptID != fixture.acceptance.AttemptID ||
			evidence.Status != "found" || len(evidence.Facts) != 1 || evidence.Facts[0].Value != "100" {
			t.Fatalf("replayed request escaped its frozen attempt: %+v", evidence)
		}
		if index == 0 {
			firstResponse = response.Body.String()
		} else if index == 1 && response.Body.String() != firstResponse {
			t.Fatal("identical replay through a second handler changed the frozen evidence")
		}
	}
	if err := st.Logout(token); err != nil {
		t.Fatalf("revoke client session: %v", err)
	}
	request := protocolRequest(t, "server/discover", nil)
	request.Header.Del("Cookie")
	request.AddCookie(&http.Cookie{Name: "session", Value: token})
	response := httptest.NewRecorder()
	handlers[0].ServeHTTP(response, request)
	protocolFailure(t, response, 401, codeUnauthenticated, "unauthenticated")
	if strings.Contains(response.Body.String(), token) {
		t.Fatal("session revocation response exposed the actual session token")
	}
}
