// File metadata (manifest mirror):
// Purpose: Options configures the HTTP surface. Related `httpapi` operations include Handler, login, session, logout.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-27
// Revision: r7
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"

	"contractaudit/internal/fault"
)

func readJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return fault.TooLarge("请求正文超过 1MB")
		}
		return fault.Invalid("请求格式不正确")
	}
	raw = bytes.TrimSpace(raw)
	// All API write contracts require exactly one object (use {} for no fields).
	if len(raw) == 0 || raw[0] != '{' {
		return fault.Invalid("请求正文必须是一个 JSON 对象")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fault.Invalid("请求格式不正确")
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return fault.Invalid("请求格式不正确")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeErr(w http.ResponseWriter, err error) {
	var fe *fault.Error
	if errors.As(err, &fe) {
		body := map[string]any{"code": fe.Code, "message": fe.Message, "retryable": fe.Retryable}
		if len(fe.NextActions) > 0 {
			body["next_actions"] = fe.NextActions
		}
		writeJSON(w, fe.Status, map[string]any{"error": body})
		return
	}
	log.Printf("request failed: %v", err)
	writeJSON(w, http.StatusInternalServerError, map[string]any{
		"error": map[string]any{"code": "internal", "message": "审查服务暂时不能完成这个操作", "retryable": true},
	})
}

// cors applies the same origin boundary to browser writes and CORS responses.
// The configured origins are external browser origins, not proxy headers.
func cors(origins []string, secureCookies bool, next http.Handler) http.Handler {
	allow := make(map[string]struct{}, len(origins))
	invalidOrigins := false
	for _, raw := range origins {
		if origin, ok := browserOrigin(raw, false); ok {
			allow[origin] = struct{}{}
		} else {
			invalidOrigins = true
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Origin")
		ownOrigin := directRequestOrigin(r, secureCookies)
		trusted := func(origin string) bool {
			if invalidOrigins {
				return false
			}
			_, configured := allow[origin]
			return configured || ownOrigin != "" && origin == ownOrigin
		}

		values := r.Header.Values("Origin")
		allowed := false
		if len(values) == 1 {
			if origin, ok := browserOrigin(values[0], false); ok {
				allowed = trusted(origin)
			}
		}
		unsafe := r.Method != http.MethodGet && r.Method != http.MethodHead
		if unsafe && (len(values) > 0 && !allowed || len(values) == 0 && !originlessWriteAllowed(r, trusted)) {
			if _, e := r.Cookie(sessionCookie); e == nil {
				writeErr(w, fault.New(403, "csrf_invalid", "命令来源校验无效"))
				return
			}
			if _, e := r.Cookie("admin_session"); e == nil {
				writeErr(w, fault.New(403, "csrf_invalid", "命令来源校验无效"))
				return
			}
			writeErr(w, fault.Forbidden("请求来源不在允许列表内"))
			return
		}
		if allowed {
			w.Header().Set("Access-Control-Allow-Origin", values[0])
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Idempotency-Key, Last-Event-ID, X-Context-Version, X-CSRF-Token")
			w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, PUT, DELETE, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func heading(text string, n int) string {
	line, _, _ := strings.Cut(text, "\n")
	line = strings.TrimSpace(line)
	rs := []rune(line)
	if len(rs) > 40 {
		return string(rs[:40]) + "…"
	}
	if line == "" {
		return "段落 " + strconv.Itoa(n)
	}
	return line
}
