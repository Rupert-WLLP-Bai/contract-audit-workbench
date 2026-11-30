// File metadata (manifest mirror):
// Purpose: Implements response and helper plumbing for the read-only tool-gateway HTTP/MCP server: JSON-RPC result and failure writing, tool metadata, JSON object helpers, mirrored-header decoding, and failure constructors. Related `toolgateway` operations include writeResult, writeFailure, toolsListResult, decodeJSONObject, storeFailure.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-26
// Updated: 2026-11-26
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package toolgateway

import (
	"bytes"
	"context"
	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
	"contractaudit/internal/toolcontract"
	toolwire "contractaudit/internal/toolcontract/wire"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

func (h *handler) writeResult(w http.ResponseWriter, id json.RawMessage, result any) {
	response := map[string]any{"jsonrpc": "2.0", "id": id, "result": result}
	h.writeJSON(w, http.StatusOK, response)
}

func (h *handler) writeFailure(w http.ResponseWriter, id json.RawMessage, failure *rpcFailure) {
	if failure == nil {
		failure = &rpcFailure{status: http.StatusInternalServerError, code: codeInternalError, message: "Internal gateway error."}
	}
	errorBody := map[string]any{"code": failure.code, "message": failure.message}
	if failure.data != nil {
		errorBody["data"] = failure.data
	}
	response := map[string]any{"jsonrpc": "2.0", "error": errorBody}
	if len(id) != 0 {
		response["id"] = id
	}
	h.writeJSON(w, failure.status, response)
}

func (h *handler) writeJSON(w http.ResponseWriter, status int, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		status = http.StatusInternalServerError
		body = []byte(`{"jsonrpc":"2.0","error":{"code":-32603,"message":"Internal gateway error."}}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func discoverResult() map[string]any {
	return map[string]any{
		"resultType":        "complete",
		"supportedVersions": []string{toolwire.MCPProtocolVersion},
		"capabilities":      map[string]any{"tools": map[string]any{}},
		"_meta":             serverMeta(),
		"instructions":      "Reads cited statements from one authorized frozen contract-review attempt.",
	}
}

func toolsListResult(canRead bool) map[string]any {
	tools := make([]map[string]any, 0, 1)
	if canRead {
		tools = append(tools, toolDefinition())
	}
	return map[string]any{
		"resultType": "complete",
		"tools":      tools,
		"_meta":      serverMeta(),
	}
}

func hasReadGrant(user accounts.User) bool {
	tenantID := accounts.Tenant(user)
	if tenantID == "" {
		return false
	}
	principal := accounts.Principal(user)
	now := time.Now().UTC()
	for _, grant := range user.Grants {
		resource := access.Resource{TenantID: tenantID, CaseID: "mcp-tool-catalog", OrgID: user.OrgID, OwnerID: user.ID}
		switch grant.Scope {
		case "case":
			resource.CaseID = grant.CaseID
		case "org":
			resource.OrgID = grant.OrgID
		case "org_subtree":
			for _, orgID := range grant.ResolvedOrgIDs {
				resource.OrgID = orgID
				if access.Check(access.Read, principal, resource, now).Allowed {
					return true
				}
			}
			continue
		}
		if access.Check(access.Read, principal, resource, now).Allowed {
			return true
		}
	}
	return false
}

func serverMeta() map[string]any {
	return map[string]any{serverInfoKey: map[string]string{"name": serverName, "version": serverVersion}}
}

func toolDefinition() map[string]any {
	capabilities := toolcontract.EvidenceCapabilities()
	capabilityIDs := make([]string, len(capabilities))
	for i, capability := range capabilities {
		capabilityIDs[i] = capability.CapabilityID
	}
	identifierSchema := func(description string) map[string]any {
		return map[string]any{
			"type": "string", "minLength": 1, "maxLength": toolwire.EvidenceIdentifierMaxBytes,
			"pattern": toolwire.EvidenceIdentifierPattern, "description": description,
		}
	}
	return map[string]any{
		"name":        toolwire.FrozenEvidenceToolName,
		"title":       "Read frozen contract evidence",
		"description": "Reads supported, cited contract statements from the exact frozen review attempt. It does not read arbitrary tenant data or make an approval decision.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"case_id":       identifierSchema("Authorized case identity."),
				"run_id":        identifierSchema("Review run identity."),
				"attempt_id":    identifierSchema("Exact frozen attempt identity."),
				"capability_id": map[string]any{"type": "string", "enum": capabilityIDs, "description": "One supported read capability."},
				"deadline":      map[string]any{"type": "string", "format": "date-time", "description": "RFC3339 deadline, in the future and no more than 60 seconds away."},
			},
			"required":             []string{"case_id", "run_id", "attempt_id", "capability_id", "deadline"},
			"additionalProperties": false,
		},
		"annotations": map[string]any{"readOnlyHint": true, "destructiveHint": false, "openWorldHint": false},
	}
}

func validateParams(params map[string]json.RawMessage, allowed ...string) *rpcFailure {
	for key := range params {
		matched := slices.Contains(allowed, key)
		if !matched {
			return invalidParams("Request contains an unsupported parameter.")
		}
	}
	return nil
}

func isJSONObject(raw json.RawMessage) bool {
	_, err := decodeJSONObject(raw)
	return err == nil
}

func decodeJSONObject(raw json.RawMessage) (map[string]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, errors.New("not an object")
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &object); err != nil || object == nil {
		return nil, errors.New("not an object")
	}
	return object, nil
}

func decodeJSONObjectField(fields map[string]json.RawMessage, name string) (map[string]json.RawMessage, bool, error) {
	raw, exists := fields[name]
	if !exists {
		return nil, false, nil
	}
	object, err := decodeJSONObject(raw)
	return object, true, err
}

func requiredJSONObjectField(fields map[string]json.RawMessage, name, missingMessage, invalidMessage string) (map[string]json.RawMessage, *rpcFailure) {
	object, exists, err := decodeJSONObjectField(fields, name)
	if !exists {
		return nil, invalidParams(missingMessage)
	}
	if err != nil {
		return nil, invalidParams(invalidMessage)
	}
	return object, nil
}

func stringField(fields map[string]json.RawMessage, key string) (string, error) {
	raw, ok := fields[key]
	if !ok {
		return "", errors.New("missing string field")
	}
	return unmarshalString(raw)
}

func unmarshalString(raw json.RawMessage) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return "", errors.New("value is not a string")
	}
	var value string
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return "", err
	}
	return value, nil
}

func validRequestID(raw json.RawMessage) bool {
	value := bytes.TrimSpace(raw)
	if len(value) == 0 || bytes.Equal(value, []byte("null")) {
		return false
	}
	if value[0] == '"' {
		return validStringRequestID(value)
	}
	if value[0] == '-' {
		value = value[1:]
	}
	return validIntegerRequestID(value)
}

func validStringRequestID(value []byte) bool {
	var id string
	return json.Unmarshal(value, &id) == nil && len(id) <= 128
}

func validIntegerRequestID(value []byte) bool {
	if len(value) == 0 || (len(value) > 1 && value[0] == '0') {
		return false
	}
	for i := range value {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return true
}

func validateSingleJSON(body []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	first, err := decoder.Token()
	if err != nil {
		return err
	}
	if first != json.Delim('{') {
		return errors.New("top-level value must be an object")
	}
	if err := scanJSONContainer(decoder, first, 1); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return errors.New("trailing JSON value")
		}
		return err
	}
	return nil
}

func scanJSONContainer(decoder *json.Decoder, opening json.Token, depth int) error {
	if depth > 32 {
		return errors.New("JSON nesting limit exceeded")
	}
	delim, ok := opening.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		return scanJSONObject(decoder, depth)
	case '[':
		return scanJSONArray(decoder, depth)
	default:
		return errors.New("unexpected JSON delimiter")
	}
}

func scanJSONObject(decoder *json.Decoder, depth int) error {
	seen := make(map[string]struct{})
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		key, ok := token.(string)
		if !ok {
			return errors.New("object key is not a string")
		}
		if _, exists := seen[key]; exists {
			return errors.New("duplicate JSON object key")
		}
		seen[key] = struct{}{}
		value, err := decoder.Token()
		if err != nil {
			return err
		}
		if err := scanJSONContainer(decoder, value, depth+1); err != nil {
			return err
		}
	}
	closing, err := decoder.Token()
	if err != nil || closing != json.Delim('}') {
		return errors.New("unterminated JSON object")
	}
	return nil
}

func scanJSONArray(decoder *json.Decoder, depth int) error {
	for decoder.More() {
		value, err := decoder.Token()
		if err != nil {
			return err
		}
		if err := scanJSONContainer(decoder, value, depth+1); err != nil {
			return err
		}
	}
	closing, err := decoder.Token()
	if err != nil || closing != json.Delim(']') {
		return errors.New("unterminated JSON array")
	}
	return nil
}

func oneHeader(header http.Header, name string) (string, bool) {
	values := header.Values(name)
	if len(values) != 1 || values[0] == "" {
		return "", false
	}
	return values[0], true
}

func hasHeader(header http.Header, name string) bool {
	_, exists := header[http.CanonicalHeaderKey(name)]
	if exists {
		return true
	}
	for key := range header {
		if strings.EqualFold(key, name) {
			return true
		}
	}
	return false
}

func mirroredToolNameMatches(headerName, requestName string) bool {
	decoded, ok := decodeMirroredValue(headerName)
	return ok && decoded == requestName
}

func decodeMirroredValue(value string) (string, bool) {
	const prefix = "=?base64?"
	const suffix = "?="
	if strings.HasPrefix(value, prefix) || strings.HasSuffix(value, suffix) {
		return decodeEncodedMirroredValue(value, prefix, suffix)
	}
	return decodeLiteralMirroredValue(value)
}

func decodeEncodedMirroredValue(value, prefix, suffix string) (string, bool) {
	if !strings.HasPrefix(value, prefix) || !strings.HasSuffix(value, suffix) || len(value) < len(prefix)+len(suffix) {
		return "", false
	}
	decoded, err := base64.StdEncoding.DecodeString(value[len(prefix) : len(value)-len(suffix)])
	if err != nil || !utf8.Valid(decoded) {
		return "", false
	}
	return string(decoded), true
}

func decodeLiteralMirroredValue(value string) (string, bool) {
	if strings.TrimSpace(value) != value {
		return "", false
	}
	for i := range value {
		if value[i] < 0x20 || value[i] > 0x7e {
			return "", false
		}
	}
	return value, true
}

func headerMismatch(name string) *rpcFailure {
	return &rpcFailure{status: http.StatusBadRequest, code: codeHeaderMismatch, message: "HTTP header does not match the request body.", data: map[string]string{"header": name}}
}

func invalidParams(message string) *rpcFailure {
	return &rpcFailure{status: http.StatusBadRequest, code: codeInvalidParams, message: message}
}

func unauthorizedFailure() *rpcFailure {
	return &rpcFailure{status: http.StatusUnauthorized, code: codeUnauthenticated, message: "Authentication is required or no longer valid.", data: map[string]string{"code": "unauthenticated"}}
}

func storeFailure(ctx context.Context, err error) *rpcFailure {
	if ctx != nil && errors.Is(ctx.Err(), context.Canceled) {
		return &rpcFailure{status: http.StatusRequestTimeout, code: codeInternalError, message: "Request was cancelled."}
	}
	if ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &rpcFailure{status: http.StatusGatewayTimeout, code: codeInternalError, message: "Request deadline exceeded."}
	}
	var public *fault.Error
	if errors.As(err, &public) {
		status := public.Status
		if status < 400 || status > 599 {
			status = http.StatusInternalServerError
		}
		data := map[string]string{}
		if public.Code != "" {
			data["code"] = public.Code
		}
		return &rpcFailure{status: status, code: codeInternalError, message: public.Message, data: data}
	}
	return &rpcFailure{status: http.StatusInternalServerError, code: codeInternalError, message: "Gateway storage operation failed."}
}

func (h *handler) finishCall(user accounts.User, callID, status string, outputBytes int64) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return h.store.FinishToolCall(ctx, user, callID, status, outputBytes)
}
