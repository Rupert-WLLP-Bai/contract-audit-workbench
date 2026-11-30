// File metadata (manifest mirror):
// Purpose: Case handlers: list, create, read, and member management.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"net/http"
	"strings"
)

func (h *handler) listCases(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	items, err := h.store.ListCasesChecked(user)
	if err != nil {
		writeErr(w, err)
		return
	}
	out := make([]any, len(items))
	for i, item := range items {
		out[i] = summaryJSON(item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (h *handler) createCase(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	var body struct {
		Title        string `json:"title"`
		ContractType string `json:"contract_type"`
		BusinessLine string `json:"business_line"`
		Scenario     string `json:"scenario"`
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
	id, err := h.store.CreateCaseWithBusinessContext(r.Context(), user, body.Title, body.ContractType, body.BusinessLine, body.Scenario, key)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (h *handler) getCase(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	detail, err := h.store.GetCase(user, r.PathValue("caseID"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detailJSON(detail))
}

func (h *handler) addMember(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	var body struct {
		ActorID string `json:"actor_id"`
	}
	if err := readJSON(w, r, &body); err != nil {
		writeErr(w, err)
		return
	}
	if err := h.store.AddMember(user, r.PathValue("caseID"), body.ActorID); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": strings.TrimSpace(body.ActorID)})
}
