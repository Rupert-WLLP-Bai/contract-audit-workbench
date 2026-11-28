// File metadata (manifest mirror):
// Purpose: FromEnv reads an explicit real-provider or local-only deterministic fixture profile. The fixture has no token-usage fields and cannot start in production. Related `modelgateway` operations include FromEnv, applyEnvIntOverrides, applyEnvInt64Overrides, applyEnvDurationOverrides.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-14
// Revision: r7
// Copyright: See LICENSE
// End file metadata.

package modelgateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"slices"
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

func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health/live", s.live)
	mux.HandleFunc("/health/ready", s.ready)
	mux.HandleFunc("/health", s.live)
	mux.HandleFunc("/ready", s.ready)
	mux.HandleFunc("/v1/models", s.models)
	mux.HandleFunc("/v1/chat/completions", s.chatCompletions)
	mux.HandleFunc("/v1/systemone", s.systemOne)
	mux.HandleFunc("/health/jev", s.jevHealth)
	mux.HandleFunc("/health/model-budget", s.modelBudgetHealth)
	return mux
}

func (s *Service) live(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "model"})
}

func (s *Service) ready(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if s.backend == nil || s.backend.Ready(ctx) != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable", "service": "model"})
		return
	}
	if err := s.readyProvider(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable", "service": "model", "dependency": "provider"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready", "service": "model", "mode": s.config.Mode})
}

func (s *Service) readyProvider(ctx context.Context) error {
	if s.config.Mode == "fixture" {
		return nil
	}
	upstream, err := s.upstreamFor(ctx)
	if err != nil {
		return err
	}
	ids, err := s.fetchCatalogFrom(ctx, upstream)
	if err != nil {
		return err
	}
	if !containsModel(ids, upstream.ChatModel) || !containsModel(ids, upstream.OCRModel) {
		return errors.New("configured model is absent from upstream catalog")
	}
	return nil
}

func (s *Service) models(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if _, ok := s.authenticate(w, r); !ok {
		return
	}
	ids, err := s.catalog(r.Context())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "model catalog is unavailable"})
		return
	}
	items := make([]map[string]string, 0, len(ids))
	for _, id := range ids {
		items = append(items, map[string]string{"id": id, "object": "model"})
	}
	writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": items})
}

type chatRequest struct {
	caller          string
	body            []byte
	requestedModel  string
	requestedTokens int
	inputTokens     int64
	scope           model.DelegatedScope
	upstream        upstreamConfig
	frozenMatches   bool
	configurationID string
	structured      bool
}

func (r chatRequest) contractMatches() bool {
	id, enabled, err := model.StructuredConfigurationIDFor(r.upstream.ProviderURL, r.upstream.ChatModel, r.upstream.OCRModel)
	return err == nil && id != "" && id == r.configurationID && enabled == r.structured
}

func (s *Service) chatCompletions(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	caller, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	s.serveChatCompletions(w, r, caller)
}

func (s *Service) serveChatCompletions(w http.ResponseWriter, r *http.Request, caller string) {
	ctx, release, probe, ok := s.acquireChatCapacity(w, r)
	if !ok {
		return
	}
	defer release()
	request, ok := s.readChatRequest(w, r, caller)
	if !ok {
		return
	}
	s.runChatAttempts(w, ctx, request, probe)
}

func (s *Service) acquireChatCapacity(w http.ResponseWriter, r *http.Request) (context.Context, func(), circuitProbe, bool) {
	select {
	case s.queue <- struct{}{}:
	default:
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "model gateway capacity is full", "code": "model_queue_full"})
		return nil, nil, 0, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), s.config.RequestTimeout)
	select {
	case s.concurrency <- struct{}{}:
	case <-ctx.Done():
		<-s.queue
		cancel()
		writeModelContextError(w, ctx.Err())
		return nil, nil, 0, false
	}
	allowed, probe := s.circuit.allow(time.Now())
	if !allowed {
		<-s.concurrency
		<-s.queue
		cancel()
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "model provider circuit is open", "code": "model_circuit_open"})
		return nil, nil, 0, false
	}
	return ctx, func() { s.circuit.release(probe); <-s.concurrency; <-s.queue; cancel() }, probe, true
}

func (s *Service) readChatRequest(w http.ResponseWriter, r *http.Request, caller string) (chatRequest, bool) {
	body, requestedModel, requestedTokens, scope, err := decodeRequest(w, r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid OpenAI-compatible request"})
		return chatRequest{}, false
	}
	upstream, err := s.upstreamFor(r.Context())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "model upstream configuration is unavailable", "code": "model_upstream_unavailable"})
		return chatRequest{}, false
	}
	identity, structured, contractErr := model.StructuredConfigurationIDFor(upstream.ProviderURL, upstream.ChatModel, upstream.OCRModel)
	frozenMatches := upstream.matchesFrozenIdentity(scope, identity, structured)
	if contractErr != nil || !validStructuredRequest(body, structured, requestedModel, upstream.ChatModel, scope, frozenMatches) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "model output configuration is invalid", "code": "model_configuration_changed"})
		return chatRequest{}, false
	}

	if scope.Kind == "execution_prepare" || (scope.Action == "embedded_prepare_parse" && (caller != "document" || scope.Kind != "document" || model.GatewayID(requestedModel) != model.GatewayID(upstream.OCRModel) || !validEmbeddedOCRRequest(body, embeddedOCRPayloadDigest(scope)))) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "scope is restricted to selected document OCR", "code": "model_scope_unavailable"})
		return chatRequest{}, false
	}
	if !upstream.allows(requestedModel) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "requested model is not configured", "code": "model_not_configured"})
		return chatRequest{}, false
	}
	inputTokens := s.config.imageBudget.inputUpperBound(body, requestedModel, upstream, s.config.Budget.MaxInputTokenReservation)
	if inputTokens > s.config.Budget.MaxInputTokenReservation || int64(requestedTokens) > s.config.Budget.MaxOutputTokenReservation {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "requested token bound exceeds the configured reservation", "code": "model_token_bound_exceeded"})
		return chatRequest{}, false
	}
	return chatRequest{caller: caller, body: body, requestedModel: requestedModel, requestedTokens: requestedTokens, inputTokens: inputTokens, scope: scope, upstream: upstream, frozenMatches: scope.Kind != "document" || frozenMatches, configurationID: identity, structured: structured}, true
}

func (s *Service) runChatAttempts(w http.ResponseWriter, ctx context.Context, request chatRequest, probe circuitProbe) {
	for attempt := 1; attempt <= s.config.Retries+1; attempt++ {
		if !s.runChatAttempt(w, ctx, request, probe, attempt) {
			return
		}
	}
}

func (s *Service) runChatAttempt(w http.ResponseWriter, ctx context.Context, request chatRequest, probe circuitProbe, attempt int) bool {
	lease, ok := s.reserveChatAttempt(w, ctx, request, attempt)
	if !ok {
		return false
	}
	return s.runReservedChatAttempt(w, ctx, request, probe, attempt, lease)
}

func (s *Service) runReservedChatAttempt(w http.ResponseWriter, ctx context.Context, request chatRequest, probe circuitProbe, attempt int, lease modelbudget.Lease) bool {
	if !request.frozenMatches {
		if err := s.finishChatAttempt(lease, "failed", "model_configuration_changed", nil, true); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "model usage could not be recorded", "code": "model_usage_unavailable"})
			return false
		}
		writeJSON(w, http.StatusConflict, map[string]string{"error": "model configuration no longer matches the configured endpoint", "code": "model_configuration_changed"})
		return false
	}
	if !s.authorizeReservedDispatch(w, ctx, request.caller, request.scope, lease) {
		return false
	}
	if !request.contractMatches() {
		if err := s.finishChatAttempt(lease, "failed", "model_configuration_changed", nil, true); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "model usage could not be recorded", "code": "model_usage_unavailable"})
			return false
		}
		writeJSON(w, http.StatusConflict, map[string]string{"error": "model configuration no longer matches the configured endpoint", "code": "model_configuration_changed"})
		return false
	}
	response, status, usage, requestErr, retryable, preDispatch := s.dispatchUpstream(ctx, request.upstream, request.requestedModel, request.body)
	modelStatus, errorCode := chatAttemptResult(requestErr, status)
	return s.settleAndRespondChatAttempt(w, ctx, request, probe, attempt, lease, response, status, usage, requestErr, retryable, preDispatch, modelStatus, errorCode)
}

// Recheck immediately before sending; settlement of an already sent call remains independent.
func (s *Service) authorizeReservedDispatch(w http.ResponseWriter, ctx context.Context, caller string, scope model.DelegatedScope, lease modelbudget.Lease) bool {
	if err := s.backend.ReauthorizeModelScope(ctx, caller, scope); err != nil {
		if finishErr := s.finishChatAttempt(lease, "failed", "model_scope_unavailable", nil, true); finishErr != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "model usage could not be recorded", "code": "model_usage_unavailable"})
			return false
		}
		writeChatReauthorizationError(w, err)
		return false
	}
	return true
}

func (s *Service) reserveChatAttempt(w http.ResponseWriter, ctx context.Context, request chatRequest, attempt int) (modelbudget.Lease, bool) {
	if !request.contractMatches() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "model configuration is unavailable", "code": "model_configuration_changed"})
		return modelbudget.Lease{}, false
	}
	lease, err := s.backend.ReserveModelChatCall(ctx, request.caller, request.scope, request.requestedModel, attempt,
		request.inputTokens, int64(request.requestedTokens), s.config.Budget, request.configurationID)
	if errors.Is(err, modelbudget.ErrConfigurationChanged) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "frozen model configuration no longer matches the configured endpoint", "code": "model_configuration_changed"})
		return modelbudget.Lease{}, false
	}
	if err != nil {
		writeReservationError(w, err, modelReservationErrors)
		return modelbudget.Lease{}, false
	}
	return lease, true
}

func (s *Service) settleAndRespondChatAttempt(w http.ResponseWriter, ctx context.Context, request chatRequest, probe circuitProbe, attempt int, lease modelbudget.Lease, response []byte, status int, usage *model.TokenUsage, requestErr error, retryable, preDispatch bool, modelStatus, errorCode string) bool {
	if err := s.finishChatAttempt(lease, modelStatus, errorCode, usage, preDispatch); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "model usage could not be recorded", "code": "model_usage_unavailable"})
		return false
	}
	// A sent request without both provider token counts is financially unknown. Starting a
	// blind retry would create another billable physical call while retaining
	// the first call's conservative money hold.
	if !preDispatch && !usageSupportsRetry(usage) {
		retryable = false
	}
	return s.respondToChatAttempt(w, ctx, request, probe, attempt, response, status, requestErr, retryable)
}

func usageSupportsRetry(usage *model.TokenUsage) bool {
	return usage != nil && usage.InputTokens != nil && usage.OutputTokens != nil && *usage.InputTokens >= 0 && *usage.OutputTokens >= 0
}

func chatAttemptResult(requestErr error, status int) (string, string) {
	if requestErr == nil && status >= 200 && status < 300 {
		return "completed", ""
	}
	return "failed", requestErrCode(requestErr, status)
}

func (s *Service) finishChatAttempt(lease modelbudget.Lease, status, errorCode string, usage *model.TokenUsage, preDispatch bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return s.backend.FinishModelCall(ctx, lease, modelbudget.Result{
		Status: status, ErrorCode: errorCode, Usage: usage, OccurredAt: time.Now().UTC(), PreDispatchFailure: preDispatch,
	})
}

func (s *Service) respondToChatAttempt(w http.ResponseWriter, ctx context.Context, request chatRequest, probe circuitProbe, attempt int, response []byte, status int, requestErr error, retryable bool) bool {
	if requestErr != nil {
		return s.respondToChatError(w, probe, attempt, requestErr, retryable)
	}
	return s.respondToChatStatus(w, ctx, request, probe, attempt, response, status, retryable)
}

func (s *Service) respondToChatStatus(w http.ResponseWriter, ctx context.Context, request chatRequest, probe circuitProbe, attempt int, response []byte, status int, retryable bool) bool {
	if status >= 500 && retryable && attempt <= s.config.Retries {
		s.circuit.record(probe, false, true, time.Now())
		return true
	}
	s.circuit.record(probe, status >= 200 && status < 300, status >= 500, time.Now())
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		code := "model_provider_failed"
		if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
			if format, ok := structuredFormatField(request.body); ok && format != nil {
				code = "model_structured_request_rejected"
			}
		}
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "model provider request failed", "code": code})
		return false
	}
	s.writeAuthorizedChatResponse(w, ctx, request, status, response)
	return false
}

func (s *Service) writeAuthorizedChatResponse(w http.ResponseWriter, ctx context.Context, request chatRequest, status int, response []byte) {
	if err := s.backend.ReauthorizeModelScope(ctx, request.caller, request.scope); err != nil {
		writeChatReauthorizationError(w, err)
		return
	}
	writeChatResponse(w, s.config.Mode, status, response)
}

func (s *Service) respondToChatError(w http.ResponseWriter, probe circuitProbe, attempt int, err error, retryable bool) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		s.circuit.record(probe, false, true, time.Now())
		writeModelContextError(w, err)
		return false
	}
	s.circuit.record(probe, false, true, time.Now())
	if retryable && attempt <= s.config.Retries {
		return true
	}
	writeJSON(w, http.StatusBadGateway, map[string]string{"error": "model provider request failed", "code": "model_provider_failed"})
	return false
}

func writeChatReauthorizationError(w http.ResponseWriter, err error) {
	if errors.Is(err, modelbudget.ErrScopeUnavailable) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "current model scope is unavailable", "code": "model_scope_unavailable"})
		return
	}
	writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "model scope could not be rechecked", "code": "model_scope_unavailable"})
}

func writeChatResponse(w http.ResponseWriter, mode string, status int, response []byte) {
	w.Header().Set("Content-Type", "application/json")
	if mode == "fixture" {
		w.Header().Set("X-Model-Backend", "local-fixture")
	}
	w.WriteHeader(status)
	_, _ = w.Write(response)
}

type reservationErrorMessages struct {
	budget          string
	budgetCode      string
	unavailable     string
	unavailableCode string
}

var modelReservationErrors = reservationErrorMessages{
	budget: "model call quota is exhausted", budgetCode: "model_budget_exhausted",
	unavailable: "model call could not be reserved", unavailableCode: "model_budget_unavailable",
}
var jevReservationErrors = reservationErrorMessages{
	budget: "advisory call quota is exhausted", budgetCode: "jev_budget_exhausted",
	unavailable: "advisory call could not be reserved", unavailableCode: "jev_budget_unavailable",
}

func writeReservationError(w http.ResponseWriter, err error, messages reservationErrorMessages) {
	switch {
	case errors.Is(err, modelbudget.ErrExceeded):
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": messages.budget, "code": messages.budgetCode})
	case errors.Is(err, modelbudget.ErrScopeUnavailable):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "current model scope is unavailable", "code": "model_scope_unavailable"})
	default:
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": messages.unavailable, "code": messages.unavailableCode})
	}
}

func requireMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	if r.Method == method {
		return true
	}
	w.Header().Set("Allow", method)
	w.WriteHeader(http.StatusMethodNotAllowed)
	return false
}

func (s *Service) authenticate(w http.ResponseWriter, r *http.Request) (string, bool) {
	values := r.Header.Values("X-Contract-Service-Key")
	if len(values) != 1 {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "service authentication required", "code": "service_unauthenticated"})
		return "", false
	}
	credential := []byte(values[0])
	workerOK := subtle.ConstantTimeCompare(credential, []byte(s.config.WorkerCredential)) == 1
	documentOK := subtle.ConstantTimeCompare(credential, []byte(s.config.DocumentCredential)) == 1
	if workerOK == documentOK {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "service authentication required", "code": "service_unauthenticated"})
		return "", false
	}
	if workerOK {
		return "worker", true
	}
	return "document", true
}

func decodeRequest(w http.ResponseWriter, r *http.Request) ([]byte, string, int, model.DelegatedScope, error) {
	body := http.MaxBytesReader(w, r.Body, maxRequestBytes)
	defer body.Close()
	// A declared oversized request is already invalid; do not buffer its body.
	// Unknown-length requests still pass through MaxBytesReader below.
	if r.ContentLength > maxRequestBytes {
		return nil, "", 0, model.DelegatedScope{}, errors.New("request body is invalid")
	}
	payload, err := readChatPayload(body, r.ContentLength)
	if err != nil || len(payload) == 0 {
		return nil, "", 0, model.DelegatedScope{}, errors.New("request body is invalid")
	}
	var request struct {
		Model     string `json:"model"`
		Stream    bool   `json:"stream"`
		MaxTokens int    `json:"max_tokens"`
	}
	if err := json.Unmarshal(payload, &request); err != nil || strings.TrimSpace(request.Model) == "" || request.Stream || request.MaxTokens < 1 {
		return nil, "", 0, model.DelegatedScope{}, errors.New("request model, stream mode, or max_tokens is invalid")
	}
	scope, err := decodeDelegatedScope(r)
	if err != nil {
		return nil, "", 0, model.DelegatedScope{}, err
	}
	return payload, strings.TrimSpace(request.Model), request.MaxTokens, scope, nil
}

func validStructuredRequest(body []byte, enabled bool, requestedModel, reviewModel string, scope model.DelegatedScope, frozenMatch bool) bool {
	format, ok := structuredFormatField(body)
	if !ok {
		return false
	}
	if format == nil {
		return true
	}
	if len(format) > 4096 {
		return false
	}
	if !enabled || !frozenMatch || model.GatewayID(requestedModel) != model.GatewayID(reviewModel) || scope.Kind != "execution" || scope.ConfigurationID == "" {
		return false
	}
	var actual bytes.Buffer
	if json.Compact(&actual, format) != nil {
		return false
	}
	for _, kind := range []string{"warranty", "cloud_contract", "contract_facts"} {
		var expected bytes.Buffer
		if json.Compact(&expected, model.StructuredResponseFormat(kind)) == nil && bytes.Equal(actual.Bytes(), expected.Bytes()) {
			return true
		}
	}
	return false
}

// structuredFormatField scans already-validated JSON without copying large values.
func structuredFormatField(body []byte) ([]byte, bool) {
	i := 0
	skip := func() {
		for i < len(body) && (body[i] == ' ' || body[i] == '\n' || body[i] == '\r' || body[i] == '\t') {
			i++
		}
	}
	skip()
	if i >= len(body) || body[i] != '{' {
		return nil, false
	}
	i++
	seen := map[string]bool{}
	var format []byte
	for {
		skip()
		if i >= len(body) {
			return nil, false
		}
		if body[i] == '}' {
			return format, true
		}
		if body[i] != '"' {
			return nil, false
		}
		start := i
		i++
		for i < len(body) {
			if body[i] == '\\' {
				i += 2
				continue
			}
			if body[i] == '"' {
				i++
				break
			}
			i++
		}
		var key string
		if i > len(body) || json.Unmarshal(body[start:i], &key) != nil {
			return nil, false
		}
		folded := strings.ToLower(key)
		if seen[folded] {
			return nil, false
		}
		seen[folded] = true
		if strings.EqualFold(key, "response_format") && key != "response_format" {
			return nil, false
		}
		skip()
		if i >= len(body) || body[i] != ':' {
			return nil, false
		}
		i++
		skip()
		start = i
		depth := 0
		quoted := false
		escaped := false
		for i < len(body) {
			c := body[i]
			if quoted {
				if escaped {
					escaped = false
				} else if c == '\\' {
					escaped = true
				} else if c == '"' {
					quoted = false
				}
				i++
				continue
			}
			if c == '"' {
				quoted = true
				i++
				continue
			}
			if c == '{' || c == '[' {
				depth++
			} else if c == '}' || c == ']' {
				if depth == 0 {
					break
				}
				depth--
			} else if c == ',' && depth == 0 {
				break
			}
			i++
		}
		if start == i {
			return nil, false
		}
		if key == "response_format" {
			format = bytes.TrimSpace(body[start:i])
		}
		skip()
		if i >= len(body) {
			return nil, false
		}
		if body[i] == '}' {
			return format, true
		}
		if body[i] != ',' {
			return nil, false
		}
		i++
	}
}

// readChatPayload keeps large known-length requests to one final buffer after
// at least half the advertised body has actually arrived. Content-Length is
// only an allocation hint: the caller validates and reserves the bytes read.
func readChatPayload(body io.Reader, declared int64) ([]byte, error) {
	if declared < 128<<10 {
		return io.ReadAll(body)
	}
	half := declared / 2
	first, err := io.ReadAll(io.LimitReader(body, half))
	if err != nil || int64(len(first)) < half {
		return first, err
	}
	payload := make([]byte, int(declared)+1)
	length := copy(payload, first)
	for length < len(payload) {
		n, readErr := body.Read(payload[length:])
		length += n
		if readErr != nil {
			if readErr == io.EOF {
				return payload[:length], nil
			}
			return nil, readErr
		}
	}
	// A mismatched declaration is never used as the reservation length.
	rest, err := io.ReadAll(body)
	if err != nil {
		return nil, err
	}
	return append(payload, rest...), nil
}

func decodeDelegatedScope(r *http.Request) (model.DelegatedScope, error) {
	values := r.Header.Values("X-Audit-Execution-Scope")
	if len(values) != 1 || len(values[0]) > maxScopeBytes {
		return model.DelegatedScope{}, errors.New("delegated model scope is missing")
	}
	var scope model.DelegatedScope
	decoder := json.NewDecoder(strings.NewReader(values[0]))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&scope); err != nil || decoder.Decode(new(any)) != io.EOF {
		return model.DelegatedScope{}, errors.New("delegated model scope is invalid")
	}
	return scope, nil
}

func (s *Service) dispatch(ctx context.Context, modelID string, body []byte) ([]byte, int, *model.TokenUsage, error, bool, bool) {
	upstream, err := s.upstreamFor(ctx)
	if err != nil {
		return nil, http.StatusServiceUnavailable, nil, err, false, true
	}
	return s.dispatchUpstream(ctx, upstream, modelID, body)
}

func (s *Service) dispatchUpstream(ctx context.Context, upstream upstreamConfig, modelID string, body []byte) ([]byte, int, *model.TokenUsage, error, bool, bool) {
	if s.config.Mode == "fixture" {
		return s.fixtureResponse(modelID, body), http.StatusOK, nil, nil, false, false
	}
	if upstream.BaseURL == "" {
		return nil, http.StatusServiceUnavailable, nil, errors.New("model upstream is not configured"), false, true
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, upstream.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, http.StatusBadGateway, nil, err, false, true
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	if upstream.APIKey != "" {
		request.Header.Set("Authorization", "Bearer "+upstream.APIKey)
	}
	response, err := s.clientFor(upstream).Do(request)
	if err != nil {
		return nil, http.StatusBadGateway, nil, err, retryableTransport(err, ctx), false
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return nil, http.StatusBadGateway, nil, err, true, false
	}
	if len(responseBody) > maxResponseBytes {
		return nil, http.StatusBadGateway, nil, errors.New("model provider response exceeds the size limit"), false, false
	}
	return responseBody, response.StatusCode, reportedUsage(responseBody), nil, response.StatusCode >= 500, false
}

func (s *Service) fixtureResponse(modelID string, body []byte) []byte {
	var request struct {
		Model string `json:"model"`
	}
	_ = json.Unmarshal(body, &request)
	content := s.config.FixtureChatContent
	if model.GatewayID(modelID) == model.GatewayID(s.config.OCRModel) {
		content = s.config.FixtureOCRContent
	} else if strings.TrimSpace(content) == "" {
		if derived, ok := fixturePlannerAnswer(body); ok {
			content = derived
		} else if derived, ok := fixtureWarrantyAnswer(body); ok {
			content = derived
		}
	}
	digest := sha256.Sum256(body)
	return mustJSON(map[string]any{
		"id": "chatcmpl-fixture-" + hex.EncodeToString(digest[:8]), "object": "chat.completion", "created": 0,
		"model":   "local-fixture/" + model.GatewayID(request.Model),
		"choices": []any{map[string]any{"index": 0, "message": map[string]string{"role": "assistant", "content": content}, "finish_reason": "stop"}},
	})
}

type fixturePlannerInput struct {
	Scope []string `json:"scope"`
	Gaps  []struct {
		ID         string `json:"id"`
		Domain     string `json:"domain"`
		Capability string `json:"capability"`
	} `json:"gaps"`
	Tools []struct {
		ID           string   `json:"id"`
		Domain       string   `json:"domain"`
		Capabilities []string `json:"capabilities"`
	} `json:"tools"`
	PreviouslyCalled []struct {
		ToolID               string `json:"tool_id"`
		GapID                string `json:"gap_id"`
		NewEvidenceAvailable bool   `json:"new_evidence_available"`
	} `json:"previously_called"`
}

type fixturePlanCall struct {
	ToolID string `json:"tool_id"`
	Domain string `json:"domain"`
	GapID  string `json:"gap_id"`
	Reason string `json:"reason"`
}

func fixturePlannerAnswer(body []byte) (string, bool) {
	messages, ok := decodeFixturePlannerMessages(body)
	if !ok {
		return "", false
	}
	var input fixturePlannerInput
	if json.Unmarshal([]byte(messages[1].Content), &input) != nil || !validFixturePlannerInput(input) {
		return "", false
	}
	calls, ok := buildFixturePlannerCalls(input)
	if !ok {
		return "", false
	}
	encoded, err := json.Marshal(struct {
		Calls []fixturePlanCall `json:"calls"`
	}{Calls: calls})
	if err != nil {
		return "", false
	}
	return string(encoded), true
}

func decodeFixturePlannerMessages(body []byte) ([]struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}, bool) {
	if len(body) == 0 || len(body) > 256<<10 {
		return nil, false
	}
	var request struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if json.Unmarshal(body, &request) != nil || len(request.Messages) != 2 || request.Messages[0].Role != "system" || request.Messages[1].Role != "user" {
		return nil, false
	}
	return request.Messages, true
}

func validFixturePlannerInput(input fixturePlannerInput) bool {
	return len(input.Scope) > 0 && len(input.Scope) <= 5 && len(input.Gaps) > 0 && len(input.Gaps) <= 16 &&
		len(input.Tools) > 0 && len(input.Tools) <= 32 && len(input.PreviouslyCalled) <= 128
}

func buildFixturePlannerCalls(input fixturePlannerInput) ([]fixturePlanCall, bool) {
	called := make(map[string]bool, len(input.PreviouslyCalled))
	for _, prior := range input.PreviouslyCalled {
		called[prior.GapID+"\x00"+prior.ToolID] = !prior.NewEvidenceAvailable
	}
	calls := make([]fixturePlanCall, 0, len(input.Gaps))
	for _, gap := range input.Gaps {
		if gap.ID == "" || gap.Domain == "" || gap.Capability == "" {
			return nil, false
		}
		if call, ok := fixtureCallForGap(gap.ID, gap.Domain, gap.Capability, input.Tools, called); ok {
			calls = append(calls, call)
		}
	}
	return calls, true
}

func fixtureCallForGap(gapID, domain, capability string, tools []struct {
	ID           string   `json:"id"`
	Domain       string   `json:"domain"`
	Capabilities []string `json:"capabilities"`
}, called map[string]bool) (fixturePlanCall, bool) {
	for _, tool := range tools {
		if tool.ID == "" || tool.Domain != domain || called[gapID+"\x00"+tool.ID] {
			continue
		}
		if hasFixtureCapability(tool.Capabilities, capability) {
			return fixturePlanCall{ToolID: tool.ID, Domain: domain, GapID: gapID,
				Reason: "fixture selected a registered tool for this requested gap"}, true
		}
	}
	return fixturePlanCall{}, false
}

func hasFixtureCapability(capabilities []string, wanted string) bool {
	return slices.Contains(capabilities, wanted)
}

// fixtureWarrantyAnswer answers a review prompt with the evidence lines that
// prompt already carries.
//
// The fixture is a deterministic stub, not a model: it never invents a
// citation, it re-uses the material spans the prompt itself embeds, so the
// deterministic citation verification and location stages still exercise the
// real pipeline. An explicit MODEL_GATEWAY_FIXTURE_CHAT_CONTENT replaces this
// answer; a prompt without material spans keeps it too.
type fixtureWarrantyMessage struct {
	Content string `json:"content"`
}

func fixtureWarrantyAnswer(body []byte) (string, bool) {
	var request struct {
		Messages []fixtureWarrantyMessage `json:"messages"`
	}
	if err := json.Unmarshal(body, &request); err != nil {
		return "", false
	}
	quotes := fixtureWarrantyQuotes(request.Messages)
	if len(quotes) == 0 {
		return "", false
	}
	answer, err := json.Marshal(map[string]any{
		"claim": "采购文件与合同草稿的质保期要求不一致", "relation": "conflict",
		"disposition": "confirm_risk", "quotes": quotes,
	})
	if err != nil {
		return "", false
	}
	return string(answer), true
}

func fixtureWarrantyQuotes(messages []fixtureWarrantyMessage) []map[string]string {
	quotes := make([]map[string]string, 0, len(messages))
	var documentID string
	for _, message := range messages {
		for line := range strings.SplitSeq(message.Content, "\n") {
			if _, rest, ok := strings.Cut(line, "document_id="); ok {
				documentID, _, _ = strings.Cut(strings.TrimSpace(rest), " ")
				continue
			}
			text, ok := strings.CutPrefix(line, "正文：")
			if !ok || documentID == "" {
				continue
			}
			if text = strings.TrimSpace(text); text != "" {
				quotes = append(quotes, map[string]string{"document_id": documentID, "quote": text})
			}
		}
	}
	return quotes
}

func (s *Service) catalog(ctx context.Context) ([]string, error) {
	upstream, err := s.upstreamFor(ctx)
	if err != nil {
		return nil, err
	}
	if s.config.Mode == "fixture" {
		return []string{model.GatewayID(upstream.ChatModel), model.GatewayID(upstream.OCRModel)}, nil
	}
	key := catalogCacheKey(upstream)
	s.catalogMu.Lock()
	if time.Since(s.catalogAt) < 5*time.Second && s.catalogIDs != nil && s.catalogKey == key {
		ids := append([]string(nil), s.catalogIDs...)
		s.catalogMu.Unlock()
		return ids, nil
	}
	s.catalogMu.Unlock()
	ids, err := s.fetchCatalogFrom(ctx, upstream)
	if err != nil {
		return nil, err
	}
	s.catalogMu.Lock()
	s.catalogIDs = append([]string(nil), ids...)
	s.catalogAt = time.Now()
	s.catalogKey = key
	s.catalogMu.Unlock()
	return ids, nil
}

func catalogCacheKey(upstream upstreamConfig) string {
	return strconv.FormatInt(upstream.Revision, 10) + "|" + upstream.BaseURL
}

func (s *Service) fetchCatalog(ctx context.Context) ([]string, error) {
	upstream, err := s.upstreamFor(ctx)
	if err != nil {
		return nil, err
	}
	return s.fetchCatalogFrom(ctx, upstream)
}

func (s *Service) fetchCatalogFrom(ctx context.Context, upstream upstreamConfig) ([]string, error) {
	response, err := s.catalogResponse(ctx, upstream)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	return decodeCatalog(response.Body)
}

func (s *Service) catalogResponse(ctx context.Context, upstream upstreamConfig) (*http.Response, error) {
	if upstream.BaseURL == "" {
		return nil, errors.New("model upstream is not configured")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, upstream.BaseURL+"/models", nil)
	if err != nil {
		return nil, err
	}
	if upstream.APIKey != "" {
		request.Header.Set("Authorization", "Bearer "+upstream.APIKey)
	}
	response, err := s.clientFor(upstream).Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("model catalog returned HTTP %d", response.StatusCode)
	}
	return response, nil
}

func decodeCatalog(body io.Reader) ([]string, error) {
	var catalog struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	decoder := json.NewDecoder(io.LimitReader(body, maxResponseBytes+1))
	if err := decoder.Decode(&catalog); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(catalog.Data))
	for _, item := range catalog.Data {
		if id := strings.TrimSpace(item.ID); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, errors.New("model catalog is empty")
	}
	return ids, nil
}

func containsModel(ids []string, configured string) bool {
	want := model.GatewayID(configured)
	for _, id := range ids {
		if model.GatewayID(id) == want {
			return true
		}
	}
	return false
}

func reportedUsage(payload []byte) *model.TokenUsage {
	var response struct {
		Usage *struct {
			Prompt     *int64 `json:"prompt_tokens"`
			Completion *int64 `json:"completion_tokens"`
			Total      *int64 `json:"total_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(payload, &response) != nil || response.Usage == nil {
		return nil
	}
	return &model.TokenUsage{Source: "openai_response.usage", InputTokens: response.Usage.Prompt, OutputTokens: response.Usage.Completion, TotalTokens: response.Usage.Total}
}

func requestErrCode(err error, status int) string {
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "provider_timeout"
		}
		return "provider_transport_error"
	}
	return fmt.Sprintf("provider_http_%d", status)
}

// clientFor pins provider calls to the right outbound client. A stored,
// operator-configured upstream (revision >= 1) is guarded: its connections
// land only on policy-verified addresses and never follow redirects. The
// deployment-configured upstream keeps the default client, because
// process-to-process environment URLs are not operator-supplied endpoints.
func (s *Service) clientFor(upstream upstreamConfig) *http.Client {
	if upstream.Revision > 0 && s.guardedClient != nil {
		return s.guardedClient
	}
	return s.client
}

func retryableTransport(err error, ctx context.Context) bool {
	if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, llmendpoint.ErrEndpointForbidden) {
		return false
	}
	return true
}

func writeModelContextError(w http.ResponseWriter, err error) {
	writeContextError(w, err, "model", "model_timeout", "model_cancelled")
}

func writeContextError(w http.ResponseWriter, err error, service, timeoutCode, cancelledCode string) {
	if errors.Is(err, context.DeadlineExceeded) {
		writeJSON(w, http.StatusGatewayTimeout, map[string]string{"error": service + " request timed out", "code": timeoutCode})
		return
	}
	writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": service + " request cancelled", "code": cancelledCode})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func mustJSON(value any) []byte {
	payload, _ := json.Marshal(value)
	return payload
}

type circuitProbe uint64

type circuitBreaker struct {
	mu        sync.Mutex
	threshold int
	cooldown  time.Duration
	failures  int
	openedAt  time.Time
	open      bool
	nextProbe circuitProbe
	probing   circuitProbe
}

func (c *circuitBreaker) allow(now time.Time) (bool, circuitProbe) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.open {
		return true, 0
	}
	if now.Sub(c.openedAt) < c.cooldown || c.probing != 0 {
		return false, 0
	}
	c.nextProbe++
	if c.nextProbe == 0 {
		c.nextProbe++
	}
	c.probing = c.nextProbe
	return true, c.probing
}

func (c *circuitBreaker) release(probe circuitProbe) {
	if probe == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.probing == probe {
		c.probing = 0
	}
}

func (c *circuitBreaker) record(probe circuitProbe, success, failure bool, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if success {
		c.failures, c.open, c.probing = 0, false, 0
		return
	}
	if !failure {
		if c.probing == probe {
			c.probing = 0
		}
		return
	}
	c.failures++
	if probe != 0 || c.failures >= c.threshold {
		c.open, c.openedAt = true, now
		if probe == 0 || c.probing == probe {
			c.probing = 0
		}
	}
}

// validEmbeddedOCRRequest accepts only the client's fixed one-image OCR form.
// The image bytes must be exactly the selected original, not another image.
func validEmbeddedOCRRequest(body []byte, originalDigest string) bool {
	if !uniqueJSONKeys(body) || !canonicalOCRKeys(body) {
		return false
	}
	var v struct {
		Model       string  `json:"model"`
		Temperature float64 `json:"temperature"`
		MaxTokens   int     `json:"max_tokens"`
		Messages    []struct {
			Role    string `json:"role"`
			Content []struct {
				Type     string `json:"type"`
				Text     string `json:"text,omitempty"`
				ImageURL *struct {
					URL string `json:"url"`
				} `json:"image_url,omitempty"`
			} `json:"content"`
		} `json:"messages"`
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	if d.Decode(&v) != nil || d.Decode(new(any)) != io.EOF || v.Model == "" || v.Temperature != 0 || v.MaxTokens != 8192 || len(v.Messages) != 1 || v.Messages[0].Role != "user" || len(v.Messages[0].Content) != 2 {
		return false
	}
	first, second := v.Messages[0].Content[0], v.Messages[0].Content[1]
	if first.Type != "text" || first.Text != model.OCRTranscriptionInstruction() || first.ImageURL != nil || second.Type != "image_url" || second.Text != "" || second.ImageURL == nil {
		return false
	}
	url := second.ImageURL.URL
	const png = "data:image/png;base64,"
	const jpeg = "data:image/jpeg;base64,"
	media := ""
	if after, ok := strings.CutPrefix(url, png); ok {
		url, media = after, "image/png"
	} else if after, ok := strings.CutPrefix(url, jpeg); ok {
		url, media = after, "image/jpeg"
	} else {
		return false
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(url)
	if err != nil || len(raw) == 0 || http.DetectContentType(raw) != media {
		return false
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]) == originalDigest
}

func uniqueJSONKeys(raw []byte) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var value func() bool
	value = func() bool {
		token, err := d.Token()
		if err != nil {
			return false
		}
		delim, ok := token.(json.Delim)
		if !ok {
			return true
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for d.More() {
				key, err := d.Token()
				if err != nil {
					return false
				}
				k, ok := key.(string)
				if !ok || seen[k] {
					return false
				}
				seen[k] = true
				if !value() {
					return false
				}
			}
			end, err := d.Token()
			return err == nil && end == json.Delim('}')
		case '[':
			for d.More() {
				if !value() {
					return false
				}
			}
			end, err := d.Token()
			return err == nil && end == json.Delim(']')
		default:
			return false
		}
	}
	return value() && func() bool { _, err := d.Token(); return err == io.EOF }()
}

func embeddedOCRPayloadDigest(scope model.DelegatedScope) string {
	if scope.OCRPayloadSHA256 != "" {
		return scope.OCRPayloadSHA256
	}
	return scope.InputSHA256
}

// canonicalOCRKeys rejects encoding/json's case-insensitive struct aliases at
// every object level before the original request bytes can be forwarded.
func canonicalOCRKeys(raw []byte) bool {
	exact := func(raw []byte, keys ...string) (map[string]json.RawMessage, bool) {
		var object map[string]json.RawMessage
		if json.Unmarshal(raw, &object) != nil || len(object) != len(keys) {
			return nil, false
		}
		for _, key := range keys {
			if _, ok := object[key]; !ok {
				return nil, false
			}
		}
		return object, true
	}
	top, ok := exact(raw, "model", "temperature", "max_tokens", "messages")
	if !ok {
		return false
	}
	var messages []json.RawMessage
	if json.Unmarshal(top["messages"], &messages) != nil || len(messages) != 1 {
		return false
	}
	message, ok := exact(messages[0], "role", "content")
	if !ok {
		return false
	}
	var content []json.RawMessage
	if json.Unmarshal(message["content"], &content) != nil || len(content) != 2 {
		return false
	}
	if _, ok = exact(content[0], "type", "text"); !ok {
		return false
	}
	image, ok := exact(content[1], "type", "image_url")
	if !ok {
		return false
	}
	_, ok = exact(image["image_url"], "url")
	return ok
}
