// File metadata (manifest mirror):
// Purpose: Exercises gateway configuration from environment overrides and constructor rejection of invalid provider or fixture configuration.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package modelgateway

import (
	"contractaudit/internal/store"
	"testing"
	"time"
)

func TestGatewayFromEnvOverridesAndRejectsInvalidValues(t *testing.T) {
	for _, key := range []string{
		"MODEL_GATEWAY_MODE", "LLM_BASE_URL", "LLM_API_KEY", "LLM_MODEL", "OCR_MODEL",
		"MODEL_GATEWAY_FIXTURE_CHAT_CONTENT", "MODEL_GATEWAY_FIXTURE_OCR_CONTENT", "WORKER_MODEL_TOKEN", "DOCUMENT_MODEL_TOKEN",
		"MODEL_MAX_CONCURRENCY", "MODEL_QUEUE_CAPACITY", "MODEL_RETRIES", "MODEL_CIRCUIT_FAILURES",
		"MODEL_GLOBAL_MAX_INFLIGHT", "MODEL_TENANT_MAX_INFLIGHT", "MODEL_GLOBAL_CALLS_PER_MINUTE", "MODEL_TENANT_CALLS_PER_MINUTE",
		"MODEL_GLOBAL_TOKENS_PER_MINUTE", "MODEL_TENANT_TOKENS_PER_MINUTE", "MODEL_MAX_INPUT_TOKEN_RESERVATION", "MODEL_MAX_OUTPUT_TOKEN_RESERVATION",
		"MODEL_OCR_IMAGE_PROVIDER_URL", "MODEL_OCR_IMAGE_MODEL", "MODEL_OCR_IMAGE_TOKEN_UPPER_BOUND",
		"MODEL_REQUEST_TIMEOUT", "MODEL_CIRCUIT_COOLDOWN",
	} {
		t.Setenv(key, "")
	}
	t.Setenv("WORKER_MODEL_TOKEN", tokenFor("worker"))
	t.Setenv("DOCUMENT_MODEL_TOKEN", tokenFor("document"))

	t.Setenv("MODEL_GATEWAY_MODE", "fixture")
	defaults, err := FromEnv()
	if err != nil || defaults.RequestTimeout != 600*time.Second || defaults.Budget.LeaseDuration != 630*time.Second || defaults.Budget.MaxInputTokenReservation != 131072 || defaults.Budget.MaxOutputTokenReservation != 32000 || defaults.Budget.TenantTokensPerMinute != 400000 || defaults.Budget.GlobalTokensPerMinute != 2000000 {
		t.Fatalf("gateway defaults do not preserve the bounded facts profile and minute budgets: %+v err=%v", defaults.Budget, err)
	}
	t.Setenv("LLM_BASE_URL", "http://127.0.0.1:9999/v1/")
	t.Setenv("LLM_API_KEY", "provider-secret")
	t.Setenv("LLM_MODEL", "custom-chat")
	t.Setenv("OCR_MODEL", "custom-ocr")
	t.Setenv("MODEL_GATEWAY_FIXTURE_CHAT_CONTENT", "fixture answer")
	t.Setenv("MODEL_GATEWAY_FIXTURE_OCR_CONTENT", "fixture transcription")
	t.Setenv("MODEL_MAX_CONCURRENCY", "3")
	t.Setenv("MODEL_QUEUE_CAPACITY", "11")
	t.Setenv("MODEL_RETRIES", "2")
	t.Setenv("MODEL_CIRCUIT_FAILURES", "4")
	t.Setenv("MODEL_GLOBAL_MAX_INFLIGHT", "19")
	t.Setenv("MODEL_TENANT_MAX_INFLIGHT", "7")
	t.Setenv("MODEL_GLOBAL_CALLS_PER_MINUTE", "700")
	t.Setenv("MODEL_TENANT_CALLS_PER_MINUTE", "70")
	t.Setenv("MODEL_GLOBAL_TOKENS_PER_MINUTE", "900000")
	t.Setenv("MODEL_TENANT_TOKENS_PER_MINUTE", "90000")
	t.Setenv("MODEL_MAX_INPUT_TOKEN_RESERVATION", "12000")
	t.Setenv("MODEL_MAX_OUTPUT_TOKEN_RESERVATION", "6000")
	t.Setenv("MODEL_REQUEST_TIMEOUT", "45s")
	t.Setenv("MODEL_CIRCUIT_COOLDOWN", "17s")
	overrides, err := FromEnv()
	if err != nil {
		t.Fatalf("read overridden model gateway configuration: %v", err)
	}
	if overrides.Mode != "fixture" || overrides.UpstreamBaseURL != "http://127.0.0.1:9999/v1" || overrides.UpstreamAPIKey != "provider-secret" ||
		overrides.ChatModel != "custom-chat" || overrides.OCRModel != "custom-ocr" || overrides.FixtureChatContent != "fixture answer" ||
		overrides.FixtureOCRContent != "fixture transcription" || overrides.MaxConcurrency != 3 || overrides.QueueCapacity != 11 ||
		overrides.Retries != 2 || overrides.CircuitFailureThreshold != 4 || overrides.Budget.GlobalMaxInFlight != 19 ||
		overrides.Budget.TenantMaxInFlight != 7 || overrides.Budget.GlobalCallsPerMinute != 700 || overrides.Budget.TenantCallsPerMinute != 70 ||
		overrides.Budget.GlobalTokensPerMinute != 900000 || overrides.Budget.TenantTokensPerMinute != 90000 ||
		overrides.Budget.MaxInputTokenReservation != 12000 || overrides.Budget.MaxOutputTokenReservation != 6000 ||
		overrides.RequestTimeout != 45*time.Second || overrides.CircuitCooldown != 17*time.Second || overrides.Budget.LeaseDuration != 75*time.Second {
		t.Fatalf("model gateway environment overrides were not applied: %+v", overrides)
	}

	for _, item := range []struct {
		name  string
		value string
	}{
		{name: "MODEL_MAX_CONCURRENCY", value: "0"},
		{name: "MODEL_RETRIES", value: "4"},
		{name: "MODEL_GLOBAL_TOKENS_PER_MINUTE", value: "not-a-number"},
		{name: "MODEL_REQUEST_TIMEOUT", value: "0s"},
	} {
		t.Run(item.name, func(t *testing.T) {
			t.Setenv(item.name, item.value)
			if _, err := FromEnv(); err == nil {
				t.Fatalf("invalid %s=%q was accepted", item.name, item.value)
			}
		})
	}
}

func TestGatewayNewRejectsInvalidProviderAndFixtureConfiguration(t *testing.T) {
	st := &store.Store{}
	base := gatewayTestConfig("openai-compatible", "")
	for _, item := range []struct {
		name   string
		mutate func(*Config)
	}{
		{name: "missing store", mutate: func(c *Config) {}},
		{name: "duplicate credentials", mutate: func(c *Config) { c.DocumentCredential = c.WorkerCredential }},
		{name: "short credential", mutate: func(c *Config) { c.WorkerCredential = "short" }},
		{name: "zero concurrency", mutate: func(c *Config) { c.MaxConcurrency = 0 }},
		{name: "empty queue", mutate: func(c *Config) { c.QueueCapacity = 0 }},
		{name: "invalid provider scheme", mutate: func(c *Config) { c.UpstreamBaseURL = "ftp://provider.example/v1" }},
		{name: "provider credentials in URL", mutate: func(c *Config) { c.UpstreamBaseURL = "https://user:pass@provider.example/v1" }},
		{name: "provider query", mutate: func(c *Config) { c.UpstreamBaseURL = "https://provider.example/v1?token=x" }},
		{name: "fixture outside test", mutate: func(c *Config) { c.Mode = "fixture"; c.FixtureOCRContent = "text" }},
	} {
		t.Run(item.name, func(t *testing.T) {
			config := base
			item.mutate(&config)
			var target *store.Store = st
			if item.name == "missing store" {
				target = nil
			}
			if item.name == "fixture outside test" {
				t.Setenv("APP_ENV", "production")
			}
			if _, err := New(target, config); err == nil {
				t.Fatalf("invalid gateway configuration %q was accepted", item.name)
			}
		})
	}
}
