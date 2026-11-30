// File metadata (manifest mirror):
// Purpose: Tests protocol-boundary authentication: ambiguous credentials, directory identity revalidation, unsafe origins, and ambiguous preflights.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package toolgateway

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"contractaudit/internal/fault"
)

func TestProtocolBoundaryDeniesAmbiguousCredentials(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*http.Request)
	}{
		{"missing credentials", func(r *http.Request) { r.Header.Del("Cookie") }},
		{"duplicate session cookies", func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "session", Value: "session-token"}) }},
		{"oversized session cookie", func(r *http.Request) { r.Header.Set("Cookie", "session="+strings.Repeat("x", 4097)) }},
		{"repeated authorization", func(r *http.Request) {
			r.Header["Authorization"] = []string{"Bearer session-token", "Bearer session-token"}
		}},
		{"wrong authorization scheme", func(r *http.Request) { r.Header.Set("Authorization", "Basic private-basic") }},
		{"missing bearer value", func(r *http.Request) { r.Header.Set("Authorization", "Bearer") }},
		{"extra bearer field", func(r *http.Request) { r.Header.Set("Authorization", "Bearer session-token extra") }},
		{"oversized bearer", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+strings.Repeat("x", 4097)) }},
		{"conflicting cookie and bearer", func(r *http.Request) { r.Header.Set("Authorization", "Bearer private-other-token") }},
		{"non ASCII bearer", func(r *http.Request) { r.Header.Del("Cookie"); r.Header.Set("Authorization", "Bearer 令牌") }},
		{"control byte bearer", func(r *http.Request) { r.Header.Del("Cookie"); r.Header.Set("Authorization", "Bearer token\x7f") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := testBackend(t)
			request := protocolRequest(t, "tools/list", nil)
			test.mutate(request)
			response := httptest.NewRecorder()
			NewHandler(backend, Options{}).ServeHTTP(response, request)
			protocolFailure(t, response, 401, codeUnauthenticated, "unauthenticated")
			if backend.userCalls != 0 || backend.reserveCalls != 0 {
				t.Fatal("ambiguous credentials reached the backend")
			}
		})
	}
	t.Run("matching credentials", func(t *testing.T) {
		backend := testBackend(t)
		request := protocolRequest(t, "tools/call", nil)
		request.Header.Set("Authorization", "bEaReR session-token")
		response := httptest.NewRecorder()
		NewHandler(backend, Options{}).ServeHTTP(response, request)
		if evidence := protocolEvidence(t, response); evidence.Status != "found" || len(evidence.Facts) != 1 {
			t.Fatalf("matching credentials did not authorize the frozen read: %+v", evidence)
		}
	})
}

func TestProtocolBoundaryRevalidatesDirectoryIdentityAndAuthenticationFailures(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*protocolBoundaryBackend)
		status int
		code   int
	}{
		{"disabled session user", func(b *protocolBoundaryBackend) { b.user.Enabled = false }, 401, codeUnauthenticated},
		{"missing session identity", func(b *protocolBoundaryBackend) { b.user.ID = "" }, 401, codeUnauthenticated},
		{"unknown directory identity", func(b *protocolBoundaryBackend) { b.user.ID = "private-unknown-user" }, 401, codeUnauthenticated},
		{"tenant mismatch", func(b *protocolBoundaryBackend) { b.user.TenantID = "private-other-tenant" }, 401, codeUnauthenticated},
		{"organization mismatch", func(b *protocolBoundaryBackend) { b.user.OrgID = "private-other-org" }, 401, codeUnauthenticated},
		{"authentication unavailable", func(b *protocolBoundaryBackend) { b.userErr = errors.New("private-auth-storage") }, 503, codeInternalError},
		{"authentication public unauthorized", func(b *protocolBoundaryBackend) { b.userErr = fault.Unauthenticated("private-session-reason") }, 401, codeUnauthenticated},
		{"authentication public forbidden", func(b *protocolBoundaryBackend) { b.userErr = fault.Forbidden("Access is unavailable.") }, 403, codeInternalError},
		{"invalid public status", func(b *protocolBoundaryBackend) {
			b.userErr = fault.New(700, "invalid_status", "Authentication failed.")
		}, 500, codeInternalError},
		{"audience unavailable", func(b *protocolBoundaryBackend) { b.audienceErr = errors.New("private-audience-storage") }, 503, codeInternalError},
		{"audience public unauthorized", func(b *protocolBoundaryBackend) { b.audienceErr = fault.Unauthenticated("private-audience-reason") }, 401, codeUnauthenticated},
		{"audience public forbidden", func(b *protocolBoundaryBackend) { b.audienceErr = fault.Forbidden("Audience access is unavailable.") }, 403, codeInternalError},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := &protocolBoundaryBackend{gatewayFakeStore: testBackend(t)}
			test.mutate(backend)
			response := httptest.NewRecorder()
			NewHandler(backend, Options{}).ServeHTTP(response, protocolRequest(t, "tools/call", nil))
			protocolFailure(t, response, test.status, test.code, "")
			if backend.workspaceCalls != 0 || backend.reserveCalls != 0 {
				t.Fatal("an invalid session identity reached frozen evidence")
			}
		})
	}
	for _, backend := range []Backend{nil, (*gatewayFakeStore)(nil)} {
		t.Run(fmt.Sprintf("unavailable backend %T", backend), func(t *testing.T) {
			response := httptest.NewRecorder()
			NewHandler(backend, Options{}).ServeHTTP(response, protocolRequest(t, "tools/list", nil))
			protocolFailure(t, response, 503, codeInternalError, "")
		})
	}
}

func TestProtocolBoundaryRejectsUnsafeOriginsAndAmbiguousPreflights(t *testing.T) {
	for _, test := range []struct {
		name           string
		origin         []string
		allowedOrigins []string
	}{
		{"opaque origin", []string{"null"}, []string{"https://portal.example"}},
		{"multiple origins", []string{"https://portal.example", "https://portal.example"}, []string{"https://portal.example"}},
		{"credentials in origin", []string{"https://user@portal.example"}, []string{"https://portal.example"}},
		{"origin path", []string{"https://portal.example/"}, []string{"https://portal.example"}},
		{"origin query", []string{"https://portal.example?scope=all"}, []string{"https://portal.example"}},
		{"origin fragment", []string{"https://portal.example#fragment"}, []string{"https://portal.example"}},
		{"origin whitespace", []string{" https://portal.example"}, []string{"https://portal.example"}},
		{"invalid configured origin", []string{"https://portal.example"}, []string{"https://portal.example", "https://portal.example/"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := testBackend(t)
			request := protocolRequest(t, "tools/list", nil)
			request.Header["Origin"] = test.origin
			response := httptest.NewRecorder()
			NewHandler(backend, Options{AllowedOrigins: test.allowedOrigins}).ServeHTTP(response, request)
			protocolFailure(t, response, 403, codeInvalidRequest, "")
			if response.Header().Get("Access-Control-Allow-Origin") != "" || backend.userCalls != 0 {
				t.Fatal("unsafe origin was reflected or authenticated")
			}
		})
	}
	for _, test := range []struct {
		name   string
		mutate func(*http.Request)
	}{
		{"missing origin", func(r *http.Request) { r.Header.Del("Origin") }},
		{"missing requested method", func(r *http.Request) { r.Header.Del("Access-Control-Request-Method") }},
		{"non POST request", func(r *http.Request) { r.Header.Set("Access-Control-Request-Method", "DELETE") }},
		{"multiple header lists", func(r *http.Request) { r.Header.Add("Access-Control-Request-Headers", "authorization") }},
		{"empty header element", func(r *http.Request) { r.Header.Set("Access-Control-Request-Headers", "accept,,content-type") }},
		{"duplicate header name", func(r *http.Request) { r.Header.Set("Access-Control-Request-Headers", "Accept, aCcEpT") }},
		{"non ASCII header name", func(r *http.Request) { r.Header.Set("Access-Control-Request-Headers", "证据") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := testBackend(t)
			request := httptest.NewRequest(http.MethodOptions, "/mcp", nil)
			request.Header.Set("Origin", "https://PORTAL.example")
			request.Header.Set("Access-Control-Request-Method", "POST")
			request.Header.Set("Access-Control-Request-Headers", "accept, authorization")
			test.mutate(request)
			response := httptest.NewRecorder()
			NewHandler(backend, Options{AllowedOrigins: []string{"https://portal.example"}}).ServeHTTP(response, request)
			protocolFailure(t, response, 400, codeInvalidParams, "")
			if backend.userCalls != 0 || response.Header().Get("Access-Control-Allow-Methods") != "" {
				t.Fatal("invalid preflight advertised permission or reached authentication")
			}
		})
	}
	t.Run("canonical origin and all permitted headers", func(t *testing.T) {
		request := httptest.NewRequest(http.MethodOptions, "/mcp", nil)
		request.Header.Set("Origin", "https://PORTAL.example")
		request.Header.Set("Access-Control-Request-Method", "POST")
		request.Header.Set("Access-Control-Request-Headers", "accept, authorization, content-type, mcp-method, mcp-name, mcp-protocol-version")
		response := httptest.NewRecorder()
		NewHandler(testBackend(t), Options{AllowedOrigins: []string{"https://portal.example"}}).ServeHTTP(response, request)
		if response.Code != 204 || response.Body.Len() != 0 || response.Header().Get("Access-Control-Allow-Origin") != "https://portal.example" ||
			response.Header().Get("Access-Control-Allow-Methods") != "POST" || response.Header().Get("Access-Control-Allow-Credentials") != "true" {
			t.Fatalf("valid preflight response status=%d", response.Code)
		}
		vary := strings.Join(response.Header().Values("Vary"), ",")
		for _, field := range []string{"Origin", "Access-Control-Request-Method", "Access-Control-Request-Headers"} {
			if !strings.Contains(vary, field) {
				t.Fatalf("preflight caching does not vary on %s", field)
			}
		}
	})
}
