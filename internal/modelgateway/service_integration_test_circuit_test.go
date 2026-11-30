// File metadata (manifest mirror):
// Purpose: Exercises provider error sanitization and circuit breaker open, cooldown probe, and reset unit behavior.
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
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestGatewaySanitizesProviderErrorsAndOpensCircuit(t *testing.T) {
	st, admin := openGatewayTestStore(t)
	caseID, documents := createGatewayCase(t, st, admin, "gateway circuit failure")
	var providerCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		providerCalls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, "private provider diagnostic and credential")
	}))
	defer upstream.Close()
	config := gatewayTestConfig("openai-compatible", upstream.URL+"/v1")
	config.CircuitFailureThreshold = 1
	_, gateway := startGatewayServer(t, st, config)
	client := &http.Client{Timeout: 5 * time.Second}
	endpoint := gateway.URL + "/v1/chat/completions"
	scope := encodedGatewayScope(t, documentGatewayScope(admin, caseID, documents[0]))
	response, body, err := gatewayChatRequest(context.Background(), client, endpoint, []string{config.DocumentCredential}, scope, "fixture-chat", 8)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusBadGateway || gatewayErrorCode(t, body) != "model_provider_failed" || strings.Contains(string(body), "private provider diagnostic") {
		t.Fatalf("provider failure response leaked details or changed protocol: %d %s", response.StatusCode, body)
	}
	response, body, err = gatewayChatRequest(context.Background(), client, endpoint, []string{config.DocumentCredential}, scope, "fixture-chat", 8)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusServiceUnavailable || gatewayErrorCode(t, body) != "model_circuit_open" {
		t.Fatalf("open circuit response = %d %s", response.StatusCode, body)
	}
	if calls := providerCalls.Load(); calls != 1 {
		t.Fatalf("open circuit forwarded another provider request: %d calls", calls)
	}
	usage, active := readGatewayAccounting(t, caseID)
	if len(usage) != 1 || usage[0].Status != "failed" || usage[0].ErrorCode != "provider_http_503" {
		t.Fatalf("provider failure settlement = %+v", usage)
	}
	assertUnknownUsageConservativelyCharged(t, usage[0])
	assertNoActiveGatewayLeases(t, active)
}

func TestCircuitBreakerAllowsOneCooldownProbeAndResetsOnSuccess(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	breaker := circuitBreaker{threshold: 2, cooldown: time.Second}
	if allowed, probe := breaker.allow(now); !allowed || probe != 0 {
		t.Fatalf("closed circuit admission = allowed %t probe %d", allowed, probe)
	}
	breaker.record(0, false, true, now)
	breaker.record(0, false, true, now)
	if allowed, probe := breaker.allow(now.Add(time.Second - time.Nanosecond)); allowed || probe != 0 {
		t.Fatalf("open circuit admitted before cooldown: allowed %t probe %d", allowed, probe)
	}
	probeAt := now.Add(time.Second)
	allowed, probe := breaker.allow(probeAt)
	if !allowed || probe == 0 {
		t.Fatalf("cooldown admission = allowed %t probe %d", allowed, probe)
	}
	if allowed, nextProbe := breaker.allow(probeAt); allowed || nextProbe != 0 {
		t.Fatalf("circuit admitted a second concurrent probe: allowed %t probe %d", allowed, nextProbe)
	}
	breaker.record(probe, true, false, probeAt)
	if allowed, nextProbe := breaker.allow(probeAt); !allowed || nextProbe != 0 {
		t.Fatalf("successful probe did not close circuit: allowed %t probe %d", allowed, nextProbe)
	}
}

func TestCircuitBreakerStaleProbeReleaseCannotClearNewerProbe(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	breaker := circuitBreaker{threshold: 1, cooldown: time.Second}
	breaker.record(0, false, true, now)
	probeAt := now.Add(time.Second)
	allowed, firstProbe := breaker.allow(probeAt)
	if !allowed || firstProbe == 0 {
		t.Fatalf("first cooldown admission = allowed %t probe %d", allowed, firstProbe)
	}
	breaker.release(firstProbe)
	allowed, secondProbe := breaker.allow(probeAt)
	if !allowed || secondProbe == 0 || secondProbe == firstProbe {
		t.Fatalf("second cooldown admission = allowed %t probe %d after %d", allowed, secondProbe, firstProbe)
	}
	breaker.release(firstProbe)
	if allowed, probe := breaker.allow(probeAt); allowed || probe != 0 {
		t.Fatalf("stale release cleared the newer probe: allowed %t probe %d", allowed, probe)
	}
	breaker.record(secondProbe, true, false, probeAt)
	if allowed, probe := breaker.allow(probeAt); !allowed || probe != 0 {
		t.Fatalf("successful second probe did not close circuit: allowed %t probe %d", allowed, probe)
	}
}
