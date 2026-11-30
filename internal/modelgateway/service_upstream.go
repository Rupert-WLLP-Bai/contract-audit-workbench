// File metadata (manifest mirror):
// Purpose: Provider dispatch, deterministic fixture answers, catalog caching, circuit breaking and the embedded-OCR request boundary. Related `modelgateway` operations include dispatchUpstream, fixtureResponse, fixturePlannerAnswer, fixtureWarrantyAnswer, catalog, clientFor, circuitBreaker, validEmbeddedOCRRequest, canonicalOCRKeys.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package modelgateway

import (
	"bytes"
	"context"
	"contractaudit/internal/llmendpoint"
	"contractaudit/internal/model"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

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
