// File metadata (manifest mirror):
// Purpose: Serves authenticated clause proposal creation, listing, derived text and explicit decisions with request-scoped Document session forwarding.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-14
// Updated: 2026-11-28
// Revision: r2
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"net/http"

	"contractaudit/internal/accounts"
	contract "contractaudit/internal/contract/model"
	"contractaudit/internal/store"
)

func registerClauseProposalRoutes(mux *http.ServeMux, h *handler) {
	mountRoutes(mux, routeBinding{"GET /api/cases/{caseID}/clause-proposals", h.listClauseProposals}, routeBinding{"POST /api/cases/{caseID}/clause-proposals", h.createClauseProposal}, routeBinding{"POST /api/cases/{caseID}/clause-proposals/{proposalID}/derived-text", h.deriveClauseText}, routeBinding{"POST /api/cases/{caseID}/clause-proposals/{proposalID}/decisions", h.decideClauseProposal})
}
func (h *handler) listClauseProposals(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	items, err := h.store.ListClauseProposals(r.Context(), user, r.PathValue("caseID"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
func (h *handler) createClauseProposal(w http.ResponseWriter, r *http.Request) {
	serveClientIdempotentJSONCommand(h, w, r, http.StatusCreated, func(user accounts.User, req *http.Request, input contract.ClauseProposalCreate, key string) (any, error) {
		input.CaseID = req.PathValue("caseID")
		input.IdempotencyKey = key
		return h.store.CreateClauseProposal(req.Context(), user, input)
	})
}
func (h *handler) deriveClauseText(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	var input struct {
		ExpectedVersion int64   `json:"expected_version"`
		EditedText      *string `json:"edited_text,omitempty"`
	}
	if err := readJSON(w, r, &input); err != nil {
		writeErr(w, err)
		return
	}
	text, err := h.store.DerivedClauseText(r.Context(), user, r.PathValue("caseID"), r.PathValue("proposalID"), input.ExpectedVersion, input.EditedText)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"text": text, "format": "derived_plain_text"})
}
func (h *handler) decideClauseProposal(w http.ResponseWriter, r *http.Request) {
	serveClientIdempotentJSONCommand(h, w, r, http.StatusOK, func(user accounts.User, req *http.Request, input contract.ClauseProposalDecision, key string) (any, error) {
		input.IdempotencyKey = key
		ctx := store.WithClauseDocumentSession(req.Context(), audienceCookieValue(req, "client"))
		return h.store.DecideClauseProposal(ctx, user, req.PathValue("caseID"), req.PathValue("proposalID"), input)
	})
}
