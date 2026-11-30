// File metadata (manifest mirror):
// Purpose: HTTP surface and the chat-completion request lifecycle: capacity acquisition, scope authorization, call reservation and settlement, response writing. Related `modelgateway` operations include Handler, chatCompletions, runChatAttempts, reserveChatAttempt, authenticate, decodeRequest, structuredFormatField.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-26
// Updated: 2026-11-26
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package modelgateway

import (
	"bytes"
	"context"
	"contractaudit/internal/model"
	"contractaudit/internal/platform/modelbudget"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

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
