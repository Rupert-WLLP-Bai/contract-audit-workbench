// File metadata (manifest mirror):
// Purpose: Implements the gateway's HTTP request serving and routing: the unified probe surface, bounded route templates, route classification, and edge error responses. Related `gateway` operations include Handler, RouteTemplate, ServeHTTP, route, classify, stripForgedHeaders.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-26
// Updated: 2026-11-26
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package gateway

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"contractaudit/internal/httpapi"
)

// Handler mounts the unified probe surface next to the proxy. A request is
// rejected before ServeMux canonicalization, so a traversal or an encoded
// separator can never be rewritten into a different route.
func (g *Gateway) Handler() http.Handler {
	mux := http.NewServeMux()
	httpapi.MountHealth(mux, g.Ready)
	mux.Handle("/", g)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := httpapi.RouteSegments(r.URL.EscapedPath()); !ok {
			http.NotFound(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// RouteTemplate renders the bounded route template the HTTP boundary records
// for one proxied request: route words stay literal and every identity segment
// becomes a {id} placeholder, so the RED metric series cannot grow with the
// number of cases, documents, reviews, or findings. The proxy never records
// the raw path anywhere: the owning service's own boundary logs the template,
// and durable audit events carry the identifiers.
func RouteTemplate(path string) string {
	segments, ok := httpapi.RouteSegments(path)
	if !ok {
		return "unmatched"
	}
	for i, segment := range segments {
		if idLikeSegment(segment) {
			segments[i] = "{id}"
		}
	}
	template := "/" + strings.Join(segments, "/")
	if len(template) > 128 {
		return "unmatched"
	}
	return template
}

// idLikeSegment decides whether one decoded path segment is an identity rather
// than a route word. Identifiers in this repository are underscore-prefixed
// random hex strings or bare hex, so any segment containing an underscore, or
// one made entirely of hex or decimal characters, is treated as an identity.
// A false positive can only rename a bounded series bucket; it can never make
// a series grow with business data.
func idLikeSegment(segment string) bool {
	if segment == "" {
		return false
	}
	if strings.Contains(segment, "_") {
		return true
	}
	hasHexOrDigit := false
	for _, c := range segment {
		if c >= '0' && c <= '9' {
			hasHexOrDigit = true
			continue
		}
		if (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
		hasHexOrDigit = true
	}
	return hasHexOrDigit && len(segment) >= 6
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.EscapedPath()
	segments, ok := httpapi.RouteSegments(path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	upstream, ok := g.route(r.Method, path, segments)
	if !ok {
		http.NotFound(w, r)
		return
	}
	g.serveRoutedRequest(w, r, upstream, segments)
}

func (g *Gateway) serveRoutedRequest(w http.ResponseWriter, r *http.Request, upstream *upstream, segments []string) {
	// The concurrency budget covers every proxied request, including a stream
	// that stays open: a bounded gateway is worth more than an unbounded one.
	select {
	case g.inflight <- struct{}{}:
		defer func() { <-g.inflight }()
	default:
		writeGatewayError(w, http.StatusServiceUnavailable, "gateway_busy")
		return
	}
	class := classify(upstream.role, r.Method, segments)
	switch class {
	case classUpload:
		select {
		case g.uploads <- struct{}{}:
			defer func() { <-g.uploads }()
		default:
			writeGatewayError(w, http.StatusServiceUnavailable, "gateway_busy")
			return
		}
		// The upload is streamed, never buffered, and bounded in bytes, in
		// concurrency, and in wall time. The read deadline is what actually
		// unblocks a client that stops writing; the request context alone cannot
		// interrupt a socket read. A request that exceeds a bound is terminated;
		// the gateway never re-sends a POST.
		r.Body = http.MaxBytesReader(w, r.Body, g.maxUploadBytes)
		ctx, cancel := context.WithTimeout(r.Context(), g.uploadTimeout)
		defer cancel()
		setReadDeadline(w, g.uploadTimeout)
		upstream.serve(r.Method, classUpload, w, r.WithContext(ctx))
	case classStream:
		// A stream has no read or write deadline and no overall timeout: the
		// response is a long-lived event feed, and only its connect and header
		// phases are bounded by the transport.
		upstream.serve(r.Method, classStream, w, r)
	default:
		ctx, cancel := context.WithTimeout(r.Context(), g.requestTimeout)
		defer cancel()
		setReadDeadline(w, g.requestTimeout)
		upstream.serve(r.Method, classRequest, w, r.WithContext(ctx))
	}
}

// setReadDeadline bounds the remaining client-side read for the handler. It is
// best effort: a ResponseWriter that does not support deadlines leaves the
// request context deadline as the only bound.
func setReadDeadline(w http.ResponseWriter, timeout time.Duration) {
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(timeout))
}

// route selects the single owning service for one decoded request.
func (g *Gateway) route(method, path string, segments []string) (*upstream, bool) {
	if path == "/mcp" {
		// Only the MCP endpoint itself is public, and only for the two methods
		// the frozen profile defines. Internal paths are never prefix-routed.
		if method != http.MethodPost && method != http.MethodOptions {
			return nil, false
		}
		return g.upstreamFor("tool")
	}
	for _, role := range []string{"core", "document", "execution"} {
		if httpapi.OperationOwnedBy(role, method, path) {
			return g.upstreamFor(role)
		}
	}
	return nil, false
}

func (g *Gateway) upstreamFor(role string) (*upstream, bool) {
	for _, upstream := range g.upstreams {
		if upstream.role == role {
			return upstream, true
		}
	}
	return nil, false
}

// classify keeps in step with OperationOwnedBy and reads the same decoded
// segments, so an escaped spelling of a segment (for example %64ocuments) gets
// the same class as its literal form. Document uploads and Core intake uploads
// stream a request body; only the review event feed and the stored original are
// long-lived responses.
func classify(role, method string, segments []string) class {
	if isUploadRequest(role, method, segments) {
		return classUpload
	}
	if isStreamRequest(role, method, segments) {
		return classStream
	}
	return classRequest
}

func isUploadRequest(role, method string, s []string) bool {
	if method != http.MethodPost {
		return false
	}
	if role == "document" && len(s) == 4 && s[0] == "api" && s[1] == "cases" && s[3] == "documents" {
		return true
	}
	return role == "core" && len(s) == 2 && s[0] == "api" && s[1] == "intakes"
}

func isStreamRequest(role, method string, s []string) bool {
	if method != http.MethodGet || len(s) != 6 || s[0] != "api" || s[1] != "cases" {
		return false
	}
	return isReviewEventRoute(s) || isDocumentOriginalRoute(role, s)
}

func isReviewEventRoute(s []string) bool { return s[3] == "reviews" && s[5] == "events" }

func isDocumentOriginalRoute(role string, s []string) bool {
	return role == "document" && s[3] == "documents" && s[5] == "original"
}

// stripForgedHeaders removes anything a caller could use to impersonate the
// edge, another service, a proxy, or a delegated actor. Every internal header
// family is removed by prefix, so a new internal header cannot be forgotten
// here; only the gateway's own token is added afterwards.
func stripForgedHeaders(header http.Header) {
	for name := range header {
		canonical := http.CanonicalHeaderKey(name)
		switch canonical {
		case "Forwarded",
			"X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Forwarded-Prefix",
			"X-Real-Ip", "X-Original-Host", "X-Original-Url", "X-Rewrite-Url",
			"X-Http-Method-Override", "X-Method-Override":
			delete(header, name)
			continue
		}
		if strings.HasPrefix(canonical, "X-Contract-") || strings.HasPrefix(canonical, "X-Audit-") {
			delete(header, name)
		}
	}
}

func proxyError(w http.ResponseWriter, r *http.Request, err error) {
	var tooLarge *http.MaxBytesError
	// A socket read deadline may cancel the parent before the context timer runs.
	deadline, hasDeadline := r.Context().Deadline()
	switch {
	case errors.As(err, &tooLarge):
		writeGatewayError(w, http.StatusRequestEntityTooLarge, "request_body_too_large")
	case errors.Is(err, errNoHealthyReplica):
		writeGatewayError(w, http.StatusServiceUnavailable, "upstream_unavailable")
	case errors.Is(err, context.DeadlineExceeded) || hasDeadline && !time.Now().Before(deadline):
		writeGatewayError(w, http.StatusGatewayTimeout, "upstream_timeout")
	default:
		writeGatewayError(w, http.StatusBadGateway, "upstream_unavailable")
	}
}

// writeGatewayError answers with a stable, non-identifying error body: a
// failure at the edge never repeats an upstream message, a credential, or a
// vendor error.
func writeGatewayError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, `{"error":"`+code+`","code":"`+code+`"}`)
}
