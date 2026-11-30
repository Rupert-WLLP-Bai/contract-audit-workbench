// File metadata (manifest mirror):
// Purpose: Exercises delegated-scope authorization, stale worker claim fencing and cross-case rejection, concurrent quota reservation, and cooldown probe boundaries.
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
	"contractaudit/internal/store"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestGatewayRejectsCredentialsModelsAndCrossCaseDocumentScopes(t *testing.T) {
	st, admin := openGatewayTestStore(t)
	var upstreamCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		upstreamCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"provider answer"},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()
	config := gatewayTestConfig("openai-compatible", upstream.URL+"/v1")
	_, gateway := startGatewayServer(t, st, config)
	caseA, docsA := createGatewayCase(t, st, admin, "gateway scope case A")
	caseB, _ := createGatewayCase(t, st, admin, "gateway scope case B")
	client := &http.Client{Timeout: 5 * time.Second}
	endpoint := gateway.URL + "/v1/chat/completions"
	validScope := documentGatewayScope(admin, caseA, docsA[0])

	response, body, err := gatewayChatRequest(context.Background(), client, endpoint, []string{"wrong-private-key"}, encodedGatewayScope(t, validScope), "fixture-chat", 8)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusUnauthorized || gatewayErrorCode(t, body) != "service_unauthenticated" {
		t.Fatalf("bad service credential response = %d %s", response.StatusCode, body)
	}

	request, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(`{"model":"fixture-chat","messages":[],"max_tokens":8}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Add("X-Contract-Service-Key", config.WorkerCredential)
	request.Header.Add("X-Contract-Service-Key", config.DocumentCredential)
	request.Header.Set("X-Audit-Execution-Scope", encodedGatewayScope(t, validScope))
	response, err = client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, err = io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusUnauthorized || gatewayErrorCode(t, body) != "service_unauthenticated" {
		t.Fatalf("ambiguous service credentials response = %d %s", response.StatusCode, body)
	}

	response, body, err = gatewayChatRequest(context.Background(), client, endpoint, []string{config.DocumentCredential}, encodedGatewayScope(t, validScope), "not-configured", 8)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusBadRequest || gatewayErrorCode(t, body) != "model_not_configured" {
		t.Fatalf("unconfigured model response = %d %s", response.StatusCode, body)
	}

	crossCase := documentGatewayScope(admin, caseB, docsA[0])
	response, body, err = gatewayChatRequest(context.Background(), client, endpoint, []string{config.DocumentCredential}, encodedGatewayScope(t, crossCase), "fixture-chat", 8)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusForbidden || gatewayErrorCode(t, body) != "model_scope_unavailable" {
		t.Fatalf("cross-case document response = %d %s", response.StatusCode, body)
	}

	wrongActor := validScope
	wrongActor.ActorID = "demo-viewer"
	response, body, err = gatewayChatRequest(context.Background(), client, endpoint, []string{config.DocumentCredential}, encodedGatewayScope(t, wrongActor), "fixture-chat", 8)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusForbidden || gatewayErrorCode(t, body) != "model_scope_unavailable" {
		t.Fatalf("unauthorized document actor response = %d %s", response.StatusCode, body)
	}

	response, body, err = gatewayChatRequest(context.Background(), client, endpoint, []string{config.DocumentCredential}, `{"kind":"document","unexpected":true}`, "fixture-chat", 8)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown delegated-scope field response = %d %s", response.StatusCode, body)
	}

	response, body, err = gatewayChatRequest(context.Background(), client, endpoint, []string{config.DocumentCredential}, encodedGatewayScope(t, validScope), "fixture-chat", int(config.Budget.MaxOutputTokenReservation+1))
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusBadRequest || gatewayErrorCode(t, body) != "model_token_bound_exceeded" {
		t.Fatalf("excessive output reservation response = %d %s", response.StatusCode, body)
	}
	if calls := upstreamCalls.Load(); calls != 0 {
		t.Fatalf("invalid gateway requests reached the provider %d times", calls)
	}
	usageA, leasesA := readGatewayAccounting(t, caseA)
	usageB, leasesB := readGatewayAccounting(t, caseB)
	if len(usageA) != 0 || len(usageB) != 0 {
		t.Fatalf("refused gateway requests created usage rows: case A=%+v case B=%+v", usageA, usageB)
	}
	assertNoActiveGatewayLeases(t, leasesA+leasesB)
}

type gatewayBarrierModels struct {
	entered chan model.DelegatedScope
	release <-chan struct{}
}

func (m *gatewayBarrierModels) Name() string { return "gateway-scope-barrier" }
func (m *gatewayBarrierModels) ConfigurationID() string {
	return model.ConfigurationIDFor("https://gateway-scope.example/v1", "fixture-chat", "fixture-ocr")
}
func (m *gatewayBarrierModels) Transcribe(context.Context, string, []byte) (string, error) {
	return "unused", nil
}
func (m *gatewayBarrierModels) Warranty(ctx context.Context, _ []model.Material) (model.Warranty, error) {
	scope, ok := model.DelegatedScopeFromContext(ctx)
	if !ok {
		return model.Warranty{}, errors.New("worker execution scope was not propagated")
	}
	select {
	case m.entered <- scope:
	case <-ctx.Done():
		return model.Warranty{}, ctx.Err()
	}
	select {
	case <-m.release:
		return model.Warranty{Relation: "compatible"}, nil
	case <-ctx.Done():
		return model.Warranty{}, ctx.Err()
	}
}

func TestGatewayFencesStaleWorkerClaimsAndRejectsCrossCaseClaims(t *testing.T) {
	st, admin := openGatewayTestStore(t)
	policy := store.DefaultQueuePolicy()
	policy.BackoffBaseMS, policy.BackoffMaxMS = 1, 1
	if err := st.UseQueuePolicy(policy); err != nil {
		t.Fatalf("configure short deterministic takeover backoff: %v", err)
	}
	release := make(chan struct{})
	var releaseOnce sync.Once
	models := &gatewayBarrierModels{entered: make(chan model.DelegatedScope, 1), release: release}
	st.UseModels(models)
	caseID, _ := createGatewayCase(t, st, admin, "gateway worker claim fencing")
	foreignCaseID, _ := createGatewayCase(t, st, admin, "gateway foreign worker scope")
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	accepted, err := st.StartReviewAsync(ctx, admin, caseID)
	if err != nil {
		t.Fatalf("accept worker claim fencing review: %v", err)
	}
	oldClaim, err := st.ClaimNextJob(ctx, "gateway-original-worker", time.Minute)
	if err != nil {
		t.Fatalf("claim worker fencing review: %v", err)
	}
	if oldClaim.JobID != accepted.JobID {
		t.Fatalf("claimed job %q, want %q", oldClaim.JobID, accepted.JobID)
	}
	runDone := make(chan struct{})
	var runErr error
	go func() {
		runErr = st.RunClaimedJob(ctx, oldClaim)
		close(runDone)
	}()
	t.Cleanup(func() {
		releaseOnce.Do(func() { close(release) })
		select {
		case <-runDone:
		case <-time.After(6 * time.Second):
			t.Error("blocked worker execution did not stop during cleanup")
		}
	})
	var captured model.DelegatedScope
	select {
	case captured = <-models.entered:
	case <-runDone:
		t.Fatalf("worker exited before reaching the model boundary: %v", runErr)
	case <-ctx.Done():
		t.Fatalf("worker did not reach the model boundary: %v", ctx.Err())
	}
	if captured.Kind != "execution" || captured.JobID != oldClaim.JobID || captured.Generation != oldClaim.Generation || captured.WorkerID != oldClaim.WorkerID {
		t.Fatalf("worker propagated a different active claim: got=%+v claim=%+v", captured, oldClaim)
	}

	expireGatewayJobClaim(t, oldClaim)
	var newClaim store.JobClaim
	claimDeadline := time.Now().Add(3 * time.Second)
	for {
		newClaim, err = st.ClaimNextJob(ctx, "gateway-takeover-worker", time.Minute)
		if err == nil {
			break
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("reclaim expired worker lease: %v", err)
		}
		if time.Now().After(claimDeadline) {
			t.Fatal("expired worker job did not become claimable within the bound")
		}
		select {
		case <-time.After(2 * time.Millisecond):
		case <-ctx.Done():
			t.Fatalf("waiting for reclaimed worker job: %v", ctx.Err())
		}
	}
	if newClaim.JobID != oldClaim.JobID || newClaim.Generation != oldClaim.Generation+1 || newClaim.WorkerID == oldClaim.WorkerID {
		t.Fatalf("job takeover did not fence the original claim: old=%+v new=%+v", oldClaim, newClaim)
	}

	var providerCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		providerCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"provider answer"},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()
	config := gatewayTestConfig("openai-compatible", upstream.URL+"/v1")
	config.ProviderURL = "https://gateway-scope.example/v1"
	_, gateway := startGatewayServer(t, st, config)
	client := &http.Client{Timeout: 5 * time.Second}
	endpoint := gateway.URL + "/v1/chat/completions"

	response, body, err := gatewayChatRequest(ctx, client, endpoint, []string{config.WorkerCredential}, encodedGatewayScope(t, captured), "fixture-chat", 8)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusForbidden || gatewayErrorCode(t, body) != "model_scope_unavailable" {
		t.Fatalf("expired worker claim response = %d %s", response.StatusCode, body)
	}

	crossCase := executionGatewayScope(newClaim)
	crossCase.CaseID = foreignCaseID
	response, body, err = gatewayChatRequest(ctx, client, endpoint, []string{config.WorkerCredential}, encodedGatewayScope(t, crossCase), "fixture-chat", 8)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusForbidden || gatewayErrorCode(t, body) != "model_scope_unavailable" {
		t.Fatalf("cross-case worker claim response = %d %s", response.StatusCode, body)
	}

	currentScope := executionGatewayScope(newClaim)
	response, body, err = gatewayChatRequest(ctx, client, endpoint, []string{config.WorkerCredential}, encodedGatewayScope(t, currentScope), "fixture-chat", 8)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("current worker claim response = %d %s", response.StatusCode, body)
	}
	if calls := providerCalls.Load(); calls != 1 {
		t.Fatalf("stale or cross-case claims reached provider; provider calls=%d", calls)
	}
	usage, active := readGatewayAccounting(t, caseID)
	if len(usage) != 1 || usage[0].Caller != "worker" || usage[0].Status != "completed" {
		t.Fatalf("current worker claim did not settle one usage row: %+v", usage)
	}
	assertUnknownUsageConservativelyCharged(t, usage[0])
	assertNoActiveGatewayLeases(t, active)

	releaseOnce.Do(func() { close(release) })
	select {
	case <-runDone:
	case <-ctx.Done():
		t.Fatalf("worker did not finish after releasing model barrier: %v", ctx.Err())
	}

}

func TestGatewayConcurrentQuotaSettlesUnknownUsageAndReleasesReservations(t *testing.T) {
	st, admin := openGatewayTestStore(t)
	caseID, documents := createGatewayCase(t, st, admin, "gateway concurrent model budget")
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	var releaseOnce sync.Once
	var providerCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		providerCalls.Add(1)
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
			return
		case <-release:
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"provider answer"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(upstream.Close)
	config := gatewayTestConfig("openai-compatible", upstream.URL+"/v1")
	config.MaxConcurrency = 2
	config.QueueCapacity = 4
	config.Budget.GlobalMaxInFlight = 1
	config.Budget.TenantMaxInFlight = 1
	_, gateway := startGatewayServer(t, st, config)
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	client := &http.Client{Timeout: 6 * time.Second}
	endpoint := gateway.URL + "/v1/chat/completions"
	scope := encodedGatewayScope(t, documentGatewayScope(admin, caseID, documents[0]))
	type callResult struct {
		status int
		body   []byte
		err    error
	}
	firstResult := make(chan callResult, 1)
	go func() {
		response, body, err := gatewayChatRequest(context.Background(), client, endpoint, []string{config.DocumentCredential}, scope, "fixture-chat", 8)
		if response == nil {
			firstResult <- callResult{body: body, err: err}
			return
		}
		firstResult <- callResult{status: response.StatusCode, body: body, err: err}
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("first provider request did not reach the deterministic barrier")
	}
	rows, active := readGatewayAccounting(t, caseID)
	if len(rows) != 0 || active != 1 {
		t.Fatalf("first request did not hold exactly one live reservation: rows=%+v active=%d", rows, active)
	}

	response, body, err := gatewayChatRequest(context.Background(), client, endpoint, []string{config.DocumentCredential}, scope, "fixture-chat", 8)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusTooManyRequests || gatewayErrorCode(t, body) != "model_budget_exhausted" {
		t.Fatalf("concurrent over-quota request response = %d %s", response.StatusCode, body)
	}
	if calls := providerCalls.Load(); calls != 1 {
		t.Fatalf("over-quota call reached provider; calls=%d", calls)
	}

	releaseOnce.Do(func() { close(release) })
	first := <-firstResult
	if first.err != nil || first.status != http.StatusOK {
		t.Fatalf("first provider request result = %d %q, err=%v", first.status, first.body, first.err)
	}
	response, body, err = gatewayChatRequest(context.Background(), client, endpoint, []string{config.DocumentCredential}, scope, "fixture-chat", 8)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("request after settlement was not admitted: %d %s", response.StatusCode, body)
	}
	rows, active = readGatewayAccounting(t, caseID)
	if len(rows) != 2 {
		t.Fatalf("two dispatched requests produced %d settlements, want 2: %+v", len(rows), rows)
	}
	if rows[0].LeaseID == rows[1].LeaseID {
		t.Fatalf("distinct physical calls shared one settlement identity: %+v", rows)
	}
	for _, row := range rows {
		if row.Caller != "document" || row.Status != "completed" {
			t.Fatalf("unexpected settled concurrent call: %+v", row)
		}
		assertUnknownUsageConservativelyCharged(t, row)
	}
	assertNoActiveGatewayLeases(t, active)
	if calls := providerCalls.Load(); calls != 2 {
		t.Fatalf("provider received %d requests after the quota retry, want 2", calls)
	}
}

func TestGatewayReleasesCooldownProbeAfterRefusedRequests(t *testing.T) {
	st, admin := openGatewayTestStore(t)
	caseID, documents := createGatewayCase(t, st, admin, "gateway cooldown probe recovery")
	var providerCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		call := providerCalls.Add(1)
		if call == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, "temporary provider diagnostic")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"model":"observed-model","usage":{"prompt_tokens":11,"completion_tokens":7,"total_tokens":18},"choices":[{"message":{"content":"provider answer"},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()
	config := gatewayTestConfig("openai-compatible", upstream.URL+"/v1")
	config.CircuitFailureThreshold = 1
	config.CircuitCooldown = 10 * time.Millisecond
	service, gateway := startGatewayServer(t, st, config)
	client := &http.Client{Timeout: 5 * time.Second}
	endpoint := gateway.URL + "/v1/chat/completions"
	scope := encodedGatewayScope(t, documentGatewayScope(admin, caseID, documents[0]))

	response, body, err := gatewayChatRequest(context.Background(), client, endpoint, []string{config.DocumentCredential}, scope, "fixture-chat", 8)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusBadGateway || gatewayErrorCode(t, body) != "model_provider_failed" {
		t.Fatalf("initial provider failure response = %d %s", response.StatusCode, body)
	}
	if calls := providerCalls.Load(); calls != 1 {
		t.Fatalf("initial provider call count = %d, want 1", calls)
	}

	service.circuit.mu.Lock()
	opened, openedAt, cooldown := service.circuit.open, service.circuit.openedAt, service.circuit.cooldown
	service.circuit.mu.Unlock()
	if !opened {
		t.Fatal("provider failure did not open the circuit")
	}
	if remaining := time.Until(openedAt.Add(cooldown)); remaining > 0 {
		time.Sleep(remaining)
	}

	sendRaw := func(payload string) (*http.Response, []byte, error) {
		request, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(payload))
		if err != nil {
			return nil, nil, err
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("X-Contract-Service-Key", config.DocumentCredential)
		request.Header.Set("X-Audit-Execution-Scope", scope)
		response, err := client.Do(request)
		if err != nil {
			return nil, nil, err
		}
		body, readErr := io.ReadAll(response.Body)
		closeErr := response.Body.Close()
		if readErr != nil {
			return response, nil, readErr
		}
		if closeErr != nil {
			return response, nil, closeErr
		}
		return response, body, nil
	}

	response, body, err = sendRaw("{")
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("malformed cooldown probe response = %d %s", response.StatusCode, body)
	}
	response, body, err = gatewayChatRequest(context.Background(), client, endpoint, []string{config.DocumentCredential}, scope, "not-configured", 8)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusBadRequest || gatewayErrorCode(t, body) != "model_not_configured" {
		t.Fatalf("unconfigured cooldown probe response = %d %s", response.StatusCode, body)
	}
	response, body, err = gatewayChatRequest(context.Background(), client, endpoint, []string{config.DocumentCredential}, scope, "fixture-chat", int(config.Budget.MaxOutputTokenReservation+1))
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusBadRequest || gatewayErrorCode(t, body) != "model_token_bound_exceeded" {
		t.Fatalf("excessive token bound cooldown probe response = %d %s", response.StatusCode, body)
	}

	wrongActor := documentGatewayScope(admin, caseID, documents[0])
	wrongActor.ActorID = "demo-viewer"
	response, body, err = gatewayChatRequest(context.Background(), client, endpoint, []string{config.DocumentCredential}, encodedGatewayScope(t, wrongActor), "fixture-chat", 8)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusForbidden || gatewayErrorCode(t, body) != "model_scope_unavailable" {
		t.Fatalf("unauthorized cooldown probe response = %d %s", response.StatusCode, body)
	}
	if calls := providerCalls.Load(); calls != 1 {
		t.Fatalf("refused cooldown probes changed provider call count to %d, want 1", calls)
	}

	response, body, err = gatewayChatRequest(context.Background(), client, endpoint, []string{config.DocumentCredential}, scope, "fixture-chat", 8)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("valid cooldown recovery response = %d %s", response.StatusCode, body)
	}
	if calls := providerCalls.Load(); calls != 2 {
		t.Fatalf("provider call count after cooldown recovery = %d, want 2", calls)
	}
	usage, active := readGatewayAccounting(t, caseID)
	if len(usage) != 2 {
		t.Fatalf("failed and recovered provider settlements = %+v", usage)
	}
	var failed, recovered *gatewayUsageRow
	for index := range usage {
		row := &usage[index]
		switch row.Status {
		case "failed":
			failed = row
		case "completed":
			recovered = row
		}
	}
	if failed == nil || recovered == nil || failed.ErrorCode != "provider_http_503" ||
		!recovered.InputTokens.Valid || recovered.InputTokens.Int64 != 11 ||
		!recovered.OutputTokens.Valid || recovered.OutputTokens.Int64 != 7 || recovered.ChargedTokens != 18 {
		t.Fatalf("failed and recovered provider settlements = %+v", usage)
	}
	assertUnknownUsageConservativelyCharged(t, *failed)
	assertNoActiveGatewayLeases(t, active)
}
