// File metadata (manifest mirror):
// Purpose: Exercises the `toolgateway` package behavior through TestMCPProfileRejectsMirroredMethodAndToolMismatchBeforeAuthentication, TestMCPProfileRejectsLegacySessionAndVersionBoundaries, TestGatewayRejectsInvalidSessionWithoutLeakingDetails, TestGatewayRejectsAdminAudienceSessions, TestOriginAllowlistAndBearerAuthentication; these checks pin observable state, error handling, or wire/database compatibility for this module. Test cases include protocol header mismatch, unsupported profile, initialize is not implemented, session header is rejected.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-28
// Revision: r2
// Copyright: See LICENSE
// End file metadata.

package toolgateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
	"contractaudit/internal/toolcontract"
	toolwire "contractaudit/internal/toolcontract/wire"
)

type gatewayFakeStore struct {
	user             accounts.User
	sessionAudience  string
	workspace        toolcontract.FrozenWorkspace
	workspaceErr     error
	userCalls        int
	workspaceCalls   int
	reserveCalls     int
	finishCalls      int
	reserveRequest   toolcontract.CallRequest
	finishStatus     string
	finishOutputSize int64
	cancelRequest    context.CancelFunc
}

func (f *gatewayFakeStore) AuthenticateSession(_ context.Context, token string) (accounts.User, string, error) {
	f.userCalls++
	if token != "session-token" {
		return accounts.User{}, "", fault.Unauthenticated("invalid token")
	}
	if f.sessionAudience == "" {
		return f.user, "client", nil
	}
	return f.user, f.sessionAudience, nil
}

func (f *gatewayFakeStore) ReadToolEvidence(_ accounts.User, _, _, _ string) (toolcontract.FrozenWorkspace, error) {
	f.workspaceCalls++
	if f.workspaceErr != nil {
		return toolcontract.FrozenWorkspace{}, f.workspaceErr
	}
	return f.workspace, nil
}

func (f *gatewayFakeStore) ReserveToolCall(_ context.Context, _ accounts.User, in toolcontract.CallRequest) (string, error) {
	f.reserveCalls++
	f.reserveRequest = in
	if f.cancelRequest != nil {
		f.cancelRequest()
	}
	return "call-1", nil
}

func (f *gatewayFakeStore) FinishToolCall(_ context.Context, _ accounts.User, _ string, status string, outputBytes int64) error {
	f.finishCalls++
	f.finishStatus = status
	f.finishOutputSize = outputBytes
	return nil
}

func TestMCPProfileRejectsMirroredMethodAndToolMismatchBeforeAuthentication(t *testing.T) {
	for _, test := range []struct {
		name       string
		method     string
		headMethod string
		tool       string
		headTool   string
	}{
		{name: "method", method: "tools/list", headMethod: "tools/call"},
		{name: "tool", method: "tools/call", headMethod: "tools/call", tool: toolwire.FrozenEvidenceToolName, headTool: "other_tool"},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := testBackend(t)
			request := mcpRequest(test.method, test.tool, map[string]any{}, time.Now().Add(30*time.Second))
			request.Header.Set("Mcp-Method", test.headMethod)
			if test.headTool != "" {
				request.Header.Set("Mcp-Name", test.headTool)
			}
			recorder := httptest.NewRecorder()
			NewHandler(backend, Options{}).ServeHTTP(recorder, request)
			if recorder.Code != http.StatusBadRequest || backend.userCalls != 0 || backend.workspaceCalls != 0 || backend.reserveCalls != 0 {
				t.Fatalf("mismatch executed or was not rejected: status=%d user=%d workspace=%d reserve=%d", recorder.Code, backend.userCalls, backend.workspaceCalls, backend.reserveCalls)
			}
			if got := rpcErrorCode(t, recorder); got != codeHeaderMismatch {
				t.Fatalf("error code = %d, want %d", got, codeHeaderMismatch)
			}
		})
	}
}

func TestMCPProfileRejectsLegacySessionAndVersionBoundaries(t *testing.T) {
	t.Run("protocol header mismatch", func(t *testing.T) {
		backend := testBackend(t)
		request := mcpRequest("tools/list", "", nil, time.Now().Add(30*time.Second))
		request.Header.Set("MCP-Protocol-Version", "2025-11-25")
		recorder := httptest.NewRecorder()
		NewHandler(backend, Options{}).ServeHTTP(recorder, request)
		if recorder.Code != http.StatusBadRequest || rpcErrorCode(t, recorder) != codeHeaderMismatch || backend.userCalls != 0 {
			t.Fatalf("protocol header mismatch status=%d user_calls=%d body=%s", recorder.Code, backend.userCalls, recorder.Body.String())
		}
	})

	t.Run("unsupported profile", func(t *testing.T) {
		backend := testBackend(t)
		meta := testMeta()
		meta["io.modelcontextprotocol/protocolVersion"] = "2025-11-25"
		body, err := json.Marshal(map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "tools/list",
			"params": map[string]any{"_meta": meta},
		})
		if err != nil {
			t.Fatal(err)
		}
		request := mcpRequest("tools/list", "", nil, time.Now().Add(30*time.Second))
		request.Body = io.NopCloser(strings.NewReader(string(body)))
		request.Header.Set("MCP-Protocol-Version", "2025-11-25")
		recorder := httptest.NewRecorder()
		NewHandler(backend, Options{}).ServeHTTP(recorder, request)
		if recorder.Code != http.StatusBadRequest || rpcErrorCode(t, recorder) != codeUnsupportedProtocol || backend.userCalls != 0 {
			t.Fatalf("unsupported version status=%d user_calls=%d body=%s", recorder.Code, backend.userCalls, recorder.Body.String())
		}
	})

	t.Run("initialize is not implemented", func(t *testing.T) {
		backend := testBackend(t)
		request := mcpRequest("initialize", "", nil, time.Now().Add(30*time.Second))
		recorder := httptest.NewRecorder()
		NewHandler(backend, Options{}).ServeHTTP(recorder, request)
		if recorder.Code != http.StatusNotFound || rpcErrorCode(t, recorder) != codeMethodNotFound || backend.userCalls != 0 {
			t.Fatalf("initialize was served: status=%d user_calls=%d", recorder.Code, backend.userCalls)
		}
	})

	t.Run("session header is rejected", func(t *testing.T) {
		backend := testBackend(t)
		request := mcpRequest("tools/list", "", nil, time.Now().Add(30*time.Second))
		request.Header.Set("MCP-Session-Id", "unexpected-session")
		recorder := httptest.NewRecorder()
		NewHandler(backend, Options{}).ServeHTTP(recorder, request)
		if recorder.Code != http.StatusBadRequest || backend.userCalls != 0 {
			t.Fatalf("session header was accepted: status=%d user_calls=%d", recorder.Code, backend.userCalls)
		}
	})
}

func TestGatewayRejectsInvalidSessionWithoutLeakingDetails(t *testing.T) {
	backend := testBackend(t)
	request := mcpRequest("tools/list", "", nil, time.Now().Add(30*time.Second))
	request.Header.Set("Cookie", "session=invalid-token")
	recorder := httptest.NewRecorder()
	NewHandler(backend, Options{}).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized || rpcErrorCode(t, recorder) != codeUnauthenticated || backend.userCalls != 1 {
		t.Fatalf("invalid session status=%d user_calls=%d body=%s", recorder.Code, backend.userCalls, recorder.Body.String())
	}
	if strings.Contains(recorder.Body.String(), "invalid token") {
		t.Fatalf("authentication details leaked: %s", recorder.Body.String())
	}
}

func TestGatewayRejectsAdminAudienceSessions(t *testing.T) {
	backend := testBackend(t)
	backend.sessionAudience = "admin"
	request := mcpRequest("tools/list", "", nil, time.Now().Add(30*time.Second))
	recorder := httptest.NewRecorder()
	NewHandler(backend, Options{}).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized || rpcErrorCode(t, recorder) != codeUnauthenticated || backend.workspaceCalls != 0 || backend.reserveCalls != 0 {
		t.Fatalf("admin audience was accepted: status=%d workspace=%d reserve=%d", recorder.Code, backend.workspaceCalls, backend.reserveCalls)
	}
}

func TestOriginAllowlistAndBearerAuthentication(t *testing.T) {
	t.Run("unlisted origin", func(t *testing.T) {
		backend := testBackend(t)
		request := mcpRequest("tools/list", "", nil, time.Now().Add(30*time.Second))
		request.Header.Set("Origin", "https://portal.attacker.example")
		recorder := httptest.NewRecorder()
		NewHandler(backend, Options{}).ServeHTTP(recorder, request)
		if recorder.Code != http.StatusForbidden || backend.userCalls != 0 {
			t.Fatalf("unlisted origin status=%d user_calls=%d", recorder.Code, backend.userCalls)
		}
	})

	t.Run("allowlisted origin and bearer token", func(t *testing.T) {
		backend := testBackend(t)
		request := mcpRequest("tools/list", "", nil, time.Now().Add(30*time.Second))
		request.Header.Set("Origin", "https://portal.example")
		request.Header.Del("Cookie")
		request.Header.Set("Authorization", "Bearer session-token")
		recorder := httptest.NewRecorder()
		NewHandler(backend, Options{AllowedOrigins: []string{"https://portal.example"}}).ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK || backend.userCalls != 1 {
			t.Fatalf("allowlisted bearer request status=%d user_calls=%d body=%s", recorder.Code, backend.userCalls, recorder.Body.String())
		}
	})
	t.Run("preflight permits only MCP request headers", func(t *testing.T) {
		backend := testBackend(t)
		request := httptest.NewRequest(http.MethodOptions, "/mcp", nil)
		request.Header.Set("Origin", "https://portal.example")
		request.Header.Set("Access-Control-Request-Method", http.MethodPost)
		request.Header.Set("Access-Control-Request-Headers", "content-type, mcp-method, mcp-name, mcp-protocol-version, authorization")
		recorder := httptest.NewRecorder()
		NewHandler(backend, Options{AllowedOrigins: []string{"https://portal.example"}}).ServeHTTP(recorder, request)
		if recorder.Code != http.StatusNoContent || recorder.Header().Get("Access-Control-Allow-Origin") != "https://portal.example" || recorder.Header().Get("Access-Control-Allow-Credentials") != "true" || backend.userCalls != 0 {
			t.Fatalf("preflight status=%d headers=%v user_calls=%d", recorder.Code, recorder.Header(), backend.userCalls)
		}
	})

	t.Run("preflight rejects unsupported headers", func(t *testing.T) {
		backend := testBackend(t)
		request := httptest.NewRequest(http.MethodOptions, "/mcp", nil)
		request.Header.Set("Origin", "https://portal.example")
		request.Header.Set("Access-Control-Request-Method", http.MethodPost)
		request.Header.Set("Access-Control-Request-Headers", "content-type, x-arbitrary")
		recorder := httptest.NewRecorder()
		NewHandler(backend, Options{AllowedOrigins: []string{"https://portal.example"}}).ServeHTTP(recorder, request)
		if recorder.Code != http.StatusBadRequest || backend.userCalls != 0 {
			t.Fatalf("unsupported header preflight status=%d user_calls=%d", recorder.Code, backend.userCalls)
		}
	})
}

func TestMCPProfileRejectsDuplicateTrailingAndUnsupportedArguments(t *testing.T) {
	t.Run("trailing JSON", func(t *testing.T) {
		backend := testBackend(t)
		request := mcpRequest("tools/list", "", nil, time.Now().Add(30*time.Second))
		body, err := json.Marshal(map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "tools/list",
			"params": map[string]any{"_meta": testMeta()},
		})
		if err != nil {
			t.Fatal(err)
		}
		request.Body = io.NopCloser(strings.NewReader(string(body) + ` {}`))
		recorder := httptest.NewRecorder()
		NewHandler(backend, Options{}).ServeHTTP(recorder, request)
		if recorder.Code != http.StatusBadRequest || backend.userCalls != 0 {
			t.Fatalf("trailing JSON was accepted: status=%d user_calls=%d", recorder.Code, backend.userCalls)
		}
	})

	t.Run("duplicate key", func(t *testing.T) {
		backend := testBackend(t)
		request := mcpRequest("tools/list", "", nil, time.Now().Add(30*time.Second))
		body, err := json.Marshal(map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "tools/list",
			"params": map[string]any{"_meta": testMeta()},
		})
		if err != nil {
			t.Fatal(err)
		}
		duplicate := strings.Replace(string(body), `"jsonrpc":"2.0"`, `"jsonrpc":"2.0","jsonrpc":"2.0"`, 1)
		request.Body = io.NopCloser(strings.NewReader(duplicate))
		recorder := httptest.NewRecorder()
		NewHandler(backend, Options{}).ServeHTTP(recorder, request)
		if recorder.Code != http.StatusBadRequest || backend.userCalls != 0 {
			t.Fatalf("duplicate JSON key was accepted: status=%d user_calls=%d", recorder.Code, backend.userCalls)
		}
	})

	t.Run("unknown argument", func(t *testing.T) {
		backend := testBackend(t)
		request := mcpRequest("tools/call", toolwire.FrozenEvidenceToolName, map[string]any{
			"case_id": "case-1", "run_id": "run-1", "attempt_id": "attempt-1",
			"capability_id": "dedicated_line.minimum_bandwidth", "deadline": time.Now().Add(30 * time.Second).Format(time.RFC3339Nano),
			"tenant_id": "attacker-tenant",
		}, time.Now().Add(30*time.Second))
		recorder := httptest.NewRecorder()
		NewHandler(backend, Options{}).ServeHTTP(recorder, request)
		if recorder.Code != http.StatusBadRequest || backend.workspaceCalls != 0 || backend.reserveCalls != 0 {
			t.Fatalf("unsupported argument reached execution: status=%d workspace=%d reserve=%d", recorder.Code, backend.workspaceCalls, backend.reserveCalls)
		}
	})

	t.Run("unknown tool", func(t *testing.T) {
		backend := testBackend(t)
		request := mcpRequest("tools/call", "not_registered", map[string]any{}, time.Now().Add(30*time.Second))
		recorder := httptest.NewRecorder()
		NewHandler(backend, Options{}).ServeHTTP(recorder, request)
		if recorder.Code != http.StatusBadRequest || backend.workspaceCalls != 0 || backend.reserveCalls != 0 || backend.finishCalls != 0 {
			t.Fatalf("unknown tool executed: status=%d workspace=%d reserve=%d finish=%d", recorder.Code, backend.workspaceCalls, backend.reserveCalls, backend.finishCalls)
		}
	})
}

func TestFrozenEvidenceRejectsOutOfBoundsSelectionIDsBeforeWorkspaceRead(t *testing.T) {
	for _, test := range []struct {
		name          string
		field         string
		value         string
		publicMessage string
	}{
		{name: "empty case identity", field: "case_id", value: "", publicMessage: "All evidence selection fields are required strings."},
		{name: "empty run identity", field: "run_id", value: "", publicMessage: "All evidence selection fields are required strings."},
		{name: "empty attempt identity", field: "attempt_id", value: "", publicMessage: "All evidence selection fields are required strings."},
		{name: "empty capability", field: "capability_id", value: "", publicMessage: "All evidence selection fields are required strings."},
		{name: "leading space", field: "case_id", value: " case-1", publicMessage: "Case, run, and attempt identities must be bounded identifiers."},
		{name: "trailing tab", field: "run_id", value: "run-1\t", publicMessage: "Case, run, and attempt identities must be bounded identifiers."},
		{name: "unsupported slash", field: "attempt_id", value: "attempt/1", publicMessage: "Case, run, and attempt identities must be bounded identifiers."},
		{name: "non-ASCII byte", field: "case_id", value: "案件-1", publicMessage: "Case, run, and attempt identities must be bounded identifiers."},
		{name: "identifier too long", field: "run_id", value: strings.Repeat("r", 129), publicMessage: "Case, run, and attempt identities must be bounded identifiers."},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := testBackend(t)
			args := map[string]any{
				"case_id": "case-1", "run_id": "run-1", "attempt_id": "attempt-1",
				"capability_id": "dedicated_line.minimum_bandwidth",
				"deadline":      time.Now().Add(30 * time.Second).Format(time.RFC3339Nano),
			}
			args[test.field] = test.value
			request := mcpRequest("tools/call", toolwire.FrozenEvidenceToolName, args, time.Now().Add(30*time.Second))
			recorder := httptest.NewRecorder()
			NewHandler(backend, Options{}).ServeHTTP(recorder, request)

			if recorder.Code != http.StatusBadRequest || rpcErrorCode(t, recorder) != codeInvalidParams {
				t.Fatalf("invalid selection identity status=%d code=%d", recorder.Code, rpcErrorCode(t, recorder))
			}
			if !strings.Contains(recorder.Body.String(), test.publicMessage) {
				t.Fatalf("unexpected invalid-identity response: %s", recorder.Body.String())
			}
			if backend.workspaceCalls != 0 || backend.reserveCalls != 0 {
				t.Fatalf("invalid identity reached storage: workspace=%d reserve=%d", backend.workspaceCalls, backend.reserveCalls)
			}
		})
	}
}

func TestFrozenEvidenceAcceptsMaximumLengthSelectionIDs(t *testing.T) {
	backend := testBackend(t)
	caseID := strings.Repeat("c", 119) + "zZ9-_.:0A"
	runID := strings.Repeat("r", 119) + "zZ9-_.:0A"
	attemptID := strings.Repeat("a", 119) + "zZ9-_.:0A"
	backend.workspace.Case.ID = caseID
	backend.workspace.SnapshotRunID = runID
	backend.workspace.Attempt.ID = attemptID
	backend.workspace.Attempt.RunID = runID
	backend.workspace.Documents[0].Document.CaseID = caseID
	request := mcpRequest("tools/call", toolwire.FrozenEvidenceToolName, map[string]any{
		"case_id": caseID, "run_id": runID, "attempt_id": attemptID,
		"capability_id": "dedicated_line.minimum_bandwidth",
		"deadline":      time.Now().Add(30 * time.Second).Format(time.RFC3339Nano),
	}, time.Now().Add(30*time.Second))
	recorder := httptest.NewRecorder()
	NewHandler(backend, Options{}).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("128-byte identifiers with supported punctuation were rejected: status=%d response=%s", recorder.Code, recorder.Body.String())
	}
	if backend.reserveCalls != 1 || backend.finishCalls != 1 || backend.finishStatus != "completed" {
		t.Fatalf("valid boundary identifiers did not complete one read: reserve=%d finish=%d status=%s", backend.reserveCalls, backend.finishCalls, backend.finishStatus)
	}
}

func TestFrozenEvidenceRejectsMismatchedWorkspaceBindingBeforeReservation(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*gatewayFakeStore)
	}{
		{name: "case identity", mutate: func(b *gatewayFakeStore) { b.workspace.Case.ID = "other-case" }},
		{name: "tenant identity", mutate: func(b *gatewayFakeStore) { b.workspace.Case.TenantID = "other-tenant" }},
		{name: "snapshot run identity", mutate: func(b *gatewayFakeStore) { b.workspace.SnapshotRunID = "other-run" }},

		{name: "missing attempt", mutate: func(b *gatewayFakeStore) { b.workspace.Attempt = nil }},
		{name: "attempt identity", mutate: func(b *gatewayFakeStore) { b.workspace.Attempt.ID = "other-attempt" }},
		{name: "attempt run identity", mutate: func(b *gatewayFakeStore) { b.workspace.Attempt.RunID = "other-run" }},
		{name: "non-frozen attempt", mutate: func(b *gatewayFakeStore) { b.workspace.Attempt.HistoryKind = "current" }},
		{name: "missing frozen input hash", mutate: func(b *gatewayFakeStore) { b.workspace.Attempt.InputHash = nil }},
		{name: "empty frozen input hash", mutate: func(b *gatewayFakeStore) { empty := ""; b.workspace.Attempt.InputHash = &empty }},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := testBackend(t)
			test.mutate(backend)
			request := mcpRequest("tools/call", toolwire.FrozenEvidenceToolName, map[string]any{
				"case_id": "case-1", "run_id": "run-1", "attempt_id": "attempt-1",
				"capability_id": "dedicated_line.minimum_bandwidth",
				"deadline":      time.Now().Add(30 * time.Second).Format(time.RFC3339Nano),
			}, time.Now().Add(30*time.Second))
			recorder := httptest.NewRecorder()
			NewHandler(backend, Options{}).ServeHTTP(recorder, request)

			if recorder.Code != http.StatusNotFound || rpcErrorCode(t, recorder) != codeInternalError {
				t.Fatalf("mismatched frozen workspace status=%d code=%d", recorder.Code, rpcErrorCode(t, recorder))
			}
			if !strings.Contains(recorder.Body.String(), "No matching frozen attempt is available.") {
				t.Fatalf("unexpected frozen-workspace response: %s", recorder.Body.String())
			}
			if backend.workspaceCalls != 1 || backend.reserveCalls != 0 || backend.finishCalls != 0 {
				t.Fatalf("mismatched workspace reached reservation: workspace=%d reserve=%d finish=%d", backend.workspaceCalls, backend.reserveCalls, backend.finishCalls)
			}
		})
	}
}

func TestMCPRequiresBothResponseMediaTypesInAccept(t *testing.T) {
	for _, test := range []struct {
		name   string
		accept string
	}{
		{name: "missing", accept: ""},
		{name: "JSON only", accept: "application/json"},
		{name: "JSON quality zero", accept: "application/json;q=0, text/event-stream"},
		{name: "invalid JSON quality", accept: "application/json;q=NaN, text/event-stream"},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := testBackend(t)
			request := mcpRequest("tools/list", "", nil, time.Now().Add(30*time.Second))
			request.Header.Set("Accept", test.accept)
			recorder := httptest.NewRecorder()
			NewHandler(backend, Options{}).ServeHTTP(recorder, request)
			if recorder.Code != http.StatusNotAcceptable || backend.userCalls != 0 {
				t.Fatalf("invalid Accept status=%d user_calls=%d", recorder.Code, backend.userCalls)
			}
		})
	}
}

func TestFrozenEvidenceRejectsUnsupportedCapabilityAndDeadline(t *testing.T) {
	for _, test := range []struct {
		name         string
		capabilityID string
		deadline     time.Time
	}{
		{name: "unsupported capability", capabilityID: "dedicated_line.anything", deadline: time.Now().Add(30 * time.Second)},
		{name: "expired deadline", capabilityID: "dedicated_line.minimum_bandwidth", deadline: time.Now().Add(-time.Second)},
		{name: "deadline exceeds tool limit", capabilityID: "dedicated_line.minimum_bandwidth", deadline: time.Now().Add(61 * time.Second)},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := testBackend(t)
			request := mcpRequest("tools/call", toolwire.FrozenEvidenceToolName, map[string]any{
				"case_id": "case-1", "run_id": "run-1", "attempt_id": "attempt-1",
				"capability_id": test.capabilityID, "deadline": test.deadline.Format(time.RFC3339Nano),
			}, time.Now().Add(30*time.Second))
			recorder := httptest.NewRecorder()
			NewHandler(backend, Options{}).ServeHTTP(recorder, request)
			if recorder.Code != http.StatusBadRequest || backend.workspaceCalls != 0 || backend.reserveCalls != 0 {
				t.Fatalf("invalid tool arguments reached storage: status=%d workspace=%d reserve=%d", recorder.Code, backend.workspaceCalls, backend.reserveCalls)
			}
		})
	}
}

func TestMCPStatelessDiscoveryAndToolList(t *testing.T) {
	backend := testBackend(t)
	configureToolListIdentity(t, backend, []access.Grant{{Role: "viewer", Scope: "tenant"}})
	for _, method := range []string{"server/discover", "tools/list"} {
		request := mcpRequest(method, "", nil, time.Now().Add(30*time.Second))
		recorder := httptest.NewRecorder()
		NewHandler(backend, Options{}).ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s status=%d body=%s", method, recorder.Code, recorder.Body.String())
		}
		if recorder.Header().Get("MCP-Session-Id") != "" {
			t.Fatalf("%s emitted a protocol session id", method)
		}
		var response struct {
			ID     int
			Result struct {
				SupportedVersions []string
				Tools             []struct {
					Name        string
					InputSchema struct {
						Properties map[string]struct {
							Enum []string
						}
					}
				}
			}
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if response.ID != 1 {
			t.Fatalf("%s response id=%d", method, response.ID)
		}
		switch method {
		case "server/discover":
			if !slices.Equal(response.Result.SupportedVersions, []string{"2026-07-28"}) {
				t.Fatalf("published MCP versions changed: %v", response.Result.SupportedVersions)
			}
		case "tools/list":
			tools := response.Result.Tools
			if len(tools) != 1 || tools[0].Name != "frozen_evidence_read" {
				t.Fatalf("unexpected evidence tool catalog: %+v", tools)
			}
			got := tools[0].InputSchema.Properties["capability_id"].Enum
			want := []string{"dedicated_line.minimum_bandwidth", "dedicated_line.monthly_availability", "payment.advance_ratio.ceiling"}
			if !slices.Equal(got, want) {
				t.Fatalf("published evidence capabilities = %v, want %v", got, want)
			}
		}
	}
	if backend.userCalls != 2 || backend.reserveCalls != 0 || backend.workspaceCalls != 0 {
		t.Fatalf("read-only protocol methods reached tool execution: user=%d workspace=%d reserve=%d", backend.userCalls, backend.workspaceCalls, backend.reserveCalls)
	}
}

func TestFrozenEvidenceReadReturnsSelectedFrozenCitationAndChargesSerializedContent(t *testing.T) {
	backend := testBackend(t)
	request := mcpRequest("tools/call", toolwire.FrozenEvidenceToolName, map[string]any{
		"case_id": "case-1", "run_id": "run-1", "attempt_id": "attempt-1",
		"capability_id": "dedicated_line.minimum_bandwidth", "deadline": time.Now().Add(30 * time.Second).Format(time.RFC3339Nano),
	}, time.Now().Add(30*time.Second))
	recorder := httptest.NewRecorder()
	NewHandler(backend, Options{}).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		Result struct {
			Content []rpcContent `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Result.Content) != 1 {
		t.Fatalf("content=%+v", response.Result.Content)
	}
	// Pin the original v1 encoding, including omissions and the bytes charged.
	const frozenWireDigest = "8d75d742d8d36fc558ff3e7a38aa384c197da7febec9aa10a593e01f840f679e"
	digest := sha256.Sum256([]byte(response.Result.Content[0].Text))
	if hex.EncodeToString(digest[:]) != frozenWireDigest {
		t.Fatalf("frozen v1 evidence encoding changed: %s", response.Result.Content[0].Text)
	}
	var evidence toolwire.Evidence
	if err := json.Unmarshal([]byte(response.Result.Content[0].Text), &evidence); err != nil {
		t.Fatal(err)
	}
	if evidence.Status != "found" || len(evidence.Facts) != 1 || evidence.Facts[0].Value != "100" || evidence.Facts[0].Unit != "Mbit/s" {
		t.Fatalf("unexpected extracted evidence: %+v", evidence)
	}
	cite := evidence.Facts[0].Citations[0]
	if cite.DocumentID != "doc-1" || cite.ParsedDocumentID != "parsed-1" || cite.OriginalDigest != "original-digest" || cite.Quote != "电路 LINE-001：最低保障带宽 100 Mbit/s。" {
		t.Fatalf("citation lost frozen identity: %+v", cite)
	}
	if backend.reserveCalls != 1 || backend.finishCalls != 1 || backend.finishStatus != "completed" {
		t.Fatalf("reservation lifecycle=%d/%d status=%s", backend.reserveCalls, backend.finishCalls, backend.finishStatus)
	}
	if backend.reserveRequest.ToolVersion != toolwire.EvidenceToolVersion || backend.reserveRequest.CapabilityID != evidence.CapabilityID || backend.reserveRequest.Deadline.IsZero() {
		t.Fatalf("reservation did not carry frozen tool identity: %+v", backend.reserveRequest)
	}
	if backend.finishOutputSize != int64(len(response.Result.Content[0].Text)) {
		t.Fatalf("finish bytes=%d, serialized result content=%d", backend.finishOutputSize, len(response.Result.Content[0].Text))
	}
}

func TestFrozenEvidenceReadFinishesCancelledReservation(t *testing.T) {
	backend := testBackend(t)
	ctx, cancel := context.WithCancel(context.Background())
	backend.cancelRequest = cancel
	request := mcpRequest("tools/call", toolwire.FrozenEvidenceToolName, map[string]any{
		"case_id": "case-1", "run_id": "run-1", "attempt_id": "attempt-1",
		"capability_id": "dedicated_line.minimum_bandwidth", "deadline": time.Now().Add(30 * time.Second).Format(time.RFC3339Nano),
	}, time.Now().Add(30*time.Second))
	request = request.WithContext(ctx)
	recorder := httptest.NewRecorder()
	NewHandler(backend, Options{}).ServeHTTP(recorder, request)
	if backend.reserveCalls != 1 || backend.finishCalls != 1 || backend.finishStatus != "cancelled" || backend.finishOutputSize != 0 {
		t.Fatalf("cancellation accounting=%d/%d status=%s bytes=%d", backend.reserveCalls, backend.finishCalls, backend.finishStatus, backend.finishOutputSize)
	}
}

func TestStoreFailureDoesNotExposeDatabaseDetails(t *testing.T) {
	backend := testBackend(t)
	backend.workspaceErr = errors.New("postgres password=secret connection details")
	request := mcpRequest("tools/call", toolwire.FrozenEvidenceToolName, map[string]any{
		"case_id": "case-1", "run_id": "run-1", "attempt_id": "attempt-1",
		"capability_id": "dedicated_line.minimum_bandwidth", "deadline": time.Now().Add(30 * time.Second).Format(time.RFC3339Nano),
	}, time.Now().Add(30*time.Second))
	recorder := httptest.NewRecorder()
	NewHandler(backend, Options{}).ServeHTTP(recorder, request)
	if strings.Contains(recorder.Body.String(), "secret") || strings.Contains(recorder.Body.String(), "postgres") {
		t.Fatalf("store internals leaked: %s", recorder.Body.String())
	}
	if recorder.Code != http.StatusInternalServerError || backend.reserveCalls != 0 {
		t.Fatalf("store failure status=%d reserve_calls=%d", recorder.Code, backend.reserveCalls)
	}
}

func testBackend(t *testing.T) *gatewayFakeStore {
	t.Helper()
	user, ok := accounts.ByID("demo-admin")
	if !ok {
		t.Fatal("demo user unavailable")
	}
	text := "电路 LINE-001：最低保障带宽 100 Mbit/s。"
	digest := sha256.Sum256([]byte(text))
	normalizedDigest := hex.EncodeToString(digest[:])
	inputHash := "frozen-input-hash"
	return &gatewayFakeStore{
		user: user,
		workspace: toolcontract.FrozenWorkspace{
			Case:          toolcontract.CaseScope{ID: "case-1", TenantID: user.TenantID, BusinessLine: "ENT", Scenario: "telecom_dedicated_line", ContractType: "service"},
			SnapshotRunID: "run-1",
			Attempt: &toolcontract.FrozenAttempt{
				ID: "attempt-1", RunID: "run-1", HistoryKind: "frozen", InputHash: &inputHash,
				ParsedDocumentIDs: []string{"parsed-1"},
			},
			Documents: []toolcontract.EvidenceDocument{{
				Document: toolcontract.OriginalDocument{ID: "doc-1", TenantID: user.TenantID, CaseID: "case-1", Role: "draft_contract", Filename: "draft.txt", Digest: "original-digest"},
				Ready:    true, Text: text,
				ParsedDocument: &toolcontract.ParsedDocument{
					ID: "parsed-1", DocumentID: "doc-1", OriginalDigest: "original-digest", ParserID: "text-parser", ParserVersion: "1",
					ConfigHash: "config-hash", NormalizationVersion: "norm-v1", NormalizedDigest: normalizedDigest,
					ArtifactDigest: "artifact-digest", Status: "ready", Text: text,
				},
			}},
		},
	}
}

func mcpRequest(method, toolName string, args map[string]any, _ time.Time) *http.Request {
	params := map[string]any{"_meta": testMeta()}
	if method == "tools/call" {
		params["name"] = toolName
		params["arguments"] = args
	}
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		panic(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(string(body)))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	request.Header.Set("MCP-Protocol-Version", toolwire.MCPProtocolVersion)
	request.Header.Set("Mcp-Method", method)
	if method == "tools/call" {
		request.Header.Set("Mcp-Name", toolName)
	}
	request.AddCookie(&http.Cookie{Name: "session", Value: "session-token"})
	return request
}

func testMeta() map[string]any {
	return map[string]any{
		"io.modelcontextprotocol/protocolVersion":    toolwire.MCPProtocolVersion,
		"io.modelcontextprotocol/clientInfo":         map[string]string{"name": "boundary-test", "version": "1.0"},
		"io.modelcontextprotocol/clientCapabilities": map[string]any{},
	}
}

func rpcErrorCode(t *testing.T, recorder *httptest.ResponseRecorder) int {
	t.Helper()
	var response struct {
		Error struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	return response.Error.Code
}
