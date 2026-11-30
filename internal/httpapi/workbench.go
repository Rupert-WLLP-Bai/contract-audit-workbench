// File metadata (manifest mirror):
// Purpose: Serves case workbench projections and case-profile/task mutations; validates actor scope, task ownership and revision preconditions before delegating writes to the store.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-28
// Revision: r3
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"net/http"
	"strings"

	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
	"contractaudit/internal/store"
)

func (h *handler) workbench(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	periods, exists := query["period"]
	capabilities, requested := query["task_capabilities"]
	if !exists || len(periods) != 1 || len(query) != 1 && len(query) != 2 || requested && (len(capabilities) != 1 || capabilities[0] != "1") || len(query) == 2 && !requested {
		writeErr(w, fault.Invalid("工作台请求需要唯一的period参数"))
		return
	}
	model := store.WorkbenchModel{Status: "unconfigured", Label: "未配置审查模型"}
	if h.models != nil {
		model.Name = strings.TrimSpace(h.models.Name())
		model.OCRName = strings.TrimSpace(h.models.OCRName())
		if model.Name != "" {
			model.Status = "configured"
			model.Label = "审查模型已配置：" + model.Name
		}
	}
	item, err := h.store.WorkbenchSnapshot(r.Context(), user, periods[0], model, requested)
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, item)
}

func (h *handler) updateCaseProfile(w http.ResponseWriter, r *http.Request) {
	serveClientJSONCommand[store.CaseProfileInput](h, w, r, http.StatusOK, func(user accounts.User, r *http.Request, body store.CaseProfileInput) (any, error) {
		return h.store.UpdateCaseProfile(user, r.PathValue("caseID"), body)
	})
}

func (h *handler) createWorkbenchTask(w http.ResponseWriter, r *http.Request) {
	serveClientJSONCommand[store.WorkbenchTaskInput](h, w, r, http.StatusCreated, func(user accounts.User, r *http.Request, body store.WorkbenchTaskInput) (any, error) {
		return h.store.CreateWorkbenchTask(user, r.PathValue("caseID"), body)
	})
}

func (h *handler) updateWorkbenchTask(w http.ResponseWriter, r *http.Request) {
	serveClientJSONCommand[store.WorkbenchTaskInput](h, w, r, http.StatusOK, func(user accounts.User, r *http.Request, body store.WorkbenchTaskInput) (any, error) {
		return h.store.UpdateWorkbenchTask(user, r.PathValue("caseID"), r.PathValue("taskID"), body)
	})
}

func (h *handler) createCaseRelation(w http.ResponseWriter, r *http.Request) {
	serveClientJSONCommand[store.CaseRelationInput](h, w, r, http.StatusCreated, func(user accounts.User, r *http.Request, body store.CaseRelationInput) (any, error) {
		return h.store.CreateCaseRelation(user, r.PathValue("caseID"), body)
	})
}

func (h *handler) deleteCaseRelation(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	if err := h.store.DeleteCaseRelation(user, r.PathValue("caseID"), r.PathValue("relationID")); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) createKnowledge(w http.ResponseWriter, r *http.Request) {
	serveClientJSONCommand(h, w, r, http.StatusCreated, func(user accounts.User, _ *http.Request, body store.KnowledgeInput) (any, error) {
		return h.store.CreateKnowledge(user, body)
	})
}

func (h *handler) getKnowledge(w http.ResponseWriter, r *http.Request) {
	serveClientJSONLookup(h, w, r, func(user accounts.User, req *http.Request) (any, error) {
		return h.store.GetKnowledge(user, req.PathValue("knowledgeID"))
	})
}

func (h *handler) getKnowledgeVersion(w http.ResponseWriter, r *http.Request) {
	serveClientJSONLookup(h, w, r, func(user accounts.User, req *http.Request) (any, error) {
		return h.store.GetKnowledgeVersion(user, req.PathValue("knowledgeID"), req.PathValue("versionID"))
	})
}
