// File metadata (manifest mirror):
// Purpose: Provides the protocol-boundary test harness: mock backend and resolver, request builders, and failure assertions.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package toolgateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"contractaudit/internal/accounts"
	"contractaudit/internal/toolcontract"
	toolwire "contractaudit/internal/toolcontract/wire"
)

type protocolBoundaryBackend struct {
	*gatewayFakeStore
	userErr       error
	audienceErr   error
	workspaceRead func(int) (toolcontract.FrozenWorkspace, error)
	reserveID     *string
	reserveErr    error
	finishErr     error
	onReserve     func(context.Context)
}

func (b *protocolBoundaryBackend) AuthenticateSession(ctx context.Context, token string) (accounts.User, string, error) {
	if b.userErr != nil {
		b.userCalls++
		return accounts.User{}, "", b.userErr
	}
	user, audience, err := b.gatewayFakeStore.AuthenticateSession(ctx, token)
	if err == nil && b.audienceErr != nil {
		return accounts.User{}, "", b.audienceErr
	}
	return user, audience, err
}

func (b *protocolBoundaryBackend) ReserveToolCall(ctx context.Context, user accounts.User, in toolcontract.CallRequest) (string, error) {
	id, _ := b.gatewayFakeStore.ReserveToolCall(ctx, user, in)
	if b.onReserve != nil {
		b.onReserve(ctx)
	}
	if b.reserveID != nil {
		id = *b.reserveID
	}
	return id, b.reserveErr
}

func (b *protocolBoundaryBackend) FinishToolCall(ctx context.Context, user accounts.User, callID, status string, outputBytes int64) error {
	_ = b.gatewayFakeStore.FinishToolCall(ctx, user, callID, status, outputBytes)
	return b.finishErr
}

type protocolBoundaryResolver struct {
	*gatewayFakeStore
	resolveCalls int
	resolve      func(int, toolcontract.InvocationContext) (toolcontract.Authority, error)
}

func (b *protocolBoundaryResolver) AuthorizeToolResolution(_ context.Context, in toolcontract.InvocationContext) (toolcontract.Authority, error) {
	b.resolveCalls++
	if b.resolve != nil {
		return b.resolve(b.resolveCalls, in)
	}
	return toolcontract.Authority{User: b.user}, nil
}

type protocolUnreadableBody struct{}

func (protocolUnreadableBody) Read([]byte) (int, error) {
	return 0, errors.New("private-read-failure")
}

func (protocolUnreadableBody) Close() error { return nil }

func protocolArguments() map[string]any {
	return map[string]any{
		"case_id": "case-1", "run_id": "run-1", "attempt_id": "attempt-1",
		"capability_id": "dedicated_line.minimum_bandwidth",
		"deadline":      time.Now().Add(30 * time.Second).Format(time.RFC3339Nano),
	}
}

func protocolRequest(t *testing.T, method string, mutate func(map[string]any)) *http.Request {
	t.Helper()
	request := mcpRequest(method, toolwire.FrozenEvidenceToolName, protocolArguments(), time.Time{})
	if mutate == nil {
		return request
	}
	var body map[string]any
	if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	mutate(body)
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	request.Body = io.NopCloser(strings.NewReader(string(encoded)))
	return request
}

func protocolFailure(t *testing.T, response *httptest.ResponseRecorder, status, code int, publicCode string) json.RawMessage {
	t.Helper()
	var envelope struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Result  json.RawMessage `json:"result"`
		Error   *struct {
			Code    int               `json:"code"`
			Message string            `json:"message"`
			Data    map[string]string `json:"data"`
		} `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode failure response: %v", err)
	}
	if response.Code != status || envelope.JSONRPC != "2.0" || envelope.Error == nil || len(envelope.Result) != 0 {
		t.Fatalf("failure envelope status=%d, want %d; envelope=%+v", response.Code, status, envelope)
	}
	if envelope.Error.Code != code || envelope.Error.Message == "" {
		t.Fatalf("RPC failure code=%d, want %d; message=%q", envelope.Error.Code, code, envelope.Error.Message)
	}
	if publicCode != "" && envelope.Error.Data["code"] != publicCode {
		t.Fatalf("public error code=%q, want %q", envelope.Error.Data["code"], publicCode)
	}
	if response.Header().Get("Content-Type") != "application/json" || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("gateway error response must be JSON and must not be cached")
	}
	if strings.Contains(response.Body.String(), "private-") || strings.Contains(response.Body.String(), "session-token") {
		t.Fatal("gateway response exposed private authentication or storage details")
	}
	return envelope.ID
}

func protocolEvidence(t *testing.T, response *httptest.ResponseRecorder) toolwire.Evidence {
	t.Helper()
	var envelope struct {
		JSONRPC string          `json:"jsonrpc"`
		Error   json.RawMessage `json:"error"`
		Result  toolCallResult  `json:"result"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusOK || envelope.JSONRPC != "2.0" || len(envelope.Error) != 0 ||
		envelope.Result.ResultType != "complete" || envelope.Result.IsError || len(envelope.Result.Content) != 1 || envelope.Result.Content[0].Type != "text" {
		t.Fatalf("unexpected evidence response: status=%d envelope=%+v", response.Code, envelope)
	}
	var evidence toolwire.Evidence
	if err := json.Unmarshal([]byte(envelope.Result.Content[0].Text), &evidence); err != nil {
		t.Fatal(err)
	}
	if evidence.SchemaVersion != "frozen-evidence/v1" || evidence.ToolVersion != "frozen-evidence/v1" || evidence.Facts == nil {
		t.Fatalf("invalid evidence contract: %+v", evidence)
	}
	return evidence
}

func protocolSourceText(backend *gatewayFakeStore, text string) {
	item := &backend.workspace.Documents[0]
	item.Text, item.ParsedDocument.Text = text, text
	digest := sha256.Sum256([]byte(text))
	item.ParsedDocument.NormalizedDigest = hex.EncodeToString(digest[:])
}

func protocolWorkerRequest(t *testing.T, backend *gatewayFakeStore, mutate func(map[string]any)) *http.Request {
	t.Helper()
	claim := map[string]any{
		"tenant_id": backend.user.TenantID, "org_id": backend.user.OrgID,
		"job_id": "job-1", "worker_id": "worker-1", "generation": 1, "attempt_id": "attempt-1",
	}
	if mutate != nil {
		mutate(claim)
	}
	encoded, err := json.Marshal(claim)
	if err != nil {
		t.Fatal(err)
	}
	request := protocolRequest(t, "tools/call", nil)
	request.Header.Set("X-Contract-Job-Context", string(encoded))
	request.Header.Set("X-Contract-Service-Key", toolGatewayTestCredential)
	return request
}
