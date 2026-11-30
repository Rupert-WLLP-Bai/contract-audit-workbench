// File metadata (manifest mirror):
// Purpose: Exercises HTTP wire protocol, model catalog and readiness endpoints, request validation and oversized bodies, timeout/cancellation settlement, and queue/concurrency capacity boundaries.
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

func TestGatewayTimeoutAndCallerCancellationSettleReservations(t *testing.T) {
	st, admin := openGatewayTestStore(t)
	cancelledCase, cancelledDocs := createGatewayCase(t, st, admin, "gateway caller cancellation")
	timeoutCase, timeoutDocs := createGatewayCase(t, st, admin, "gateway request timeout")
	type providerEvent struct {
		started   chan struct{}
		cancelled chan struct{}
	}
	events := []providerEvent{{started: make(chan struct{}, 1), cancelled: make(chan struct{}, 1)}, {started: make(chan struct{}, 1), cancelled: make(chan struct{}, 1)}}
	var providerCalls atomic.Int32
	providerRelease := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		index := int(providerCalls.Add(1)) - 1
		if index >= len(events) {
			return
		}
		if _, err := io.Copy(io.Discard, io.LimitReader(r.Body, 1<<20)); err != nil {
			return
		}
		select {
		case events[index].started <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
			select {
			case events[index].cancelled <- struct{}{}:
			default:
			}
		case <-providerRelease:
		}
	}))
	t.Cleanup(upstream.Close)
	t.Cleanup(func() { close(providerRelease) })

	cancelConfig := gatewayTestConfig("openai-compatible", upstream.URL+"/v1")
	cancelConfig.RequestTimeout = 3 * time.Second
	cancelConfig.Budget.LeaseDuration = time.Minute
	cancelService, _ := startGatewayServer(t, st, cancelConfig)
	cancelCtx, cancelRequest := context.WithCancel(context.Background())
	cancelRequestHTTP, err := http.NewRequestWithContext(cancelCtx, http.MethodPost, "http://gateway.invalid/v1/chat/completions",
		strings.NewReader(`{"model":"fixture-chat","max_tokens":8,"messages":[{"role":"user","content":"cancel"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	cancelRequestHTTP.Header.Set("Content-Type", "application/json")
	cancelRequestHTTP.Header.Set("X-Contract-Service-Key", cancelConfig.DocumentCredential)
	cancelRequestHTTP.Header.Set("X-Audit-Execution-Scope", encodedGatewayScope(t, documentGatewayScope(admin, cancelledCase, cancelledDocs[0])))
	cancelRecorder := httptest.NewRecorder()
	cancelDone := make(chan struct{})
	go func() {
		cancelService.Handler().ServeHTTP(cancelRecorder, cancelRequestHTTP)
		close(cancelDone)
	}()
	t.Cleanup(func() {
		cancelRequest()
		select {
		case <-cancelDone:
		case <-time.After(5 * time.Second):
			t.Error("cancelled gateway handler did not stop during cleanup")
		}
	})
	select {
	case <-events[0].started:
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled request did not reach the provider")
	}
	cancelRequest()
	select {
	case <-cancelDone:
	case <-time.After(5 * time.Second):
		t.Fatal("gateway handler did not stop after caller cancellation")
	}
	select {
	case <-events[0].cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("caller cancellation did not reach the provider request")
	}
	if cancelRecorder.Code != http.StatusServiceUnavailable || gatewayErrorCode(t, cancelRecorder.Body.Bytes()) != "model_cancelled" {
		t.Fatalf("caller cancellation response = %d %s", cancelRecorder.Code, cancelRecorder.Body.String())
	}

	timeoutConfig := gatewayTestConfig("openai-compatible", upstream.URL+"/v1")
	timeoutConfig.RequestTimeout = 250 * time.Millisecond
	timeoutConfig.Budget.LeaseDuration = time.Minute
	timeoutService, _ := startGatewayServer(t, st, timeoutConfig)
	timeoutContext, cancelTimeoutRequest := context.WithCancel(context.Background())
	timeoutRequest := httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
		strings.NewReader(`{"model":"fixture-chat","max_tokens":8,"messages":[{"role":"user","content":"timeout"}]}`)).WithContext(timeoutContext)
	timeoutRequest.Header.Set("Content-Type", "application/json")
	timeoutRequest.Header.Set("X-Contract-Service-Key", timeoutConfig.DocumentCredential)
	timeoutRequest.Header.Set("X-Audit-Execution-Scope", encodedGatewayScope(t, documentGatewayScope(admin, timeoutCase, timeoutDocs[0])))
	timeoutRecorder := httptest.NewRecorder()
	timeoutDone := make(chan struct{})
	go func() {
		timeoutService.Handler().ServeHTTP(timeoutRecorder, timeoutRequest)
		close(timeoutDone)
	}()
	t.Cleanup(func() {
		cancelTimeoutRequest()
		select {
		case <-timeoutDone:
		case <-time.After(5 * time.Second):
			t.Error("timed gateway handler did not stop during cleanup")
		}
	})
	select {
	case <-events[1].started:
	case <-time.After(5 * time.Second):
		t.Fatal("timed request did not reach the provider")
	}
	select {
	case <-timeoutDone:
	case <-time.After(5 * time.Second):
		t.Fatal("gateway handler did not stop at its request timeout")
	}
	select {
	case <-events[1].cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("gateway timeout did not cancel the provider request")
	}
	if timeoutRecorder.Code != http.StatusGatewayTimeout || gatewayErrorCode(t, timeoutRecorder.Body.Bytes()) != "model_timeout" {
		t.Fatalf("gateway timeout response = %d %s", timeoutRecorder.Code, timeoutRecorder.Body.String())
	}

	cancelUsage, cancelLeases := readGatewayAccounting(t, cancelledCase)
	timeoutUsage, timeoutLeases := readGatewayAccounting(t, timeoutCase)
	if len(cancelUsage) != 1 || cancelUsage[0].Status != "failed" || cancelUsage[0].ErrorCode != "provider_transport_error" {
		t.Fatalf("caller cancellation settlement = %+v", cancelUsage)
	}
	if len(timeoutUsage) != 1 || timeoutUsage[0].Status != "failed" || timeoutUsage[0].ErrorCode != "provider_timeout" {
		t.Fatalf("request timeout settlement = %+v", timeoutUsage)
	}
	assertUnknownUsageConservativelyCharged(t, cancelUsage[0])
	assertUnknownUsageConservativelyCharged(t, timeoutUsage[0])
	assertNoActiveGatewayLeases(t, cancelLeases+timeoutLeases)
}

func TestGatewayCatalogReadinessAndMethodProtocol(t *testing.T) {
	st, _ := openGatewayTestStore(t)
	var catalogCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		catalogCalls.Add(1)
		if got := r.Header.Get("Authorization"); got != "Bearer "+gatewayProviderToken {
			t.Errorf("catalog provider authorization = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"fixture-chat"},{"id":"fixture-ocr"}]}`)
	}))
	defer upstream.Close()
	config := gatewayTestConfig("openai-compatible", upstream.URL+"/v1")
	_, gateway := startGatewayServer(t, st, config)
	client := model.New(model.Config{
		BaseURL: gateway.URL + "/v1", Gateway: true, APIKey: config.WorkerCredential,
		ChatModel: config.ChatModel, OCRModel: config.OCRModel,
	})
	if status, _ := client.Reachable(context.Background()); status != "connected" {
		t.Fatalf("provider model catalog was not reachable through gateway: %s", status)
	}
	response, err := http.Get(gateway.URL + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated model catalog status = %d body=%s", response.StatusCode, body)
	}
	request, err := http.NewRequest(http.MethodGet, gateway.URL+"/v1/models", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Contract-Service-Key", config.DocumentCredential)
	response, err = (&http.Client{}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, err = io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), `"fixture-chat"`) || !strings.Contains(string(body), `"fixture-ocr"`) {
		t.Fatalf("authenticated model catalog response = %d %s", response.StatusCode, body)
	}
	response, err = http.Get(gateway.URL + "/health/ready")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("ready endpoint status = %d", response.StatusCode)
	}
	for _, path := range []string{"/health", "/health/live"} {
		response, err = http.Get(gateway.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("live endpoint %s status = %d", path, response.StatusCode)
		}
	}
	if calls := catalogCalls.Load(); calls != 2 {
		t.Fatalf("model catalog probe count = %d, want one cached lookup and one readiness probe", calls)
	}

	methodCases := []struct {
		method string
		path   string
		allow  string
	}{
		{method: http.MethodPost, path: "/v1/models", allow: http.MethodGet},
		{method: http.MethodGet, path: "/v1/chat/completions", allow: http.MethodPost},
		{method: http.MethodPost, path: "/health/ready"},
		{method: http.MethodPost, path: "/health/live"},
	}
	for _, item := range methodCases {
		request, err := http.NewRequest(item.method, gateway.URL+item.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusMethodNotAllowed || (item.allow != "" && response.Header.Get("Allow") != item.allow) {
			t.Errorf("%s %s response = %d allow=%q", item.method, item.path, response.StatusCode, response.Header.Get("Allow"))
		}
	}
}

func TestGatewayCatalogAndReadinessFailClosedWhenProviderUnavailable(t *testing.T) {
	st, _ := openGatewayTestStore(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "private provider diagnostic", http.StatusServiceUnavailable)
	}))
	defer upstream.Close()
	config := gatewayTestConfig("openai-compatible", upstream.URL+"/v1")
	_, gateway := startGatewayServer(t, st, config)
	request, err := http.NewRequest(http.MethodGet, gateway.URL+"/v1/models", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Contract-Service-Key", config.WorkerCredential)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusServiceUnavailable || strings.Contains(string(body), "private provider diagnostic") {
		t.Fatalf("provider catalog error was not sanitized: %d %s", response.StatusCode, body)
	}
	response, err = http.Get(gateway.URL + "/ready")
	if err != nil {
		t.Fatal(err)
	}
	body, err = io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusServiceUnavailable || !strings.Contains(string(body), `"dependency":"provider"`) {
		t.Fatalf("provider readiness failure = %d %s", response.StatusCode, body)
	}
}

func TestGatewayRejectsMalformedRequestsAndOversizedInput(t *testing.T) {
	st, admin := openGatewayTestStore(t)
	caseID, documents := createGatewayCase(t, st, admin, "gateway protocol validation")
	var providerCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		providerCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	config := gatewayTestConfig("openai-compatible", upstream.URL+"/v1")
	config.Budget.MaxInputTokenReservation = 16
	_, gateway := startGatewayServer(t, st, config)
	endpoint := gateway.URL + "/v1/chat/completions"
	client := &http.Client{Timeout: 5 * time.Second}
	scope := encodedGatewayScope(t, documentGatewayScope(admin, caseID, documents[0]))

	for _, item := range []struct {
		name string
		body string
	}{
		{name: "invalid JSON", body: "{"},
		{name: "missing token bound", body: `{"model":"fixture-chat","messages":[]}`},
		{name: "streaming", body: `{"model":"fixture-chat","messages":[],"max_tokens":8,"stream":true}`},
	} {
		t.Run(item.name, func(t *testing.T) {
			request, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(item.body))
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("X-Contract-Service-Key", config.DocumentCredential)
			request.Header.Set("X-Audit-Execution-Scope", scope)
			response, err := client.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(response.Body)
			response.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			if response.StatusCode != http.StatusBadRequest {
				t.Fatalf("malformed request status = %d body=%s", response.StatusCode, body)
			}
		})
	}

	const prefix = `{"model":"fixture-chat","messages":[],"max_tokens":8,"padding":"`
	const suffix = `"}`
	largeBody := io.MultiReader(
		strings.NewReader(prefix),
		io.LimitReader(gatewayPaddingReader(strings.Repeat("x", 32<<10)), maxRequestBytes),
		strings.NewReader(suffix),
	)
	request, err := http.NewRequest(http.MethodPost, endpoint, largeBody)
	if err != nil {
		t.Fatal(err)
	}
	request.ContentLength = int64(len(prefix) + maxRequestBytes + len(suffix))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Contract-Service-Key", config.DocumentCredential)
	request.Header.Set("X-Audit-Execution-Scope", scope)
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("oversized request status = %d body=%s", response.StatusCode, body)
	}
	if calls := providerCalls.Load(); calls != 0 {
		t.Fatalf("malformed or oversized requests reached provider %d times", calls)
	}
	usage, active := readGatewayAccounting(t, caseID)
	if len(usage) != 0 {
		t.Fatalf("rejected request bodies created accounting rows: %+v", usage)
	}
	assertNoActiveGatewayLeases(t, active)
}

func TestGatewayQueueAndConcurrencyCapacityBoundaries(t *testing.T) {
	st, admin := openGatewayTestStore(t)
	caseID, documents := createGatewayCase(t, st, admin, "gateway local capacity boundary")
	config := gatewayTestConfig("openai-compatible", "")
	config.MaxConcurrency = 1
	config.QueueCapacity = 1
	config.RequestTimeout = 100 * time.Millisecond
	service, _ := startGatewayServer(t, st, config)
	requestFor := func() *http.Request {
		request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", http.NoBody)
		request.Header.Set("X-Contract-Service-Key", config.DocumentCredential)
		request.Header.Set("X-Audit-Execution-Scope", encodedGatewayScope(t, documentGatewayScope(admin, caseID, documents[0])))
		return request
	}

	service.queue <- struct{}{}
	queueResponse := httptest.NewRecorder()
	service.Handler().ServeHTTP(queueResponse, requestFor())
	<-service.queue
	if queueResponse.Code != http.StatusServiceUnavailable || gatewayErrorCode(t, queueResponse.Body.Bytes()) != "model_queue_full" {
		t.Fatalf("full gateway queue response = %d %s", queueResponse.Code, queueResponse.Body.String())
	}

	service.concurrency <- struct{}{}
	concurrencyResponse := httptest.NewRecorder()
	service.Handler().ServeHTTP(concurrencyResponse, requestFor())
	<-service.concurrency
	if concurrencyResponse.Code != http.StatusGatewayTimeout || gatewayErrorCode(t, concurrencyResponse.Body.Bytes()) != "model_timeout" {
		t.Fatalf("request waiting for a concurrency slot response = %d %s", concurrencyResponse.Code, concurrencyResponse.Body.String())
	}
	usage, active := readGatewayAccounting(t, caseID)
	if len(usage) != 0 {
		t.Fatalf("requests refused before dispatch created usage rows: %+v", usage)
	}
	assertNoActiveGatewayLeases(t, active)
}
