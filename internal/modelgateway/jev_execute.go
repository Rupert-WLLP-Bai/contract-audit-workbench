// File metadata (manifest mirror):
// Purpose: System One execution orchestration: capacity acquisition, model-call reservation, circuit handling, and the authorized response/failure write-back path.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package modelgateway

import (
	"context"
	"errors"
	"net/http"
	"time"

	"contractaudit/internal/model"
	"contractaudit/internal/platform/modelbudget"
)

func (s *Service) executeSystemOne(w http.ResponseWriter, r *http.Request, caller string, request systemOneRequest) {
	ctx, release, ok := s.acquireSystemOneCapacity(w, r)
	if !ok {
		return
	}
	defer release()
	allowed, probe := s.jevCircuit.allow(time.Now())
	if !allowed {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Jev provider circuit is open", "code": "jev_circuit_open"})
		return
	}
	defer s.jevCircuit.release(probe)
	s.completeSystemOne(w, ctx, caller, request, probe)
}

func (s *Service) acquireSystemOneCapacity(w http.ResponseWriter, r *http.Request) (context.Context, func(), bool) {
	select {
	case s.jevQueue <- struct{}{}:
	default:
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "advisory gateway capacity is full", "code": "jev_queue_full"})
		return nil, nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), s.jev.Timeout)
	select {
	case s.jevSlots <- struct{}{}:
		return ctx, func() { <-s.jevSlots; <-s.jevQueue; cancel() }, true
	case <-ctx.Done():
		cancel()
		<-s.jevQueue
		writeJevContextError(w, ctx.Err())
		return nil, nil, false
	}
}

func (s *Service) completeSystemOne(w http.ResponseWriter, ctx context.Context, caller string, request systemOneRequest, probe circuitProbe) {
	lease, err := s.reserveSystemOne(ctx, caller, request)
	if err != nil {
		writeReservationError(w, err, jevReservationErrors)
		return
	}
	s.executeReservedSystemOne(w, ctx, caller, request, probe, lease)
}

func (s *Service) executeReservedSystemOne(w http.ResponseWriter, ctx context.Context, caller string, request systemOneRequest, probe circuitProbe, lease modelbudget.Lease) {
	if !s.authorizeReservedDispatch(w, ctx, caller, request.scope, lease) {
		return
	}
	response, usage, requestErr := s.dispatchJev(ctx, request.state, request.questions)
	if err := s.settleSystemOne(lease, usage, requestErr); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "advisory usage could not be recorded", "code": "jev_usage_unavailable"})
		return
	}
	s.respondSystemOne(w, ctx, caller, request, probe, response, requestErr)
}

func (s *Service) respondSystemOne(w http.ResponseWriter, ctx context.Context, caller string, request systemOneRequest, probe circuitProbe, response []byte, requestErr error) {
	if requestErr != nil {
		s.writeSystemOneFailure(w, requestErr, probe)
		return
	}
	s.jevCircuit.record(probe, true, false, time.Now())
	s.writeAuthorizedSystemOneResponse(w, ctx, caller, request, response)
}

func (s *Service) writeAuthorizedSystemOneResponse(w http.ResponseWriter, ctx context.Context, caller string, request systemOneRequest, response []byte) {
	if err := s.backend.ReauthorizeModelScope(ctx, caller, request.scope); err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "current model scope is unavailable", "code": "model_scope_unavailable"})
		return
	}
	writeSystemOneResponse(w, s.jevStatus, response)
}

func (s *Service) settleSystemOne(lease modelbudget.Lease, usage *model.TokenUsage, requestErr error) error {
	modelStatus, errorCode := "completed", ""
	if requestErr != nil {
		modelStatus, errorCode = "failed", jevErrorCode(requestErr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return s.backend.FinishModelCall(ctx, lease, modelbudget.Result{
		Status: modelStatus, ErrorCode: errorCode, Usage: usage, OccurredAt: time.Now().UTC(),
	})
}

func (s *Service) writeSystemOneFailure(w http.ResponseWriter, err error, probe circuitProbe) {
	s.jevCircuit.record(probe, false, true, time.Now())
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		writeJevContextError(w, err)
		return
	}
	code := "jev_provider_failed"
	if errors.Is(err, errJevInvalidResponse) {
		code = "jev_invalid_response"
	}
	writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Jev provider request failed", "code": code})
}

func writeSystemOneResponse(w http.ResponseWriter, status string, response []byte) {
	w.Header().Set("Content-Type", "application/json")
	if status == "fixture" {
		w.Header().Set("X-Model-Backend", "local-fixture")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(response)
}

func (s *Service) reserveSystemOne(ctx context.Context, caller string, request systemOneRequest) (modelbudget.Lease, error) {
	return s.backend.ReserveModelCall(ctx, caller, request.scope, "typesafe/"+s.jev.Model, 1,
		int64(len(request.body)), s.jev.MaxOutputTokens, s.config.Budget)
}
