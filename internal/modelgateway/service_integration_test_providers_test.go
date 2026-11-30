// File metadata (manifest mirror):
// Purpose: Exercises the `modelgateway` service through fixture and document consumers, provider retry settlement, conservative unknown/partial usage charging, and pre-dispatch reservation release.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package modelgateway

import (
	"context"
	"contractaudit/internal/model"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestGatewayWorkerAndDocumentFixtureConsumersSettleUnknownUsage(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	st, admin := openGatewayTestStore(t)
	config := gatewayTestConfig("fixture", "")
	config.ProviderURL = "https://fixture-provider.example/v1"
	config.FixtureOCRContent = "质保期为36个月。"
	config.Budget.MaxOutputTokenReservation = 8192
	_, gateway := startGatewayServer(t, st, config)

	workerClient := model.New(model.Config{
		BaseURL: gateway.URL + "/v1", ProviderURL: config.ProviderURL, Gateway: true, APIKey: config.WorkerCredential,
		ChatModel: config.ChatModel, OCRModel: config.OCRModel,
	})
	if status, _ := workerClient.Reachable(context.Background()); status != "connected" {
		t.Fatalf("worker could not discover the configured fixture models: %s", status)
	}
	st.UseModels(workerClient)
	caseID, documents := createGatewayCase(t, st, admin, "gateway worker fixture call")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	accepted, err := st.StartReviewAsync(ctx, admin, caseID)
	if err != nil {
		t.Fatalf("accept fixture-backed worker review: %v", err)
	}
	claim, err := st.ClaimNextJob(ctx, "model-gateway-worker", time.Minute)
	if err != nil {
		t.Fatalf("claim fixture-backed worker review: %v", err)
	}
	if claim.JobID != accepted.JobID || claim.AttemptID != accepted.AttemptID {
		t.Fatalf("worker claimed a different review: claim=%+v accepted=%+v", claim, accepted)
	}
	if err := st.RunClaimedJob(ctx, claim); err != nil {
		t.Fatalf("run fixture-backed worker review: %v", err)
	}
	usage, active := readGatewayAccounting(t, caseID)
	if len(usage) != 1 || usage[0].Caller != "worker" || usage[0].Model != "fixture-chat" || usage[0].Status != "completed" {
		t.Fatalf("worker fixture call was not settled exactly once: usage=%+v", usage)
	}
	assertUnknownUsageConservativelyCharged(t, usage[0])
	assertNoActiveGatewayLeases(t, active)

	documentClient := model.New(model.Config{
		BaseURL: gateway.URL + "/v1", Gateway: true, APIKey: config.DocumentCredential,
		ChatModel: config.ChatModel, OCRModel: config.OCRModel,
	})
	documentScope := documentGatewayScope(admin, caseID, documents[0])
	text, err := documentClient.Transcribe(model.WithDelegatedScope(context.Background(), documentScope), "image/png", []byte("deterministic image bytes"))
	if err != nil || text != config.FixtureOCRContent {
		t.Fatalf("document fixture transcription = %q, err=%v", text, err)
	}
	usage, active = readGatewayAccounting(t, caseID)
	if len(usage) != 2 {
		t.Fatalf("worker and document fixture calls produced %d settlements, want 2: %+v", len(usage), usage)
	}
	var documentRow *gatewayUsageRow
	for i := range usage {
		if usage[i].Caller == "document" {
			documentRow = &usage[i]
		}
	}
	if documentRow == nil || documentRow.Model != "fixture-ocr" || documentRow.Status != "completed" {
		t.Fatalf("document fixture call was not settled exactly once: usage=%+v", usage)
	}
	assertUnknownUsageConservativelyCharged(t, *documentRow)
	if usage[0].LeaseID == usage[1].LeaseID {
		t.Fatalf("separate worker and document calls reused a settlement lease: %+v", usage)
	}
	assertNoActiveGatewayLeases(t, active)

	response, err := http.Get(gateway.URL + "/health/ready")
	if err != nil {
		t.Fatalf("read fixture gateway readiness: %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("fixture gateway readiness status = %d", response.StatusCode)
	}
}

func TestExplicitImageReparseUsesAuthorizedDocumentScopeBeforeReview(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	st, admin := openGatewayTestStore(t)
	config := gatewayTestConfig("fixture", "")
	config.ProviderURL = "https://fixture-provider.example/v1"
	config.FixtureOCRContent = "采购文件要求质保36个月。"
	config.Budget.MaxOutputTokenReservation = 8192
	_, gateway := startGatewayServer(t, st, config)
	st.UseModels(model.New(model.Config{
		BaseURL: gateway.URL + "/v1", ProviderURL: config.ProviderURL, Gateway: true, APIKey: config.DocumentCredential,
		ChatModel: config.ChatModel, OCRModel: config.OCRModel,
	}))
	caseID, err := st.CreateCase(admin, "独立图片重解析授权", "procurement_ict")
	if err != nil {
		t.Fatal(err)
	}
	documentID, err := st.AddDocument(context.Background(), admin, caseID, "procurement", "purchase.png", "image/png", model.SampleWarrantyPNG)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Reparse(context.Background(), admin, caseID, documentID); err != nil {
		t.Fatal(err)
	}
	detail, err := st.GetCase(admin, caseID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Documents) != 1 || !detail.Documents[0].Ready || detail.Documents[0].Text != config.FixtureOCRContent {
		t.Fatalf("authorized image reparse did not persist the provider transcript: %+v", detail.Documents)
	}
	usage, active := readGatewayAccounting(t, caseID)
	if len(usage) != 1 || usage[0].Caller != "document" || usage[0].Status != "completed" {
		t.Fatalf("explicit reparse did not settle its document call: %+v", usage)
	}
	assertUnknownUsageConservativelyCharged(t, usage[0])
	assertNoActiveGatewayLeases(t, active)
}

func TestGatewayRetriesProviderFailureAndSettlesEachPhysicalCall(t *testing.T) {
	st, admin := openGatewayTestStore(t)
	caseID, documents := createGatewayCase(t, st, admin, "gateway retry accounting")
	var providerCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+gatewayProviderToken {
			t.Errorf("provider authorization = %q", got)
		}
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("provider path = %q", r.URL.Path)
		}
		if providerCalls.Add(1) == 1 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"error":"temporary provider diagnostic","usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"model":"observed-model","usage":{"prompt_tokens":11,"completion_tokens":7,"total_tokens":18},"choices":[{"message":{"content":"provider answer"},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()
	config := gatewayTestConfig("openai-compatible", upstream.URL+"/v1")
	config.Retries = 1
	_, gateway := startGatewayServer(t, st, config)
	response, body, err := gatewayChatRequest(context.Background(), &http.Client{Timeout: 6 * time.Second}, gateway.URL+"/v1/chat/completions",
		[]string{config.DocumentCredential}, encodedGatewayScope(t, documentGatewayScope(admin, caseID, documents[0])), "fixture-chat", 8)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || strings.Contains(string(body), "temporary provider diagnostic") {
		t.Fatalf("retried provider call response = %d %s", response.StatusCode, body)
	}
	if calls := providerCalls.Load(); calls != 2 {
		t.Fatalf("provider retry count = %d, want 2", calls)
	}
	usage, active := readGatewayAccounting(t, caseID)
	if len(usage) != 2 || usage[0].Attempt != 1 || usage[1].Attempt != 2 {
		t.Fatalf("each physical retry was not recorded under its attempt number: %+v", usage)
	}
	if usage[0].Status != "failed" || usage[0].ErrorCode != "provider_http_503" {
		t.Fatalf("first provider failure settlement = %+v", usage[0])
	}
	if !usage[0].UsageSource.Valid || usage[0].UsageSource.String != "openai_response.usage" || !usage[0].TotalTokens.Valid || usage[0].TotalTokens.Int64 != 5 || usage[0].ChargedTokens != 5 {
		t.Fatalf("first provider failure usage was not settled: %+v", usage[0])
	}
	if usage[1].Status != "completed" || !usage[1].UsageSource.Valid || usage[1].UsageSource.String != "openai_response.usage" ||
		!usage[1].InputTokens.Valid || usage[1].InputTokens.Int64 != 11 || !usage[1].OutputTokens.Valid || usage[1].OutputTokens.Int64 != 7 ||
		!usage[1].TotalTokens.Valid || usage[1].TotalTokens.Int64 != 18 || usage[1].ChargedTokens != 18 {
		t.Fatalf("reported upstream usage was not preserved exactly: %+v", usage[1])
	}
	assertNoActiveGatewayLeases(t, active)
}

func TestGatewayDoesNotRetryProviderFailureWithUnknownUsage(t *testing.T) {
	st, admin := openGatewayTestStore(t)
	caseID, documents := createGatewayCase(t, st, admin, "gateway unknown usage retry")
	var providerCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		providerCalls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, "private provider diagnostic")
	}))
	defer upstream.Close()
	config := gatewayTestConfig("openai-compatible", upstream.URL+"/v1")
	config.Retries = 1
	_, gateway := startGatewayServer(t, st, config)
	response, body, err := gatewayChatRequest(context.Background(), &http.Client{Timeout: 6 * time.Second}, gateway.URL+"/v1/chat/completions",
		[]string{config.DocumentCredential}, encodedGatewayScope(t, documentGatewayScope(admin, caseID, documents[0])), "fixture-chat", 8)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusBadGateway || gatewayErrorCode(t, body) != "model_provider_failed" || strings.Contains(string(body), "private provider diagnostic") {
		t.Fatalf("provider failure response = %d %s", response.StatusCode, body)
	}
	if calls := providerCalls.Load(); calls != 1 {
		t.Fatalf("unknown usage produced %d provider calls, want 1", calls)
	}
	usage, active := readGatewayAccounting(t, caseID)
	if len(usage) != 1 || usage[0].Attempt != 1 || usage[0].Status != "failed" || usage[0].ErrorCode != "provider_http_503" {
		t.Fatalf("unknown usage settlement = %+v", usage)
	}
	assertUnknownUsageConservativelyCharged(t, usage[0])
	assertNoActiveGatewayLeases(t, active)
}

func TestGatewayDoesNotRetryProviderFailureWithPartialUsage(t *testing.T) {
	st, admin := openGatewayTestStore(t)
	caseID, documents := createGatewayCase(t, st, admin, "gateway partial usage retry")
	var providerCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		providerCalls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"usage":{"total_tokens":5}}`)
	}))
	defer upstream.Close()
	config := gatewayTestConfig("openai-compatible", upstream.URL+"/v1")
	config.Retries = 1
	_, gateway := startGatewayServer(t, st, config)
	response, body, err := gatewayChatRequest(context.Background(), &http.Client{Timeout: 6 * time.Second}, gateway.URL+"/v1/chat/completions",
		[]string{config.DocumentCredential}, encodedGatewayScope(t, documentGatewayScope(admin, caseID, documents[0])), "fixture-chat", 8)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusBadGateway || gatewayErrorCode(t, body) != "model_provider_failed" || providerCalls.Load() != 1 {
		t.Fatalf("partial usage response = %d %s, calls=%d", response.StatusCode, body, providerCalls.Load())
	}
	usage, active := readGatewayAccounting(t, caseID)
	if len(usage) != 1 || usage[0].Attempt != 1 || usage[0].Status != "failed" || usage[0].ErrorCode != "provider_http_503" ||
		!usage[0].UsageSource.Valid || usage[0].UsageSource.String != "openai_response.usage" || usage[0].InputTokens.Valid || usage[0].OutputTokens.Valid ||
		!usage[0].TotalTokens.Valid || usage[0].TotalTokens.Int64 != 5 {
		t.Fatalf("partial usage settlement = %+v", usage)
	}
	assertNoActiveGatewayLeases(t, active)
}

func TestGatewayPreDispatchFailureReleasesReservation(t *testing.T) {
	st, admin := openGatewayTestStore(t)
	caseID, documents := createGatewayCase(t, st, admin, "gateway pre-dispatch release")
	config := gatewayTestConfig("openai-compatible", "")
	_, gateway := startGatewayServer(t, st, config)
	response, body, err := gatewayChatRequest(context.Background(), &http.Client{Timeout: 5 * time.Second}, gateway.URL+"/v1/chat/completions",
		[]string{config.DocumentCredential}, encodedGatewayScope(t, documentGatewayScope(admin, caseID, documents[0])), "fixture-chat", 8)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusBadGateway || gatewayErrorCode(t, body) != "model_provider_failed" {
		t.Fatalf("missing provider endpoint response = %d %s", response.StatusCode, body)
	}
	usage, active := readGatewayAccounting(t, caseID)
	if len(usage) != 1 || usage[0].Status != "failed" || !usage[0].BudgetReleased || usage[0].ChargedTokens != 0 ||
		usage[0].InputTokens.Valid || usage[0].OutputTokens.Valid || usage[0].TotalTokens.Valid {
		t.Fatalf("proven pre-dispatch failure did not release its reservation: %+v", usage)
	}
	assertNoActiveGatewayLeases(t, active)
}
