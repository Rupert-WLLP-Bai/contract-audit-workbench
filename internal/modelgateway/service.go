// File metadata (manifest mirror):
// Purpose: FromEnv reads an explicit real-provider or local-only deterministic fixture profile. The fixture has no token-usage fields and cannot start in production. Related `modelgateway` operations include FromEnv, applyEnvIntOverrides, applyEnvInt64Overrides, applyEnvDurationOverrides.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-28
// Revision: r8
// Copyright: See LICENSE
// End file metadata.

package modelgateway

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"contractaudit/internal/jev"
	"contractaudit/internal/llmendpoint"
	"contractaudit/internal/model"
	"contractaudit/internal/platform/modelbudget"
)

const (
	maxRequestBytes  = 33 << 20 // 24 MiB PNG after base64 encoding plus JSON overhead
	maxResponseBytes = 1 << 20
	maxScopeBytes    = 16 << 10
)

type Config struct {
	Mode            string
	UpstreamBaseURL string
	UpstreamAPIKey  string
	// ProviderURL is the address the configuration ids of callers name. It is
	// normally LLM_BASE_URL; deployment tooling that fronts the provider with a
	// different gateway address sets it explicitly.
	ProviderURL             string
	ChatModel               string
	OCRModel                string
	WorkerCredential        string
	DocumentCredential      string
	FixtureChatContent      string
	FixtureOCRContent       string
	MaxConcurrency          int
	QueueCapacity           int
	RequestTimeout          time.Duration
	Retries                 int
	CircuitFailureThreshold int
	CircuitCooldown         time.Duration
	Budget                  modelbudget.Limits
	imageBudget             imageTokenBudget
	Jev                     JevConfig
}

// FromEnv reads an explicit real-provider or local-only deterministic fixture
// profile. The fixture has no token-usage fields and cannot start in production.
func FromEnv() (Config, error) {
	config := Config{
		Mode:                    strings.TrimSpace(os.Getenv("MODEL_GATEWAY_MODE")),
		UpstreamBaseURL:         strings.TrimRight(strings.TrimSpace(os.Getenv("LLM_BASE_URL")), "/"),
		UpstreamAPIKey:          strings.TrimSpace(os.Getenv("LLM_API_KEY")),
		ChatModel:               strings.TrimSpace(os.Getenv("LLM_MODEL")),
		OCRModel:                strings.TrimSpace(os.Getenv("OCR_MODEL")),
		WorkerCredential:        strings.TrimSpace(os.Getenv("WORKER_MODEL_TOKEN")),
		DocumentCredential:      strings.TrimSpace(os.Getenv("DOCUMENT_MODEL_TOKEN")),
		FixtureChatContent:      os.Getenv("MODEL_GATEWAY_FIXTURE_CHAT_CONTENT"),
		FixtureOCRContent:       os.Getenv("MODEL_GATEWAY_FIXTURE_OCR_CONTENT"),
		MaxConcurrency:          8,
		QueueCapacity:           32,
		RequestTimeout:          model.DefaultProviderRequestTimeout,
		Retries:                 1,
		CircuitFailureThreshold: 5,
		CircuitCooldown:         30 * time.Second,
		Budget: modelbudget.Limits{
			GlobalMaxInFlight: 32, TenantMaxInFlight: 4,
			GlobalCallsPerMinute: 600, TenantCallsPerMinute: 120,
			GlobalTokensPerMinute: 2_000_000, TenantTokensPerMinute: 400_000,
			MaxInputTokenReservation: 131_072, MaxOutputTokenReservation: model.ContractFactsMaxOutputTokens,
		},
	}
	if config.Mode == "" {
		config.Mode = "openai-compatible"
	}
	if config.ChatModel == "" {
		config.ChatModel = model.DefaultChatModel
	}
	if config.OCRModel == "" {
		config.OCRModel = model.DefaultOCRModel
	}
	if err := applyEnvIntOverrides(&config); err != nil {
		return Config{}, err
	}
	if err := applyEnvInt64Overrides(&config); err != nil {
		return Config{}, err
	}
	if err := applyEnvDurationOverrides(&config); err != nil {
		return Config{}, err
	}
	imageBudget, err := imageTokenBudgetFromEnv()
	if err != nil {
		return Config{}, err
	}
	config.imageBudget = imageBudget
	config.Budget.LeaseDuration = config.RequestTimeout + 30*time.Second
	config.Jev = jevConfigFromEnv()
	return config, nil
}

func applyEnvIntOverrides(config *Config) error {
	ints := []struct {
		name   string
		target *int
		min    int
		max    int
	}{
		{"MODEL_MAX_CONCURRENCY", &config.MaxConcurrency, 1, 1024},
		{"MODEL_QUEUE_CAPACITY", &config.QueueCapacity, 1, 4096},
		{"MODEL_RETRIES", &config.Retries, 0, 3},
		{"MODEL_CIRCUIT_FAILURES", &config.CircuitFailureThreshold, 1, 100},
		{"MODEL_GLOBAL_MAX_INFLIGHT", &config.Budget.GlobalMaxInFlight, 1, 10000},
		{"MODEL_TENANT_MAX_INFLIGHT", &config.Budget.TenantMaxInFlight, 1, 10000},
		{"MODEL_GLOBAL_CALLS_PER_MINUTE", &config.Budget.GlobalCallsPerMinute, 1, 1000000},
		{"MODEL_TENANT_CALLS_PER_MINUTE", &config.Budget.TenantCallsPerMinute, 1, 1000000},
	}
	for _, item := range ints {
		raw := strings.TrimSpace(os.Getenv(item.name))
		if raw == "" {
			continue
		}
		value, err := strconv.Atoi(raw)
		if err != nil || value < item.min || value > item.max {
			return fmt.Errorf("%s is outside its supported integer range", item.name)
		}
		*item.target = value
	}
	return nil
}

func applyEnvInt64Overrides(config *Config) error {
	for _, item := range []struct {
		name   string
		target *int64
	}{
		{"MODEL_GLOBAL_TOKENS_PER_MINUTE", &config.Budget.GlobalTokensPerMinute},
		{"MODEL_TENANT_TOKENS_PER_MINUTE", &config.Budget.TenantTokensPerMinute},
		{"MODEL_MAX_INPUT_TOKEN_RESERVATION", &config.Budget.MaxInputTokenReservation},
		{"MODEL_MAX_OUTPUT_TOKEN_RESERVATION", &config.Budget.MaxOutputTokenReservation},
	} {
		raw := strings.TrimSpace(os.Getenv(item.name))
		if raw == "" {
			continue
		}
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || value < 1 {
			return fmt.Errorf("%s must be a positive integer", item.name)
		}
		*item.target = value
	}
	return nil
}

func applyEnvDurationOverrides(config *Config) error {
	for _, item := range []struct {
		name   string
		target *time.Duration
		max    time.Duration
	}{
		{"MODEL_REQUEST_TIMEOUT", &config.RequestTimeout, 10 * time.Minute},
		{"MODEL_CIRCUIT_COOLDOWN", &config.CircuitCooldown, 10 * time.Minute},
	} {
		raw := strings.TrimSpace(os.Getenv(item.name))
		if raw == "" {
			continue
		}
		value, err := time.ParseDuration(raw)
		if err != nil || value <= 0 || value > item.max {
			return fmt.Errorf("%s must be a positive duration within the supported limit", item.name)
		}
		*item.target = value
	}
	return nil
}

// Backend provides the gateway's endpoint and fenced call operations.
type Backend interface {
	Ready(context.Context) error
	HasDatabase() bool
	LLMEndpoint(context.Context) (llmendpoint.Settings, bool, error)
	ReserveModelCall(ctx context.Context, caller string, scope model.DelegatedScope, modelRef string, attemptNumber int, inputUpperBound, outputUpperBound int64, limits modelbudget.Limits) (modelbudget.Lease, error)
	ReserveModelChatCall(ctx context.Context, caller string, scope model.DelegatedScope, modelRef string, attemptNumber int, inputUpperBound, outputUpperBound int64, limits modelbudget.Limits, providerIdentity string) (modelbudget.Lease, error)
	ReauthorizeModelScope(ctx context.Context, caller string, scope model.DelegatedScope) error
	FinishModelCall(ctx context.Context, lease modelbudget.Lease, result modelbudget.Result) error
}

type Service struct {
	backend       Backend
	config        Config
	client        *http.Client
	guardedClient *http.Client
	queue         chan struct{}
	concurrency   chan struct{}
	circuit       circuitBreaker
	catalogMu     sync.Mutex
	catalogAt     time.Time
	catalogKey    string
	catalogIDs    []string
	upstreamMu    sync.Mutex
	upstreamAt    time.Time
	upstreamCfg   upstreamConfig
	upstreamErr   error
	budgetStatus  []byte

	jev        JevConfig
	jevClient  *jev.Client
	jevQueue   chan struct{}
	jevSlots   chan struct{}
	jevCircuit circuitBreaker
	jevStatus  string
	jevReason  string
}

func New(backend Backend, config Config) (*Service, error) {
	config.Mode = strings.TrimSpace(config.Mode)
	config.UpstreamBaseURL = strings.TrimRight(strings.TrimSpace(config.UpstreamBaseURL), "/")
	if err := validateBaseConfig(backend, config); err != nil {
		return nil, err
	}
	if err := validateModeConfig(config); err != nil {
		return nil, err
	}
	if err := config.imageBudget.validate(); err != nil {
		return nil, err
	}
	service := newService(backend, config)
	service.jevStatus, service.jevReason, service.jevClient = normalizeJev(&service.jev, config.Budget)
	return service, nil
}

func validateBaseConfig(backend Backend, config Config) error {
	if missingBackend(backend) || (config.Mode != "openai-compatible" && config.Mode != "fixture") || !validServiceCredentials(config) || !validServiceCapacity(config) {
		return errors.New("model gateway configuration is incomplete or invalid")
	}
	return nil
}

func missingBackend(backend Backend) bool {
	if backend == nil {
		return true
	}
	value := reflect.ValueOf(backend)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	}
	return false
}

func validServiceCredentials(config Config) bool {
	return len(config.WorkerCredential) >= 32 && len(config.DocumentCredential) >= 32 && subtle.ConstantTimeCompare([]byte(config.WorkerCredential), []byte(config.DocumentCredential)) != 1
}

func validServiceCapacity(config Config) bool {
	return config.MaxConcurrency >= 1 && config.QueueCapacity >= 1 && config.RequestTimeout > 0 && config.CircuitFailureThreshold >= 1 && config.CircuitCooldown > 0 && config.Budget.LeaseDuration > 0
}

func validateModeConfig(config Config) error {
	if config.Mode == "fixture" {
		return validateFixtureConfig(config)
	}
	return validateUpstreamURL(config.UpstreamBaseURL)
}

func validateUpstreamURL(baseURL string) error {
	if baseURL == "" {
		return nil
	}
	endpoint, err := url.Parse(baseURL)
	if err != nil || endpoint.Host == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return errors.New("LLM_BASE_URL must be an HTTP(S) base URL without credentials or query")
	}
	return nil
}

func validateFixtureConfig(config Config) error {
	environment := strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	if environment != "development" && environment != "dev" && environment != "test" {
		return errors.New("local model fixture is disabled outside development and test")
	}
	if strings.TrimSpace(config.FixtureOCRContent) == "" {
		return errors.New("local model fixture OCR content must be explicitly configured")
	}
	if model.GatewayID(config.ChatModel) == model.GatewayID(config.OCRModel) {
		return errors.New("local model fixture requires distinct chat and OCR model identifiers")
	}
	return nil
}

func newService(backend Backend, config Config) *Service {
	return &Service{
		backend: backend, config: config, client: &http.Client{Timeout: config.RequestTimeout},
		budgetStatus:  encodeModelBudgetStatus(config),
		guardedClient: llmendpoint.GuardedClient(config.RequestTimeout),
		queue:         make(chan struct{}, config.QueueCapacity), concurrency: make(chan struct{}, config.MaxConcurrency),
		circuit: circuitBreaker{threshold: config.CircuitFailureThreshold, cooldown: config.CircuitCooldown},
		jev:     config.Jev, jevQueue: make(chan struct{}, jevQueueCapacity), jevSlots: make(chan struct{}, jevMaxConcurrency),
		jevCircuit: circuitBreaker{threshold: config.CircuitFailureThreshold, cooldown: config.CircuitCooldown},
	}
}
