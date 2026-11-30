// File metadata (manifest mirror):
// Purpose: Session lifecycle handlers: login, session, logout, settings, and session cookie helpers.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
)

func (h *handler) login(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Audience string `json:"audience"`
	}
	if err := readJSON(w, r, &body); err != nil {
		writeErr(w, err)
		return
	}
	audience, err := validAudience(body.Audience)
	if err != nil {
		writeErr(w, err)
		return
	}
	username := strings.TrimSpace(body.Username)
	source := loginSource(r)
	if !h.loginCounter.allowed(source, username) {
		// A lockout answers exactly like any other failed login so a
		// throttled guess never confirms that a username exists.
		writeErr(w, fault.Unauthenticated("账号或密码不正确"))
		return
	}
	var token string
	var user accounts.User
	if audience == "client" {
		token, user, err = h.store.Login(username, body.Password)
	} else {
		var authenticated bool
		user, authenticated = accounts.Authenticate(username, body.Password)
		if !authenticated {
			h.loginCounter.recordFailure(source, username)
			writeErr(w, fault.Unauthenticated("账号或密码不正确"))
			return
		}
		h.loginCounter.recordSuccess(username)
		if user.Role != "admin" {
			writeErr(w, fault.Forbidden("需要平台管理权限"))
			return
		}
		token, err = h.store.EstablishSession(user, audience)
	}
	if err != nil {
		// store.Login reports a failed credential check as unauthenticated;
		// only that counts against the budget, session establishment errors
		// do not.
		var faultErr *fault.Error
		if errors.As(err, &faultErr) && faultErr.Code == "unauthenticated" {
			h.loginCounter.recordFailure(source, username)
		}
		writeErr(w, err)
		return
	}
	h.setSessionCookie(w, r, token, audience, 7*24*3600)
	user, _, err = h.authenticateSession(r.Context(), token)
	if err != nil {
		writeErr(w, err)
		return
	}
	result, err := h.sessionJSON(user, audience)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *handler) session(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	audience, err := validAudience(r.URL.Query().Get("audience"))
	if err != nil {
		writeErr(w, err)
		return
	}
	user, ok := h.actorForAudience(w, r, audience)
	if !ok {
		return
	}
	result, err := h.sessionJSON(user, audience)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *handler) logout(w http.ResponseWriter, r *http.Request) {
	audience, err := validAudience(r.URL.Query().Get("audience"))
	if err != nil {
		writeErr(w, err)
		return
	}
	if err := h.store.LogoutContext(r.Context(), audienceCookieValue(r, audience)); err != nil {
		writeErr(w, err)
		return
	}
	h.setSessionCookie(w, r, "", audience, -1)
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) settings(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	h.settingsForUser(w, r, user)
}

func (h *handler) settingsForUser(w http.ResponseWriter, r *http.Request, user accounts.User) {
	users := accounts.List()
	out := make([]map[string]string, 0, len(users))
	for _, candidate := range users {
		if candidate.Enabled && accounts.Tenant(candidate) == accounts.Tenant(user) {
			out = append(out, actorJSON(candidate))
		}
	}
	status, label := "unreachable", "未配置审查模型"
	if h.store.ReadOnly() {
		if h.models != nil {
			status, label = "unknown", "只读维护，未探测模型："+h.models.Name()+" / "+h.models.OCRName()
		}
	} else if configuredStatus, configuredLabel, handled := h.llmEndpointStatus(r.Context()); handled {
		status, label = configuredStatus, configuredLabel
	} else if h.models != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		status, label = h.models.Reachable(ctx)
	}
	connectors := h.externalConnectorInfo
	if connectors == nil {
		connectors = []OperatorConnectorInfo{}
	}
	body := map[string]any{
		"model":            map[string]string{"status": status, "label": label},
		"queue":            map[string]any{"depth": nil, "oldest_wait_ms": nil},
		"redaction_policy": "原文只返回给已登录且能看到该案件的人。审查和图片转写会把正文或图片发给已配置的本地模型，密钥不返回给浏览器。",
		"users":            out,
		"operator_audit":   map[string]any{"enabled": h.operatorAuditEnabled, "connectors": connectors},
	}
	if user.Role == "admin" {
		metadata, err := h.store.OperationalMetadata(user)
		if err != nil {
			writeErr(w, err)
			return
		}
		body["execution"] = metadata
	}
	writeJSON(w, http.StatusOK, body)
}

func (h *handler) actor(w http.ResponseWriter, r *http.Request) (accounts.User, bool) {
	return h.actorForAudience(w, r, "client")
}

func sessionCookieOf(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: maxAge,
	}
}

func actorJSON(user accounts.User) map[string]string {
	return map[string]string{"id": user.ID, "display_name": user.DisplayName, "role": user.Role, "tenant_id": accounts.Tenant(user), "org_id": user.OrgID}
}

// cors applies the same origin boundary to browser writes and CORS responses.
// The configured origins are external browser origins, not proxy headers.
