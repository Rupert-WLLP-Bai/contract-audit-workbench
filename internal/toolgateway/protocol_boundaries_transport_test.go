// File metadata (manifest mirror):
// Purpose: Tests protocol-boundary transport: HTTP ambiguity, split Accept headers, encoded tool names, mirrors, envelopes, typed metadata, parameters, and unknown methods.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package toolgateway

import (
	toolwire "contractaudit/internal/toolcontract/wire"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestProtocolBoundaryRejectsHTTPTransportAmbiguity(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*http.Request)
		status int
		code   int
	}{
		{"unsupported verb", func(r *http.Request) { r.Method = http.MethodPut }, 405, codeInvalidRequest},
		{"empty encoding header", func(r *http.Request) { r.Header["content-encoding"] = []string{""} }, 415, codeInvalidRequest},
		{"missing content type", func(r *http.Request) { r.Header.Del("Content-Type") }, 415, codeInvalidRequest},
		{"repeated content type", func(r *http.Request) { r.Header.Add("Content-Type", "application/json") }, 415, codeInvalidRequest},
		{"wrong content type", func(r *http.Request) { r.Header.Set("Content-Type", "text/json") }, 415, codeInvalidRequest},
		{"unsupported charset", func(r *http.Request) { r.Header.Set("Content-Type", "application/json; charset=iso-8859-1") }, 415, codeInvalidRequest},
		{"unsupported media parameter", func(r *http.Request) { r.Header.Set("Content-Type", "application/json; profile=private-profile") }, 415, codeInvalidRequest},
		{"malformed media type", func(r *http.Request) { r.Header.Set("Content-Type", "application/json; charset") }, 415, codeInvalidRequest},
		{"SSE quality out of range", func(r *http.Request) { r.Header.Set("Accept", "application/json, text/event-stream;q=1.1") }, 406, codeInvalidRequest},
		{"wildcard does not advertise SSE", func(r *http.Request) { r.Header.Set("Accept", "application/json, */*") }, 406, codeInvalidRequest},
		{"unreadable body", func(r *http.Request) { r.Body = protocolUnreadableBody{} }, 400, codeParseError},
		{"oversized body", func(r *http.Request) { r.Body = io.NopCloser(strings.NewReader(strings.Repeat(" ", (64<<10)+1))) }, 413, codeInvalidRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := testBackend(t)
			request := protocolRequest(t, "tools/list", nil)
			test.mutate(request)
			response := httptest.NewRecorder()
			NewHandler(backend, Options{}).ServeHTTP(response, request)
			if id := protocolFailure(t, response, test.status, test.code, ""); len(id) != 0 {
				t.Fatalf("unparsed transport request was assigned an id: %s", id)
			}
			if backend.userCalls != 0 || backend.reserveCalls != 0 {
				t.Fatal("transport rejection reached authentication or tool execution")
			}
			if test.status == http.StatusMethodNotAllowed && response.Header().Get("Allow") != "POST, OPTIONS" {
				t.Fatal("unsupported HTTP method did not advertise supported methods")
			}
		})
	}
}

func TestProtocolBoundaryParsesSplitAcceptAndEncodedToolName(t *testing.T) {
	backend := testBackend(t)
	request := protocolRequest(t, "tools/call", nil)
	request.Header.Set("Content-Type", "Application/JSON; charset=UTF-8")
	request.Header["Accept"] = []string{"broken/media; q=invalid, application/json;q=0.5", "text/event-stream;q=1"}
	request.Header.Set("Mcp-Name", "=?base64?"+base64.StdEncoding.EncodeToString([]byte(toolwire.FrozenEvidenceToolName))+"?=")
	response := httptest.NewRecorder()
	NewHandler(backend, Options{}).ServeHTTP(response, request)
	evidence := protocolEvidence(t, response)
	if evidence.Status != "found" || len(evidence.Facts) != 1 || evidence.Facts[0].Value != "100" {
		t.Fatalf("valid encoded mirrored header did not produce the selected evidence: %+v", evidence)
	}
}

func TestProtocolBoundaryRejectsMissingRepeatedAndMalformedMirrors(t *testing.T) {
	for _, test := range []struct {
		name   string
		method string
		header string
		values []string
	}{
		{"missing version", "tools/list", "MCP-Protocol-Version", nil},
		{"repeated version", "tools/list", "MCP-Protocol-Version", []string{toolwire.MCPProtocolVersion, toolwire.MCPProtocolVersion}},
		{"missing method", "tools/list", "Mcp-Method", nil},
		{"repeated method", "tools/list", "Mcp-Method", []string{"tools/list", "tools/list"}},
		{"name on catalog", "tools/list", "Mcp-Name", []string{toolwire.FrozenEvidenceToolName}},
		{"missing tool name", "tools/call", "Mcp-Name", nil},
		{"repeated tool name", "tools/call", "Mcp-Name", []string{toolwire.FrozenEvidenceToolName, toolwire.FrozenEvidenceToolName}},
		{"incomplete encoded name", "tools/call", "Mcp-Name", []string{"=?base64?ZnJvemVu"}},
		{"encoded suffix without prefix", "tools/call", "Mcp-Name", []string{"frozen_evidence_read?="}},
		{"invalid base64 name", "tools/call", "Mcp-Name", []string{"=?base64?%%%?="}},
		{"non UTF8 encoded name", "tools/call", "Mcp-Name", []string{"=?base64?/w==?="}},
		{"untrimmed tool name", "tools/call", "Mcp-Name", []string{" " + toolwire.FrozenEvidenceToolName}},
		{"raw unicode tool name", "tools/call", "Mcp-Name", []string{"证据工具"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := testBackend(t)
			request := protocolRequest(t, test.method, nil)
			request.Header[http.CanonicalHeaderKey(test.header)] = test.values
			response := httptest.NewRecorder()
			NewHandler(backend, Options{}).ServeHTTP(response, request)
			if id := protocolFailure(t, response, 400, codeHeaderMismatch, ""); string(id) != "1" {
				t.Fatalf("mirrored-header refusal lost the validated request id: %s", id)
			}
			var envelope struct {
				Error struct {
					Data map[string]string `json:"data"`
				} `json:"error"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
				t.Fatal(err)
			}
			if envelope.Error.Data["header"] != test.header || backend.userCalls != 0 {
				t.Fatal("mirrored-header refusal did not identify the mismatch before authentication")
			}
		})
	}
}

func TestProtocolBoundaryRejectsMalformedContainersAndNestedAmbiguity(t *testing.T) {
	for _, test := range []struct{ name, body string }{
		{"empty", ""},
		{"invalid UTF8", "{\"private-\":\"" + string([]byte{0xff}) + "\"}"},
		{"array", "[]"},
		{"null", "null"},
		{"scalar", "12"},
		{"unterminated object", "{"},
		{"duplicate nested key", `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"client":{"name":"a","name":"b"}}}}`},
		{"excessive array nesting", `{"params":` + strings.Repeat("[", 33) + "0" + strings.Repeat("]", 33) + "}"},
		{"excessive object nesting", strings.Repeat(`{"x":`, 33) + "0" + strings.Repeat("}", 33)},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := testBackend(t)
			request := protocolRequest(t, "tools/list", nil)
			request.Body = io.NopCloser(strings.NewReader(test.body))
			response := httptest.NewRecorder()
			NewHandler(backend, Options{}).ServeHTTP(response, request)
			protocolFailure(t, response, 400, codeParseError, "")
			if backend.userCalls != 0 {
				t.Fatal("invalid JSON reached authentication")
			}
		})
	}
}

func TestProtocolBoundaryValidatesEnvelopeTypesAndPreservesOnlyValidIDs(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(map[string]any)
		code   int
		wantID string
	}{
		{"unknown envelope field", func(b map[string]any) { b["tenant_id"] = "private-tenant" }, codeInvalidRequest, ""},
		{"missing JSON RPC version", func(b map[string]any) { delete(b, "jsonrpc") }, codeInvalidRequest, ""},
		{"numeric JSON RPC version", func(b map[string]any) { b["jsonrpc"] = 2 }, codeInvalidRequest, ""},
		{"wrong JSON RPC version", func(b map[string]any) { b["jsonrpc"] = "1.0" }, codeInvalidRequest, ""},
		{"missing id", func(b map[string]any) { delete(b, "id") }, codeInvalidRequest, ""},
		{"null id", func(b map[string]any) { b["id"] = nil }, codeInvalidRequest, ""},
		{"boolean id", func(b map[string]any) { b["id"] = true }, codeInvalidRequest, ""},
		{"fractional id", func(b map[string]any) { b["id"] = 1.5 }, codeInvalidRequest, ""},
		{"exponential id", func(b map[string]any) { b["id"] = json.RawMessage("1e2") }, codeInvalidRequest, ""},
		{"object id", func(b map[string]any) { b["id"] = map[string]any{} }, codeInvalidRequest, ""},
		{"oversized id", func(b map[string]any) { b["id"] = strings.Repeat("x", 129) }, codeInvalidRequest, ""},
		{"missing method", func(b map[string]any) { delete(b, "method") }, codeInvalidRequest, "1"},
		{"null method", func(b map[string]any) { b["method"] = nil }, codeInvalidRequest, "1"},
		{"empty method", func(b map[string]any) { b["method"] = "" }, codeInvalidRequest, "1"},
		{"oversized method", func(b map[string]any) { b["method"] = strings.Repeat("x", 129) }, codeInvalidRequest, "1"},
		{"missing params", func(b map[string]any) { delete(b, "params") }, codeInvalidParams, "1"},
		{"null params", func(b map[string]any) { b["params"] = nil }, codeInvalidParams, "1"},
		{"array params", func(b map[string]any) { b["params"] = []any{} }, codeInvalidParams, "1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := testBackend(t)
			request := protocolRequest(t, "tools/list", test.mutate)
			response := httptest.NewRecorder()
			NewHandler(backend, Options{}).ServeHTTP(response, request)
			if id := protocolFailure(t, response, 400, test.code, ""); string(id) != test.wantID {
				t.Fatalf("response id=%s, want %q", id, test.wantID)
			}
			if backend.userCalls != 0 {
				t.Fatal("invalid JSON RPC envelope reached authentication")
			}
		})
	}
	for _, id := range []string{"9007199254740993", "-9007199254740993", `""`, `"` + strings.Repeat("a", 128) + `"`} {
		t.Run("valid id "+id, func(t *testing.T) {
			request := protocolRequest(t, "server/discover", func(b map[string]any) { b["id"] = json.RawMessage(id) })
			response := httptest.NewRecorder()
			NewHandler(testBackend(t), Options{}).ServeHTTP(response, request)
			var envelope struct {
				ID     json.RawMessage `json:"id"`
				Result struct {
					SupportedVersions []string `json:"supportedVersions"`
				} `json:"result"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
				t.Fatal(err)
			}
			if response.Code != 200 || string(envelope.ID) != id || len(envelope.Result.SupportedVersions) != 1 || envelope.Result.SupportedVersions[0] != toolwire.MCPProtocolVersion {
				t.Fatalf("discovery did not preserve request identity and protocol: status=%d id=%s", response.Code, envelope.ID)
			}
		})
	}
}

func TestProtocolBoundaryRequiresTypedClientMetadata(t *testing.T) {
	const version = "io.modelcontextprotocol/protocolVersion"
	const capabilities = "io.modelcontextprotocol/clientCapabilities"
	const info = "io.modelcontextprotocol/clientInfo"
	for _, test := range []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"missing metadata", func(p map[string]any) { delete(p, "_meta") }},
		{"null metadata", func(p map[string]any) { p["_meta"] = nil }},
		{"array metadata", func(p map[string]any) { p["_meta"] = []any{} }},
		{"missing protocol", func(p map[string]any) { delete(p["_meta"].(map[string]any), version) }},
		{"numeric protocol", func(p map[string]any) { p["_meta"].(map[string]any)[version] = 1 }},
		{"empty protocol", func(p map[string]any) { p["_meta"].(map[string]any)[version] = "" }},
		{"missing capabilities", func(p map[string]any) { delete(p["_meta"].(map[string]any), capabilities) }},
		{"null capabilities", func(p map[string]any) { p["_meta"].(map[string]any)[capabilities] = nil }},
		{"array capabilities", func(p map[string]any) { p["_meta"].(map[string]any)[capabilities] = []any{} }},
		{"missing client info", func(p map[string]any) { delete(p["_meta"].(map[string]any), info) }},
		{"null client info", func(p map[string]any) { p["_meta"].(map[string]any)[info] = nil }},
		{"array client info", func(p map[string]any) { p["_meta"].(map[string]any)[info] = []any{} }},
		{"missing client name", func(p map[string]any) { delete(p["_meta"].(map[string]any)[info].(map[string]any), "name") }},
		{"null client name", func(p map[string]any) { p["_meta"].(map[string]any)[info].(map[string]any)["name"] = nil }},
		{"empty client name", func(p map[string]any) { p["_meta"].(map[string]any)[info].(map[string]any)["name"] = "" }},
		{"missing client version", func(p map[string]any) { delete(p["_meta"].(map[string]any)[info].(map[string]any), "version") }},
		{"boolean client version", func(p map[string]any) { p["_meta"].(map[string]any)[info].(map[string]any)["version"] = true }},
		{"empty client version", func(p map[string]any) { p["_meta"].(map[string]any)[info].(map[string]any)["version"] = "" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := protocolRequest(t, "tools/list", func(b map[string]any) { test.mutate(b["params"].(map[string]any)) })
			backend := testBackend(t)
			response := httptest.NewRecorder()
			NewHandler(backend, Options{}).ServeHTTP(response, request)
			if id := protocolFailure(t, response, 400, codeInvalidParams, ""); string(id) != "1" || backend.userCalls != 0 {
				t.Fatal("invalid request metadata was not rejected with its request id before authentication")
			}
		})
	}
}

func TestProtocolBoundaryRejectsUnsupportedParametersAndArgumentTypes(t *testing.T) {
	for _, test := range []struct {
		name   string
		method string
		mutate func(map[string]any)
	}{
		{"discovery parameter", "server/discover", func(p map[string]any) { p["cursor"] = "" }},
		{"catalog unsupported parameter", "tools/list", func(p map[string]any) { p["tenant_id"] = "private-tenant" }},
		{"null cursor", "tools/list", func(p map[string]any) { p["cursor"] = nil }},
		{"numeric cursor", "tools/list", func(p map[string]any) { p["cursor"] = 1 }},
		{"nonempty cursor", "tools/list", func(p map[string]any) { p["cursor"] = "next-page" }},
		{"call unsupported parameter", "tools/call", func(p map[string]any) { p["force"] = true }},
		{"missing tool name", "tools/call", func(p map[string]any) { delete(p, "name") }},
		{"null tool name", "tools/call", func(p map[string]any) { p["name"] = nil }},
		{"missing arguments", "tools/call", func(p map[string]any) { delete(p, "arguments") }},
		{"null arguments", "tools/call", func(p map[string]any) { p["arguments"] = nil }},
		{"array arguments", "tools/call", func(p map[string]any) { p["arguments"] = []any{} }},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := protocolRequest(t, test.method, func(b map[string]any) { test.mutate(b["params"].(map[string]any)) })
			backend := testBackend(t)
			response := httptest.NewRecorder()
			NewHandler(backend, Options{}).ServeHTTP(response, request)
			protocolFailure(t, response, 400, codeInvalidParams, "")
			if backend.workspaceCalls != 0 || backend.reserveCalls != 0 {
				t.Fatal("unsupported parameters reached frozen evidence")
			}
		})
	}
	for _, field := range []string{"case_id", "run_id", "attempt_id", "capability_id", "deadline"} {
		for _, value := range []struct {
			name  string
			value any
		}{
			{"missing", nil}, {"null", nil}, {"number", 123}, {"array", []any{}}, {"empty", ""},
		} {
			t.Run(field+" "+value.name, func(t *testing.T) {
				request := protocolRequest(t, "tools/call", func(b map[string]any) {
					args := b["params"].(map[string]any)["arguments"].(map[string]any)
					if value.name == "missing" {
						delete(args, field)
					} else {
						args[field] = value.value
					}
				})
				backend := testBackend(t)
				response := httptest.NewRecorder()
				NewHandler(backend, Options{}).ServeHTTP(response, request)
				protocolFailure(t, response, 400, codeInvalidParams, "")
				if backend.workspaceCalls != 0 || backend.reserveCalls != 0 {
					t.Fatal("invalid selection type reached frozen evidence")
				}
			})
		}
	}
	for _, test := range []struct{ field, value string }{
		{"case_id", " case-1"}, {"run_id", "run/1"}, {"attempt_id", "尝试一"}, {"case_id", strings.Repeat("x", 129)},
		{"deadline", strings.Repeat("x", 65)}, {"deadline", "tomorrow"},
		{"deadline", time.Now().Add(2 * time.Minute).Format(time.RFC3339Nano)},
	} {
		t.Run("bounded "+test.field+" "+test.value, func(t *testing.T) {
			request := protocolRequest(t, "tools/call", func(b map[string]any) {
				b["params"].(map[string]any)["arguments"].(map[string]any)[test.field] = test.value
			})
			response := httptest.NewRecorder()
			backend := testBackend(t)
			NewHandler(backend, Options{}).ServeHTTP(response, request)
			protocolFailure(t, response, 400, codeInvalidParams, "")
			if backend.reserveCalls != 0 {
				t.Fatal("unbounded identity or deadline consumed a tool reservation")
			}
		})
	}
}

func TestProtocolBoundaryReportsUnknownMethods(t *testing.T) {
	t.Run("unknown method", func(t *testing.T) {
		backend := testBackend(t)
		response := httptest.NewRecorder()
		NewHandler(backend, Options{}).ServeHTTP(response, protocolRequest(t, "resources/list", nil))
		protocolFailure(t, response, 404, codeMethodNotFound, "")
		if backend.workspaceCalls != 0 || backend.reserveCalls != 0 {
			t.Fatal("unknown RPC method executed a tool")
		}
	})
}
