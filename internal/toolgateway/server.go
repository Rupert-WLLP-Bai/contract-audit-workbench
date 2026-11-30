// File metadata (manifest mirror):
// Purpose: Implements the read-only tool-gateway HTTP/MCP server: validates request size, caller identity and allowed evidence scope before dispatching reads, and rejects mutation or out-of-scope tool calls.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-30
// Revision: r5
// Copyright: See LICENSE
// End file metadata.

package toolgateway

import (
	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"

	toolwire "contractaudit/internal/toolcontract/wire"
)

const serverInfoKey = "io.modelcontextprotocol/serverInfo"

const (
	codeParseError          = -32700
	codeInvalidRequest      = -32600
	codeMethodNotFound      = -32601
	codeInvalidParams       = -32602
	codeInternalError       = -32603
	codeHeaderMismatch      = -32020
	codeUnauthenticated     = -32021
	codeUnsupportedProtocol = -32022
	serverName              = "contract-audit-toolgateway"
	serverVersion           = "1.0.0"
)

type handler struct {
	store                Backend
	allowedOrigins       map[string]struct{}
	invalidOriginOptions bool
	workerCredential     string
}

type rpcRequest struct {
	id      json.RawMessage
	method  string
	params  map[string]json.RawMessage
	version string
}

type rpcFailure struct {
	status  int
	code    int
	message string
	data    any
}

type rpcContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type toolCallResult struct {
	ResultType string       `json:"resultType"`
	Content    []rpcContent `json:"content"`
	IsError    bool         `json:"isError"`
}

func newHandler(st Backend, opts Options) *handler {
	h := &handler{
		store: st, allowedOrigins: make(map[string]struct{}, len(opts.AllowedOrigins)),
		workerCredential: opts.WorkerCredential,
	}
	for _, origin := range opts.AllowedOrigins {
		canonical, ok := canonicalOrigin(origin)
		if !ok {
			h.invalidOriginOptions = true
			continue
		}
		h.allowedOrigins[canonical] = struct{}{}
	}
	return h
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !h.originAllowed(r) {
		h.writeFailure(w, nil, &rpcFailure{status: http.StatusForbidden, code: codeInvalidRequest, message: "Origin is not allowed."})
		return
	}
	h.setCORS(w, r)
	if r.Method == http.MethodOptions {
		h.handlePreflight(w, r)
		return
	}
	if failure := validateHTTPRequest(r); failure != nil {
		if failure.status == http.StatusMethodNotAllowed {
			w.Header().Set("Allow", "POST, OPTIONS")
		}
		h.writeFailure(w, nil, failure)
		return
	}
	request, failure := h.readAndParseRequest(w, r)
	if failure != nil {
		h.writeFailure(w, request.id, failure)
		return
	}
	h.handleParsedRequest(w, r, request)
}

func validateHTTPRequest(r *http.Request) *rpcFailure {
	if r.Method != http.MethodPost {
		return &rpcFailure{status: http.StatusMethodNotAllowed, code: codeInvalidRequest, message: "Only HTTP POST is supported."}
	}
	if hasHeader(r.Header, "MCP-Session-Id") {
		return &rpcFailure{status: http.StatusBadRequest, code: codeInvalidRequest, message: "Protocol sessions are not supported."}
	}
	if hasHeader(r.Header, "Content-Encoding") {
		return &rpcFailure{status: http.StatusUnsupportedMediaType, code: codeInvalidRequest, message: "Content-Encoding is not supported."}
	}
	contentType, contentTypeOK := oneHeader(r.Header, "Content-Type")
	if !contentTypeOK || !isJSONContentType(contentType) {
		return &rpcFailure{status: http.StatusUnsupportedMediaType, code: codeInvalidRequest, message: "Content-Type must be application/json."}
	}
	if !acceptsJSONAndSSE(r.Header.Values("Accept")) {
		return &rpcFailure{status: http.StatusNotAcceptable, code: codeInvalidRequest, message: "Accept must include application/json and text/event-stream."}
	}
	return nil
}

func (h *handler) readAndParseRequest(w http.ResponseWriter, r *http.Request) (rpcRequest, *rpcFailure) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return rpcRequest{}, &rpcFailure{status: http.StatusRequestEntityTooLarge, code: codeInvalidRequest, message: "Request body exceeds the configured limit."}
		}
		return rpcRequest{}, &rpcFailure{status: http.StatusBadRequest, code: codeParseError, message: "Request body could not be read."}
	}
	request, failure := parseRequest(body)
	if failure != nil {
		return request, failure
	}
	request.version, failure = validateRequestMetadata(request.params)
	if failure != nil {
		return request, failure
	}
	return request, nil
}

func (h *handler) handleParsedRequest(w http.ResponseWriter, r *http.Request, request rpcRequest) {
	if failure := validateMirroredHeaders(r.Header, request); failure != nil {
		h.writeFailure(w, request.id, failure)
		return
	}
	if request.version != toolwire.MCPProtocolVersion {
		h.writeFailure(w, request.id, &rpcFailure{
			status: http.StatusBadRequest, code: codeUnsupportedProtocol, message: "Unsupported protocol version.",
			data: map[string]any{"supported": []string{toolwire.MCPProtocolVersion}, "requested": request.version},
		})
		return
	}
	if request.method == "initialize" {
		h.writeFailure(w, request.id, &rpcFailure{status: http.StatusNotFound, code: codeMethodNotFound, message: "Method not found."})
		return
	}
	h.dispatchRequest(w, r, request)
}

func validateMirroredHeaders(header http.Header, request rpcRequest) *rpcFailure {
	protocolHeader, ok := oneHeader(header, "MCP-Protocol-Version")
	if !ok {
		return headerMismatch("MCP-Protocol-Version")
	}
	methodHeader, ok := oneHeader(header, "Mcp-Method")
	if !ok || methodHeader != request.method {
		return headerMismatch("Mcp-Method")
	}
	if protocolHeader != request.version {
		return headerMismatch("MCP-Protocol-Version")
	}
	if failure := validateMirroredToolName(header, request); failure != nil {
		return failure
	}
	return nil
}

func validateMirroredToolName(header http.Header, request rpcRequest) *rpcFailure {
	if request.method != "tools/call" {
		if hasHeader(header, "Mcp-Name") {
			return headerMismatch("Mcp-Name")
		}
		return nil
	}
	name, err := stringField(request.params, "name")
	if err != nil {
		return invalidParams("tools/call requires a tool name.")
	}
	headerName, ok := oneHeader(header, "Mcp-Name")
	if !ok || !mirroredToolNameMatches(headerName, name) {
		return headerMismatch("Mcp-Name")
	}
	return nil
}

func (h *handler) dispatchRequest(w http.ResponseWriter, r *http.Request, request rpcRequest) {
	user, workerContext, workerCall, failure := h.authorizeRequest(r, request)
	if failure != nil {
		h.writeFailure(w, request.id, failure)
		return
	}
	h.dispatchAuthorizedRequest(w, r, request, user, workerContext, workerCall)
}

func (h *handler) authorizeRequest(r *http.Request, request rpcRequest) (accounts.User, string, bool, *rpcFailure) {
	if err := r.Context().Err(); err != nil {
		return accounts.User{}, "", false, storeFailure(r.Context(), err)
	}
	user, workerContext, workerCall, failure := h.authorizeRequestIdentity(r, request)
	if failure != nil {
		return accounts.User{}, "", false, failure
	}
	if err := r.Context().Err(); err != nil {
		return accounts.User{}, "", false, storeFailure(r.Context(), err)
	}
	return user, workerContext, workerCall, nil
}

func (h *handler) authorizeRequestIdentity(r *http.Request, request rpcRequest) (accounts.User, string, bool, *rpcFailure) {
	// A durable worker presents its job claim instead of a browser session. The
	// claim header never arrives from outside: the edge strips every X-Contract-*
	// header, and the credential is a service-pair secret rather than a user
	// session. A worker may only call the read-only tool, never list or discover.
	workerContext, workerCall := "", false
	if values := r.Header.Values("X-Contract-Job-Context"); len(values) > 0 {
		if len(values) != 1 || values[0] == "" || request.method != "tools/call" {
			return accounts.User{}, "", false, unauthorizedFailure()
		}
		workerContext, workerCall = values[0], true
	}
	var user accounts.User
	if workerCall {
		if failure := h.authorizeWorkerCall(r); failure != nil {
			return accounts.User{}, "", false, failure
		}
	} else {
		var failure *rpcFailure
		user, failure = h.authenticate(r)
		if failure != nil {
			return accounts.User{}, "", false, failure
		}
	}
	return user, workerContext, workerCall, nil
}

func (h *handler) dispatchAuthorizedRequest(w http.ResponseWriter, r *http.Request, request rpcRequest, user accounts.User, workerContext string, workerCall bool) {
	if h.dispatchReadMethod(w, request, user) {
		return
	}
	if request.method == "tools/call" {
		h.dispatchToolCall(w, r, request, user, workerContext, workerCall)
		return
	}
	h.writeFailure(w, request.id, &rpcFailure{status: http.StatusNotFound, code: codeMethodNotFound, message: "Method not found."})
}

func (h *handler) dispatchReadMethod(w http.ResponseWriter, request rpcRequest, user accounts.User) bool {
	switch request.method {
	case "server/discover":
		if failure := validateParams(request.params, "_meta"); failure != nil {
			h.writeFailure(w, request.id, failure)
			return true
		}
		h.writeResult(w, request.id, discoverResult())
		return true
	case "tools/list":
		if failure := validateParams(request.params, "_meta", "cursor"); failure != nil {
			h.writeFailure(w, request.id, failure)
			return true
		}
		if raw, exists := request.params["cursor"]; exists {
			cursor, err := unmarshalString(raw)
			if err != nil || cursor != "" {
				h.writeFailure(w, request.id, invalidParams("This server exposes one unpaginated tool."))
				return true
			}
		}
		h.writeResult(w, request.id, toolsListResult(hasReadGrant(user)))
		return true
	}
	return false
}

func (h *handler) dispatchToolCall(w http.ResponseWriter, r *http.Request, request rpcRequest, user accounts.User, workerContext string, workerCall bool) {
	if failure := validateParams(request.params, "_meta", "name", "arguments"); failure != nil {
		h.writeFailure(w, request.id, failure)
		return
	}
	name, _ := stringField(request.params, "name")
	if name != toolwire.FrozenEvidenceToolName {
		h.writeFailure(w, request.id, invalidParams("Unknown tool."))
		return
	}
	args, failure := parseToolArguments(request.params["arguments"])
	if failure != nil {
		h.writeFailure(w, request.id, failure)
		return
	}
	if failure := requireBackend(h.store); failure != nil {
		h.writeFailure(w, request.id, failure)
		return
	}
	result, failure := h.executeToolCall(r, user, workerContext, workerCall, args)
	if failure != nil {
		h.writeFailure(w, request.id, failure)
		return
	}
	h.writeResult(w, request.id, toolCallResult{
		ResultType: "complete",
		Content:    []rpcContent{{Type: "text", Text: string(result)}},
		IsError:    false,
	})
}

func (h *handler) executeToolCall(r *http.Request, user accounts.User, workerContext string, workerCall bool, args toolArguments) ([]byte, *rpcFailure) {
	if workerCall {
		return h.callFrozenEvidenceForWorker(r.Context(), workerContext, args)
	}
	return h.callFrozenEvidence(r.Context(), user, args)
}

func (h *handler) authenticate(r *http.Request) (accounts.User, *rpcFailure) {
	if failure := requireBackend(h.store); failure != nil {
		return accounts.User{}, failure
	}
	token, ok := requestToken(r)
	if !ok {
		return accounts.User{}, unauthorizedFailure()
	}
	user, audience, err := h.store.AuthenticateSession(r.Context(), token)
	if err != nil {
		return accounts.User{}, authenticationFailure(err)
	}
	if user.ID == "" || !user.Enabled {
		return accounts.User{}, unauthorizedFailure()
	}
	if audience != "client" {
		return accounts.User{}, unauthorizedFailure()
	}
	return bindAuthenticatedUser(user)
}

func authenticationFailure(err error) *rpcFailure {
	var public *fault.Error
	if errors.As(err, &public) {
		if public.Status == http.StatusUnauthorized {
			return unauthorizedFailure()
		}
		return storeFailure(nil, err)
	}
	return &rpcFailure{status: http.StatusServiceUnavailable, code: codeInternalError, message: "Authentication service is unavailable."}
}

func bindAuthenticatedUser(user accounts.User) (accounts.User, *rpcFailure) {
	current, ok := accounts.ByID(user.ID)
	if !ok || !current.Enabled || current.ID != user.ID {
		return accounts.User{}, unauthorizedFailure()
	}
	if user.HasResolvedMembership() {
		// PostgreSQL supplied the tenant membership and grants. The directory is
		// only an additional identity/enabled check; it must not replace that
		// authoritative projection with its legacy tenant and role fields.
		if current.Issuer != user.Issuer || current.Subject != user.Subject || user.Issuer == "" || user.Subject == "" {
			return accounts.User{}, unauthorizedFailure()
		}
		if accounts.Tenant(user) == "" {
			return accounts.User{}, unauthorizedFailure()
		}
		return user, nil
	}
	if user.TenantID != "" && user.TenantID != current.TenantID {
		return accounts.User{}, unauthorizedFailure()
	}
	if user.OrgID != "" && user.OrgID != current.OrgID {
		return accounts.User{}, unauthorizedFailure()
	}
	if accounts.Tenant(current) == "" {
		return accounts.User{}, unauthorizedFailure()
	}
	return current, nil
}

func requestToken(r *http.Request) (string, bool) {
	cookieToken, ok := requestCookieToken(r)
	if !ok {
		return "", false
	}
	bearer, ok := requestBearerToken(r)
	if !ok {
		return "", false
	}
	if cookieToken != "" && bearer != "" && cookieToken != bearer {
		return "", false
	}
	token := bearer
	if token == "" {
		token = cookieToken
	}
	if token == "" || !safeToken(token) {
		return "", false
	}
	return token, true
}

func requestCookieToken(r *http.Request) (string, bool) {
	var token string
	foundSession := false
	for _, cookie := range r.Cookies() {
		if cookie.Name != "session" {
			continue
		}
		if foundSession {
			return "", false
		}
		foundSession = true
		token = cookie.Value
	}
	if len(token) > 4096 {
		return "", false
	}
	return token, true
}

func requestBearerToken(r *http.Request) (string, bool) {
	authorization := r.Header.Values("Authorization")
	if len(authorization) > 1 {
		return "", false
	}
	if len(authorization) == 0 {
		return "", true
	}
	parts := strings.Fields(authorization[0])
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" || len(parts[1]) > 4096 {
		return "", false
	}
	return parts[1], true
}

func safeToken(value string) bool {
	for i := range value {
		if value[i] < 0x21 || value[i] > 0x7e {
			return false
		}
	}
	return true
}

func requireBackend(st Backend) *rpcFailure {
	if st == nil {
		return &rpcFailure{status: http.StatusServiceUnavailable, code: codeInternalError, message: "Gateway storage is unavailable."}
	}
	value := reflect.ValueOf(st)
	if (value.Kind() == reflect.Ptr || value.Kind() == reflect.Interface || value.Kind() == reflect.Map || value.Kind() == reflect.Slice || value.Kind() == reflect.Func) && value.IsNil() {
		return &rpcFailure{status: http.StatusServiceUnavailable, code: codeInternalError, message: "Gateway storage is unavailable."}
	}
	return nil
}
