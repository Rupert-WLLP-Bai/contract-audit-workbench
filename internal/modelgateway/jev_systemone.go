// File metadata (manifest mirror):
// Purpose: System One route surface: request admission, header validation, payload decoding and the systemOneRequest carrier for the typed-problem advisory route.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package modelgateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"

	"contractaudit/internal/advisorycontract"
	"contractaudit/internal/jev"
	"contractaudit/internal/model"
)

func (s *Service) systemOne(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	caller, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	if caller != "worker" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "only the worker may use the advisory route", "code": "jev_worker_identity_required"})
		return
	}
	s.serveSystemOne(w, r, caller)
}

func (s *Service) serveSystemOne(w http.ResponseWriter, r *http.Request, caller string) {
	if !s.jevAvailable(w) {
		return
	}
	request, ok := s.readSystemOneRequest(w, r)
	if !ok {
		return
	}
	s.executeSystemOne(w, r, caller, request)
}

func (s *Service) jevAvailable(w http.ResponseWriter) bool {
	switch s.jevStatus {
	case "off":
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Jev is disabled", "code": "jev_disabled"})
		return false
	case "unconfigured":
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Jev is enabled but not configured", "code": "jev_unconfigured"})
		return false
	case "unavailable":
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Jev is unavailable", "code": "jev_unavailable"})
		return false
	case "configured", "fixture":
	default:
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Jev is unavailable", "code": "jev_unavailable"})
		return false
	}
	return true
}

type systemOneRequest struct {
	body      []byte
	state     string
	questions map[string]jev.NoulQuestion
	scope     model.DelegatedScope
}

func (s *Service) readSystemOneRequest(w http.ResponseWriter, r *http.Request) (systemOneRequest, bool) {
	if !s.validateSystemOneHeaders(w, r) {
		return systemOneRequest{}, false
	}
	body, ok := readSystemOneBody(w, r)
	if !ok {
		return systemOneRequest{}, false
	}
	state, questions, ok := decodeSystemOnePayload(w, body, s.jev.Model)
	if !ok {
		return systemOneRequest{}, false
	}
	scope, err := decodeDelegatedScope(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "delegated model scope is missing", "code": "jev_scope_missing"})
		return systemOneRequest{}, false
	}
	if scope.Kind == "execution_prepare" || scope.Action == "embedded_prepare_parse" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "preparation scope cannot use advisory models", "code": "model_scope_unavailable"})
		return systemOneRequest{}, false
	}
	if int64(len(body)) > s.config.Budget.MaxInputTokenReservation || s.jev.MaxOutputTokens > s.config.Budget.MaxOutputTokenReservation {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "advisory token bound exceeds the configured reservation", "code": "jev_token_bound_exceeded"})
		return systemOneRequest{}, false
	}
	return systemOneRequest{body: body, state: state, questions: questions, scope: scope}, true
}

func decodeSystemOnePayload(w http.ResponseWriter, body []byte, configuredModel string) (string, map[string]jev.NoulQuestion, bool) {
	requestModel, state, questions, err := decodeSystemOneRequest(body)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "advisory request body is invalid", "code": "jev_request_invalid"})
		return "", nil, false
	}
	if requestModel != configuredModel {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "requested Jev model is not configured", "code": "jev_model_mismatch"})
		return "", nil, false
	}
	if jev.ValidateNoulInput(state, questions) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "advisory state or questions exceed their bound", "code": "jev_request_invalid"})
		return "", nil, false
	}
	return state, questions, true
}

func (s *Service) validateSystemOneHeaders(w http.ResponseWriter, r *http.Request) bool {
	feature, ok := singleHeader(r, "X-Contract-Jev-Feature")
	if !ok || !s.jevSupports(feature) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Jev feature is missing or not configured", "code": "jev_feature_invalid"})
		return false
	}
	classification, ok := singleHeader(r, "X-Contract-Data-Classification")
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "data classification is required", "code": "jev_classification_missing"})
		return false
	}
	if classification == advisorycontract.EgressApprovedText {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "approved text egress is not enabled", "code": "jev_egress_not_approved"})
		return false
	}
	if classification != s.jev.Egress {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "data classification does not match the gateway", "code": "jev_classification_mismatch"})
		return false
	}
	return true
}

func readSystemOneBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	bodyReader := http.MaxBytesReader(w, r.Body, maxJevRequestBytes)
	defer bodyReader.Close()
	body, err := io.ReadAll(bodyReader)
	if err != nil || len(body) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "advisory request body is invalid", "code": "jev_request_invalid"})
		return nil, false
	}
	return body, true
}

func singleHeader(r *http.Request, name string) (string, bool) {
	values := r.Header.Values(name)
	if len(values) != 1 {
		return "", false
	}
	value := strings.TrimSpace(values[0])
	return value, value != ""
}

func (s *Service) jevSupports(feature string) bool {
	return slices.Contains(s.jev.Features, feature)
}

func decodeSystemOneRequest(body []byte) (string, string, map[string]jev.NoulQuestion, error) {
	var request struct {
		Model     string `json:"model"`
		State     string `json:"state"`
		Questions map[string]struct {
			Type         string `json:"type"`
			Instructions string `json:"instructions"`
			Criteria     struct {
				True  string `json:"true"`
				False string `json:"false"`
			} `json:"criteria"`
		} `json:"questions"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || decoder.Decode(new(any)) != io.EOF {
		return "", "", nil, errors.New("advisory request is not valid json")
	}
	if strings.TrimSpace(request.Model) == "" || strings.TrimSpace(request.State) == "" ||
		len(request.Questions) == 0 || len(request.Questions) > jev.MaxQuestions {
		return "", "", nil, errors.New("advisory request identity is invalid")
	}
	questions := make(map[string]jev.NoulQuestion, len(request.Questions))
	for id, question := range request.Questions {
		if question.Type != "noul" {
			return "", "", nil, errors.New("only noul questions are supported")
		}
		questions[id] = jev.NoulQuestion{
			Instructions: question.Instructions,
			Criteria:     jev.NoulCriteria{True: question.Criteria.True, False: question.Criteria.False},
		}
	}
	return strings.TrimSpace(request.Model), request.State, questions, nil
}
