// File metadata (manifest mirror):
// Purpose: Implements request ingress validation for the read-only tool-gateway HTTP/MCP server: CORS origin and preflight checks, JSON-RPC envelope and metadata parsing, and JSON body validation. Related `toolgateway` operations include parseRequest, validateRequestMetadata, validatePreflightRequest, canonicalOrigin.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package toolgateway

import (
	"encoding/json"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

func (h *handler) originAllowed(r *http.Request) bool {
	values := r.Header.Values("Origin")
	if len(values) == 0 {
		return true
	}
	if h.invalidOriginOptions || len(values) != 1 {
		return false
	}
	origin, ok := canonicalOrigin(values[0])
	if !ok {
		return false
	}
	_, allowed := h.allowedOrigins[origin]
	return allowed
}

func (h *handler) setCORS(w http.ResponseWriter, r *http.Request) {
	values := r.Header.Values("Origin")
	if len(values) != 1 {
		return
	}
	origin, ok := canonicalOrigin(values[0])
	if !ok {
		return
	}
	if _, allowed := h.allowedOrigins[origin]; !allowed {
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Allow-Credentials", "true")
	w.Header().Set("Access-Control-Expose-Headers", "MCP-Protocol-Version, Mcp-Method, Mcp-Name")
	w.Header().Add("Vary", "Origin")
}

func (h *handler) handlePreflight(w http.ResponseWriter, r *http.Request) {
	if failure := validatePreflightRequest(r); failure != nil {
		h.writeFailure(w, nil, failure)
		return
	}
	w.Header().Set("Access-Control-Allow-Methods", "POST")
	w.Header().Set("Access-Control-Allow-Headers", "Accept, Authorization, Content-Type, Mcp-Method, Mcp-Name, MCP-Protocol-Version")
	w.Header().Add("Vary", "Access-Control-Request-Method")
	w.Header().Add("Vary", "Access-Control-Request-Headers")
	w.WriteHeader(http.StatusNoContent)
}

func validatePreflightRequest(r *http.Request) *rpcFailure {
	if len(r.Header.Values("Origin")) != 1 {
		return invalidParams("CORS preflight requires one Origin header.")
	}
	method, ok := oneHeader(r.Header, "Access-Control-Request-Method")
	if !ok || method != http.MethodPost {
		return invalidParams("CORS preflight only permits POST.")
	}
	requested := r.Header.Values("Access-Control-Request-Headers")
	if len(requested) > 1 {
		return invalidParams("CORS preflight headers must be provided once.")
	}
	if len(requested) == 1 {
		if failure := validatePreflightHeaderList(requested[0]); failure != nil {
			return failure
		}
	}
	return nil
}

func validatePreflightHeaderList(requested string) *rpcFailure {
	if requested == "" {
		return nil
	}
	var seen uint8
	for remaining := requested; ; {
		separator := strings.IndexByte(remaining, ',')
		header := remaining
		if separator >= 0 {
			header = remaining[:separator]
		}
		header = strings.TrimSpace(header)
		bit, failure := validatePreflightHeader(header, seen)
		if failure != nil {
			return failure
		}
		seen |= bit
		if separator < 0 {
			return nil
		}
		remaining = remaining[separator+1:]
	}
}

func validatePreflightHeader(header string, seen uint8) (uint8, *rpcFailure) {
	if header == "" || !asciiHeaderValue(header) {
		return 0, invalidParams("CORS preflight contains an invalid header name.")
	}
	bit, ok := preflightHeaderBit(header)
	if !ok {
		return 0, invalidParams("CORS preflight requested an unsupported header.")
	}
	if seen&bit != 0 {
		return 0, invalidParams("CORS preflight contains a duplicate header name.")
	}
	return bit, nil
}

func asciiHeaderValue(header string) bool {
	return safeToken(header)
}

func preflightHeaderBit(header string) (uint8, bool) {
	switch {
	case strings.EqualFold(header, "accept"):
		return 1 << 0, true
	case strings.EqualFold(header, "authorization"):
		return 1 << 1, true
	case strings.EqualFold(header, "content-type"):
		return 1 << 2, true
	case strings.EqualFold(header, "mcp-method"):
		return 1 << 3, true
	case strings.EqualFold(header, "mcp-name"):
		return 1 << 4, true
	case strings.EqualFold(header, "mcp-protocol-version"):
		return 1 << 5, true
	default:
		return 0, false
	}
}

func canonicalOrigin(raw string) (string, bool) {
	if raw == "" || raw == "null" || strings.TrimSpace(raw) != raw {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || !validOriginURL(u) {
		return "", false
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host), true
}

func validOriginURL(origin *url.URL) bool {
	return (origin.Scheme == "http" || origin.Scheme == "https") && origin.Host != "" &&
		origin.User == nil && origin.Path == "" && origin.RawQuery == "" && origin.Fragment == ""
}

func isJSONContentType(value string) bool {
	mediaType, params, err := mime.ParseMediaType(value)
	if err != nil || !strings.EqualFold(mediaType, "application/json") {
		return false
	}
	if charset, exists := params["charset"]; exists && !strings.EqualFold(charset, "utf-8") {
		return false
	}
	for key := range params {
		if !strings.EqualFold(key, "charset") {
			return false
		}
	}
	return true
}

func acceptsJSONAndSSE(values []string) bool {
	acceptedJSON, acceptedSSE := false, false
	for _, value := range values {
		for part := range strings.SplitSeq(value, ",") {
			mediaType, ok := acceptableMediaType(part)
			if !ok {
				continue
			}
			switch mediaType {
			case "application/json":
				acceptedJSON = true
			case "text/event-stream":
				acceptedSSE = true
			}
		}
	}
	return acceptedJSON && acceptedSSE
}

func acceptableMediaType(part string) (string, bool) {
	mediaType, params, err := mime.ParseMediaType(strings.TrimSpace(part))
	if err != nil {
		return "", false
	}
	if quality, exists := params["q"]; exists {
		parsedQuality, err := strconv.ParseFloat(quality, 64)
		if err != nil || !(parsedQuality > 0 && parsedQuality <= 1) {
			return "", false
		}
	}
	return strings.ToLower(mediaType), true
}

func parseRequest(body []byte) (rpcRequest, *rpcFailure) {
	fields, failure := decodeRequestFields(body)
	if failure != nil {
		return rpcRequest{}, failure
	}
	if failure := rejectUnsupportedEnvelopeFields(fields); failure != nil {
		return rpcRequest{}, failure
	}
	requestID, method, failure := parseRequestIdentity(fields)
	if failure != nil {
		return rpcRequest{id: requestID}, failure
	}
	params, failure := parseRequestParams(fields)
	if failure != nil {
		return rpcRequest{id: requestID}, failure
	}
	return rpcRequest{id: requestID, method: method, params: params}, nil
}

func decodeRequestFields(body []byte) (map[string]json.RawMessage, *rpcFailure) {
	if len(body) == 0 || !utf8.Valid(body) {
		return nil, &rpcFailure{status: http.StatusBadRequest, code: codeParseError, message: "Invalid JSON request."}
	}
	if err := validateSingleJSON(body); err != nil {
		return nil, &rpcFailure{status: http.StatusBadRequest, code: codeParseError, message: "Request must contain exactly one JSON object."}
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil || fields == nil {
		return nil, &rpcFailure{status: http.StatusBadRequest, code: codeInvalidRequest, message: "JSON-RPC request must be an object."}
	}
	return fields, nil
}

func parseRequestParams(fields map[string]json.RawMessage) (map[string]json.RawMessage, *rpcFailure) {
	return requiredJSONObjectField(fields, "params", "Request metadata is required in params._meta.", "params must be one JSON object.")
}

func parseRequestIdentity(fields map[string]json.RawMessage) (json.RawMessage, string, *rpcFailure) {
	if failure := validateJSONRPCVersion(fields); failure != nil {
		return nil, "", failure
	}
	id, failure := parseJSONRPCRequestID(fields)
	if failure != nil {
		return nil, "", failure
	}
	method, failure := parseJSONRPCMethod(fields)
	if failure != nil {
		return id, "", failure
	}
	return id, method, nil
}

func validateJSONRPCVersion(fields map[string]json.RawMessage) *rpcFailure {
	jsonrpc, err := stringField(fields, "jsonrpc")
	if err != nil || jsonrpc != "2.0" {
		return &rpcFailure{status: http.StatusBadRequest, code: codeInvalidRequest, message: "jsonrpc must be 2.0."}
	}
	return nil
}

func parseJSONRPCRequestID(fields map[string]json.RawMessage) (json.RawMessage, *rpcFailure) {
	id, ok := fields["id"]
	if !ok || !validRequestID(id) {
		return nil, &rpcFailure{status: http.StatusBadRequest, code: codeInvalidRequest, message: "A non-null string or integer request id is required."}
	}
	return id, nil
}

func parseJSONRPCMethod(fields map[string]json.RawMessage) (string, *rpcFailure) {
	method, err := stringField(fields, "method")
	if err != nil || method == "" || len(method) > 128 {
		return "", &rpcFailure{status: http.StatusBadRequest, code: codeInvalidRequest, message: "A valid method is required."}
	}
	return method, nil
}

func rejectUnsupportedEnvelopeFields(fields map[string]json.RawMessage) *rpcFailure {
	for key := range fields {
		if key != "jsonrpc" && key != "id" && key != "method" && key != "params" {
			return &rpcFailure{status: http.StatusBadRequest, code: codeInvalidRequest, message: "Request contains an unsupported field."}
		}
	}
	return nil
}

func validateRequestMetadata(params map[string]json.RawMessage) (string, *rpcFailure) {
	meta, failure := requestMetadataObject(params)
	if failure != nil {
		return "", failure
	}
	version, failure := requestProtocolVersion(meta)
	if failure != nil {
		return "", failure
	}
	if failure := validateClientCapabilities(meta); failure != nil {
		return "", failure
	}
	if failure := validateClientInfo(meta); failure != nil {
		return "", failure
	}
	return version, nil
}

func requestMetadataObject(params map[string]json.RawMessage) (map[string]json.RawMessage, *rpcFailure) {
	return requiredJSONObjectField(params, "_meta", "Request metadata is required in params._meta.", "params._meta must be an object.")
}

func requestProtocolVersion(meta map[string]json.RawMessage) (string, *rpcFailure) {
	version, err := stringField(meta, "io.modelcontextprotocol/protocolVersion")
	if err != nil || version == "" {
		return "", invalidParams("Request protocolVersion metadata is required.")
	}
	return version, nil
}

func validateClientCapabilities(meta map[string]json.RawMessage) *rpcFailure {
	if raw, exists := meta["io.modelcontextprotocol/clientCapabilities"]; !exists || !isJSONObject(raw) {
		return invalidParams("Request clientCapabilities metadata is required as an object.")
	}
	return nil
}

func validateClientInfo(meta map[string]json.RawMessage) *rpcFailure {
	clientInfo, failure := clientInfoObject(meta)
	if failure != nil {
		return failure
	}
	if name, err := stringField(clientInfo, "name"); err != nil || name == "" {
		return invalidParams("Request clientInfo.name is required.")
	}
	if clientVersion, err := stringField(clientInfo, "version"); err != nil || clientVersion == "" {
		return invalidParams("Request clientInfo.version is required.")
	}
	return nil
}

func clientInfoObject(meta map[string]json.RawMessage) (map[string]json.RawMessage, *rpcFailure) {
	return requiredJSONObjectField(meta, "io.modelcontextprotocol/clientInfo", "Request clientInfo metadata is required.", "Request clientInfo metadata must be an object.")
}
