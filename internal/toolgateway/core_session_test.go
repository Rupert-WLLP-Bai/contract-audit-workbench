// File metadata (manifest mirror):
// Purpose: 实现 `TestCoreSessionResolverRebuildsMembershipProjectionFromAuthenticatedResponse` 等具体接口与边界逻辑，供 internal/toolgateway 的调用方使用。
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-02
// Updated: 2026-11-28
// Revision: r2
// Copyright: See LICENSE
// End file metadata.

package toolgateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"contractaudit/internal/operationauthority"
)

func TestCoreSessionResolverRebuildsMembershipProjectionFromAuthenticatedResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != operationauthority.SessionAuthorityPath || r.Header.Get("Authorization") != "Bearer opaque-session-token" {
			t.Errorf("Core authority request method=%q path=%q authorization=%q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(operationauthority.SessionProjection{
			Audience: "client", MembershipBound: true, ActorID: "actor", DisplayName: "Directory label",
			Role: "reviewer", TenantID: "database-tenant", OrgID: "database-org", Enabled: true,
			Issuer: "https://issuer.example", Subject: "subject", PrincipalID: "principal-id",
			MembershipID: "membership-id", ContextVersion: "42", CSRFToken: "csrf",
			AuthorityRevision: "revision", TenantName: "Tenant", OrgName: "Organization",
		})
	}))
	defer server.Close()
	resolver, err := operationauthority.NewClientSessionResolver(server.URL, "", "test", true, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	user, audience, err := resolver.AuthenticateSession(context.Background(), "opaque-session-token")
	if err != nil {
		t.Fatal(err)
	}
	if audience != "client" || !user.HasResolvedMembership() || user.TenantID != "database-tenant" || user.Role != "reviewer" ||
		user.PrincipalID != "principal-id" || user.MembershipID != "membership-id" {
		t.Fatalf("authenticated Core projection was not reconstructed: audience=%q user=%+v", audience, user)
	}
	proof, ok := user.CommandAuthority()
	if !ok || proof.SessionDigest != "sha256:00f5c39025967a24e513257fc3a8572166ddddaa08809f00fd260414df28ba9f" ||
		proof.ContextVersion != "42" || proof.CSRFToken != "csrf" || proof.Revision != "revision" ||
		proof.TenantName != "Tenant" || proof.OrgName != "Organization" {
		t.Fatal("authenticated Core projection did not restore exact command authority")
	}
}

func TestCoreSessionResolverKeepsToolAudienceClientOnly(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(operationauthority.SessionProjection{
			Audience: "admin", ActorID: "actor", Role: "admin", TenantID: "tenant", OrgID: "org", Enabled: true,
		})
	}))
	defer server.Close()
	clientOnly, err := operationauthority.NewClientSessionResolver(server.URL, "", "test", true, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	clientAndAdmin, err := operationauthority.NewSessionResolver(server.URL, "", "test", true, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := clientOnly.AuthenticateSession(context.Background(), "opaque-token"); err == nil {
		t.Fatal("Tool Gateway accepted an admin session")
	}
	if user, audience, err := clientAndAdmin.AuthenticateSession(context.Background(), "opaque-token"); err != nil || user.ID != "actor" || audience != "admin" {
		t.Fatalf("shared client/admin resolver refused the admin session: audience=%q error=%v", audience, err)
	}
}
