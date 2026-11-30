// File metadata (manifest mirror):
// Purpose: Jev provider dispatch and envelope handling: fixture and remote ask paths, response encoding, token usage mapping, error classification and fixture index derivation.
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
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"contractaudit/internal/jev"
	"contractaudit/internal/model"
)

var errJevInvalidResponse = errors.New("Jev response is invalid")

func (s *Service) dispatchJev(ctx context.Context, state string, questions map[string]jev.NoulQuestion) ([]byte, *model.TokenUsage, error) {
	if s.jevStatus == "fixture" {
		zero := int64(0)
		return fixtureJevResponse(s.jev.Model, questions), &model.TokenUsage{Source: "local_fixture", InputTokens: &zero, OutputTokens: &zero}, nil
	}
	return s.dispatchRemoteJev(ctx, state, questions)
}

func (s *Service) dispatchRemoteJev(ctx context.Context, state string, questions map[string]jev.NoulQuestion) ([]byte, *model.TokenUsage, error) {
	if s.jevClient == nil {
		return nil, nil, errors.New("Jev client is unavailable")
	}
	answers, meta, err := s.jevClient.AskNouls(ctx, state, questions)
	if err != nil {
		return nil, nil, err
	}
	if meta.Model != s.jev.Model {
		return nil, nil, errJevInvalidResponse
	}
	return encodeJevResponse(meta, answers), tokenUsageFromJev(meta.Usage), nil
}

// encodeJevResponse rebuilds the provider envelope from already-validated
// answers. The worker never sees a half-validated upstream payload, and the
// gateway response is bounded by the same question set it accepted.
func encodeJevResponse(meta jev.ResponseMeta, answers map[string]jev.NoulAnswer) []byte {
	encodedAnswers := make(map[string]any, len(answers))
	for id, answer := range answers {
		encodedAnswers[id] = map[string]any{"type": "noul", "noul": answer.Noul}
	}
	body := map[string]any{"model": meta.Model, "answers": encodedAnswers}
	usage := map[string]any{}
	if meta.Usage.InputTokens != nil {
		usage["input_tokens"] = *meta.Usage.InputTokens
	}
	if meta.Usage.OutputTokens != nil {
		usage["output_tokens"] = *meta.Usage.OutputTokens
	}
	if len(usage) > 0 {
		body["usage"] = usage
	}
	return mustJSON(body)
}

func fixtureJevResponse(modelID string, questions map[string]jev.NoulQuestion) []byte {
	ids := make([]string, 0, len(questions))
	for id := range questions {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	answers := make(map[string]any, len(ids))
	for _, id := range ids {
		index := fixtureJevIndex(id)
		probability := 0.50
		switch index % 3 {
		case 0:
			probability = 0.82
		case 1:
			probability = 0.12
		}
		answers[id] = map[string]any{"type": "noul", "noul": probability}
	}
	return mustJSON(map[string]any{
		"model": modelID, "answers": answers,
		"usage": map[string]any{"input_tokens": 0, "output_tokens": 0},
	})
}

func fixtureJevIndex(questionID string) int {
	trimmed := strings.TrimSuffix(questionID, "_relevance")
	trimmed = strings.TrimPrefix(trimmed, "candidate_")
	index, err := strconv.Atoi(trimmed)
	if err != nil || index < 0 {
		return 0
	}
	return index
}

func tokenUsageFromJev(usage jev.Usage) *model.TokenUsage {
	if usage.InputTokens == nil && usage.OutputTokens == nil {
		return nil
	}
	result := &model.TokenUsage{Source: "typesafe_response.usage", InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens}
	if usage.InputTokens != nil && usage.OutputTokens != nil {
		total := *usage.InputTokens + *usage.OutputTokens
		result.TotalTokens = &total
	}
	return result
}

func jevErrorCode(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, errJevInvalidResponse):
		return "invalid_response"
	default:
		return "provider_failed"
	}
}

func writeJevContextError(w http.ResponseWriter, err error) {
	writeContextError(w, err, "Jev", "jev_timeout", "jev_cancelled")
}
