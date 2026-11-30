// File metadata (manifest mirror):
// Purpose: URL path decoding and the shared service operation ownership contract: RouteSegments, OperationOwnedBy, routeOwned, and the top-level route table.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"net/http"
	"net/url"
	"strings"
)

// RouteSegments decodes one escaped URL path into its segments. It reports
// false when the path is not an unambiguous single-decoding route: a relative
// path, an empty or dot segment, an encoded path separator, a control
// character, an invalid escape, or a trailing slash. The edge gateway and the
// per-service filter read the same segments, so an escaped spelling of a
// literal segment cannot change which service owns an operation or how the
// gateway classifies it.
func RouteSegments(path string) ([]string, bool) {
	if !strings.HasPrefix(path, "/") || strings.HasSuffix(path, "/") {
		return nil, false
	}
	parts := strings.Split(path[1:], "/")
	for i, part := range parts {
		decoded, ok := decodeRouteSegment(part)
		if !ok {
			return nil, false
		}
		parts[i] = decoded
	}
	return parts, true
}

func decodeRouteSegment(part string) (string, bool) {
	decoded, err := url.PathUnescape(part)
	if err != nil || decoded == "" || decoded == "." || decoded == ".." || strings.ContainsAny(decoded, "/\\") {
		return "", false
	}
	for _, r := range decoded {
		if r < 32 || r == 127 {
			return "", false
		}
	}
	return decoded, true
}

// OperationOwnedBy is the exact public routing contract shared with the edge.
// path is an escaped URL path. Each segment is decoded once, just like ServeMux.
func OperationOwnedBy(role, method, path string) bool {
	parts, ok := RouteSegments(path)
	if !ok {
		return false
	}
	methods := methodsForRoute(method)
	if len(parts) == 1 && parts[0] == "openapi.json" {
		return role == "core" && methods.read
	}
	if len(parts) < 2 || parts[0] != "api" {
		return false
	}
	return routeOwned(role, methods, parts[1:])
}

type routeMethodSet struct{ read, post, put, delete bool }

func methodsForRoute(method string) routeMethodSet {
	methods := routeMethodSet{read: method == http.MethodGet || method == http.MethodHead,
		post: method == http.MethodPost, put: method == http.MethodPut, delete: method == http.MethodDelete}
	// Preflight remains checked against the exact route; Handler validates origin and headers.
	if method == http.MethodOptions {
		return routeMethodSet{read: true, post: true, put: true, delete: true}
	}
	return methods
}

func routeOwned(role string, methods routeMethodSet, parts []string) bool {
	if len(parts) == 1 {
		return topLevelRoute(role, methods, parts[0])
	}
	if parts[0] == "knowledge" {
		return role == "core" && methods.read && knowledgeRoute(parts)
	}
	if parts[0] == "subjects" {
		return subjectRoute(role, methods, parts)
	}
	if parts[0] == "admin" {
		return adminRoute(role, methods, parts)
	}
	if parts[0] == "auth" {
		return role == "core" && oidcRoute(parts, methods)
	}
	if parts[0] == "support-grants" {
		return role == "core" && (len(parts) == 1 && methods.read || len(parts) == 3 && (parts[2] == "case" && methods.read || (parts[2] == "approve" || parts[2] == "revoke") && methods.post))
	}
	if parts[0] == "approval-tasks" {
		return role == "core" && approvalTaskRoute(methods, parts)
	}
	if parts[0] == "contracts" {
		return contractDraftRoute(role, methods, parts) || contractReferenceRoute(role, methods, parts)
	}
	if parts[0] == "intakes" {
		if role != "core" {
			return false
		}
		if len(parts) == 2 {
			return methods.read
		}
		return len(parts) == 3 && (parts[2] == "continuation" && methods.read || parts[2] == "archive" && methods.post)
	}
	return caseRoute(role, methods, parts)
}

func topLevelRoute(role string, m routeMethodSet, path string) bool {
	rule, exists := topLevelRoutes[path]
	return exists && role == rule.role && routeMethodsMatch(m, rule.methods)
}

type topLevelRouteRule struct {
	role    string
	methods routeMethodSet
}

var topLevelRoutes = map[string]topLevelRouteRule{
	"session":          {role: "core", methods: routeMethodSet{read: true, post: true, delete: true}},
	"settings":         {role: "core", methods: routeMethodSet{read: true}},
	"workbench":        {role: "core", methods: routeMethodSet{read: true}},
	"system-health":    {role: "core", methods: routeMethodSet{read: true}},
	"capability-packs": {role: "core", methods: routeMethodSet{read: true}},
	"templates":        {role: "document", methods: routeMethodSet{read: true}},
	"cases":            {role: "core", methods: routeMethodSet{read: true, post: true}},
	"knowledge":        {role: "core", methods: routeMethodSet{post: true}},
	"subjects":         {role: "core", methods: routeMethodSet{read: true, post: true}},
	"contracts":        {role: "core", methods: routeMethodSet{read: true, post: true}},
	"approval-tasks":   {role: "core", methods: routeMethodSet{read: true}},
	"reminders":        {role: "core", methods: routeMethodSet{read: true}},
	"support-grants":   {role: "core", methods: routeMethodSet{read: true}},
	"intakes":          {role: "core", methods: routeMethodSet{read: true, post: true}},
}

func routeMethodsMatch(got, allowed routeMethodSet) bool {
	return got.read && allowed.read || got.post && allowed.post || got.put && allowed.put || got.delete && allowed.delete
}
