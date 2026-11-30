// File metadata (manifest mirror):
// Purpose: Review run handlers: start, workspace, retry, cancel, decide, and event streaming.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
	"contractaudit/internal/store"
)

func (h *handler) startReview(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	var body struct {
		BusinessAt       string              `json:"business_at,omitempty"`
		EvidenceCutoffAt string              `json:"evidence_cutoff_at,omitempty"`
		Scope            string              `json:"scope,omitempty"`
		PlaybookRef      *store.KnowledgeRef `json:"playbook_ref,omitempty"`
		ReadmitCancelled *struct {
			RunID     string `json:"run_id"`
			AttemptID string `json:"attempt_id"`
		} `json:"readmit_cancelled,omitempty"`
	}
	if err := readJSON(w, r, &body); err != nil {
		writeErr(w, err)
		return
	}
	key, err := writeIdempotencyKey(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	ctx := store.WithReviewIdempotency(r.Context(), key)
	if body.PlaybookRef != nil {
		ctx = store.WithReviewPlaybook(ctx, *body.PlaybookRef)
	}
	if body.ReadmitCancelled != nil {
		ctx = store.WithReviewReadmission(ctx, store.ReviewReadmission{RunID: body.ReadmitCancelled.RunID, AttemptID: body.ReadmitCancelled.AttemptID})
	}
	if token := audienceCookieValue(r, "client"); token != "" {
		ctx = store.WithAdmissionSessionToken(ctx, token)
	}
	if h.durable {
		var accepted store.JobAcceptance
		var err error
		accepted, err = h.store.StartReviewAsyncScope(ctx, user, r.PathValue("caseID"), body.BusinessAt, body.EvidenceCutoffAt, body.Scope)
		if err != nil {
			writeErr(w, err)
			return
		}
		if accepted, durable, ok := store.ReviewIdempotentAcceptance(ctx); ok {
			writeAcceptedReviewReceipt(w, accepted, durable)
			return
		}
		writeJSON(w, http.StatusAccepted, accepted)
		return
	}
	var id string
	id, err = h.store.StartReviewScope(ctx, user, r.PathValue("caseID"), body.BusinessAt, body.EvidenceCutoffAt, body.Scope)
	if err != nil {
		writeErr(w, err)
		return
	}
	if accepted, durable, ok := store.ReviewIdempotentAcceptance(ctx); ok {
		writeAcceptedReviewReceipt(w, accepted, durable)
		return
	}
	ws, err := h.store.Workspace(user, r.PathValue("caseID"), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, reviewIdentityJSON(ws))
}

func (h *handler) workspace(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	ws, err := h.store.Workspace(user, r.PathValue("caseID"), r.PathValue("runID"), r.URL.Query().Get("attempt_id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	decisions := make(map[string][]store.Decision, len(ws.Findings))
	for _, finding := range ws.Findings {
		if finding.CaseID != ws.Case.ID {
			writeErr(w, fault.NotFound("没有找到对应记录"))
			return
		}
		history, err := h.store.DecisionsFor(user, finding.ID)
		if err != nil {
			writeErr(w, err)
			return
		}
		decisions[finding.ID] = history
	}
	writeJSON(w, http.StatusOK, workspaceJSON(decisions, ws))
}

func (h *handler) retry(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	var body struct{}
	if err := readJSON(w, r, &body); err != nil {
		writeErr(w, err)
		return
	}
	ctx := r.Context()
	if token := audienceCookieValue(r, "client"); token != "" {
		ctx = store.WithAdmissionSessionToken(ctx, token)
	}
	if h.durable {
		accepted, err := h.store.RetryAsync(ctx, user, r.PathValue("caseID"), r.PathValue("runID"))
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, accepted)
		return
	}
	runID := r.PathValue("runID")
	if err := h.store.Retry(ctx, user, r.PathValue("caseID"), runID); err != nil {
		writeErr(w, err)
		return
	}
	ws, err := h.store.Workspace(user, r.PathValue("caseID"), runID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, reviewIdentityJSON(ws))
}

func (h *handler) cancelReview(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	var body struct{}
	if err := readJSON(w, r, &body); err != nil {
		writeErr(w, err)
		return
	}
	caseID, runID := r.PathValue("caseID"), r.PathValue("runID")
	if err := h.store.CancelReview(r.Context(), user, caseID, runID); err != nil {
		writeErr(w, err)
		return
	}
	ws, err := h.store.Workspace(user, caseID, runID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, reviewIdentityJSON(ws))
}

func (h *handler) decide(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	var body struct {
		Action          string `json:"action"`
		Reason          string `json:"reason"`
		ExpectedVersion int    `json:"expected_version"`
	}
	if err := readJSON(w, r, &body); err != nil {
		writeErr(w, err)
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if err := h.store.Decide(user, r.PathValue("caseID"), r.PathValue("runID"), r.PathValue("findingID"), key, body.Action, body.Reason, body.ExpectedVersion); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) events(w http.ResponseWriter, r *http.Request) {
	select {
	case h.eventStreams <- struct{}{}:
		defer func() { <-h.eventStreams }()
	default:
		w.Header().Set("Retry-After", "2")
		writeErr(w, fault.New(http.StatusServiceUnavailable, "stream_capacity", "事件流连接已满，请稍后重试"))
		return
	}
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	if _, ok := w.(http.Flusher); !ok {
		writeErr(w, fault.New(http.StatusInternalServerError, "stream_unavailable", "当前服务不支持事件流"))
		return
	}
	caseID, runID := r.PathValue("caseID"), r.PathValue("runID")
	wake, unsubscribe := h.eventWakeups.subscribe(eventWakeupKey{tenantID: user.TenantID, caseID: caseID, runID: runID})
	defer unsubscribe()
	after := eventCursor(r.Header.Get("Last-Event-ID"))
	items, err := h.store.EventsAfterContext(r.Context(), user, caseID, runID, after)
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	if !writeEventBatch(w, items) {
		return
	}
	if len(items) > 0 {
		after = items[len(items)-1].Seq
	}
	// Notifications are advisory and cover accepted jobs only. Polling PG also
	// finds later state/decision events and rechecks session and case access.
	poll := time.NewTicker(eventFallbackInterval)
	defer poll.Stop()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-poll.C:
		case <-wake:
		case <-heartbeat.C:
			controller := http.NewResponseController(w)
			_ = controller.SetWriteDeadline(time.Now().Add(eventWriteTimeout))
			if _, err := io.WriteString(w, ": heartbeat\n\n"); err != nil {
				return
			}
			if err := controller.Flush(); err != nil {
				return
			}
			_ = controller.SetWriteDeadline(time.Time{})
			continue
		}
		after, err = h.pollEventBatch(w, user, r, after)
		if err != nil {
			return
		}
	}
}

func eventCursor(raw string) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 0
	}
	return n
}

func writeEventBatch(w http.ResponseWriter, items []store.Event) bool {
	controller := http.NewResponseController(w)
	_ = controller.SetWriteDeadline(time.Now().Add(eventWriteTimeout))
	defer controller.SetWriteDeadline(time.Time{})
	for _, event := range items {
		payload, _ := json.Marshal(map[string]any{"seq": event.Seq, "type": event.Type, "state": event.State})
		if _, err := io.WriteString(w, "id: "+strconv.Itoa(event.Seq)+"\ndata: "+string(payload)+"\n\n"); err != nil {
			return false
		}
	}
	return controller.Flush() == nil
}

func (h *handler) pollEventBatch(w http.ResponseWriter, user accounts.User, r *http.Request, after int) (int, error) {
	current, audience, err := h.authenticateSession(r.Context(), audienceCookieValue(r, "client"))
	if err != nil {
		return after, err
	}
	if audience != "client" || current.ID != user.ID || current.TenantID != user.TenantID ||
		current.OrgID != user.OrgID || current.Issuer != user.Issuer || current.Subject != user.Subject {
		return after, fault.Unauthenticated("登录身份已变更")
	}
	oldProof, oldOK := user.CommandAuthority()
	newProof, newOK := current.CommandAuthority()
	if !oldOK || !newOK || oldProof.ContextVersion != newProof.ContextVersion || oldProof.Revision != newProof.Revision {
		return after, fault.New(401, "session_invalid", "事件连接上下文已变更")
	}
	items, err := h.store.EventsAfterContext(r.Context(), current, r.PathValue("caseID"), r.PathValue("runID"), after)
	if err != nil {
		return after, err
	}
	if len(items) == 0 {
		return after, nil
	}
	if !writeEventBatch(w, items) {
		return after, io.ErrClosedPipe
	}
	return items[len(items)-1].Seq, nil
}
