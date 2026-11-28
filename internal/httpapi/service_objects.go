// File metadata (manifest mirror):
// Purpose: Handles service-object registry and version routes, including listing, creation, detail, preview and associations; derives tenant/admin access from the authenticated request and delegates durable state to PostgreSQL.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-31
// Updated: 2026-11-28
// Revision: r2
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
	"contractaudit/internal/store"
)

func (h *handler) listServiceObjects(w http.ResponseWriter, r *http.Request) {
	serveClientJSONLookup(h, w, r, func(user accounts.User, req *http.Request) (any, error) {
		cursor, limit, err := serviceObjectPageQuery(req)
		if err != nil {
			return nil, err
		}
		return h.store.ListServiceObjects(req.Context(), user, req.PathValue("caseID"), cursor, limit)
	})
}

func (h *handler) createServiceObject(w http.ResponseWriter, r *http.Request) {
	serveClientJSONCommand(h, w, r, http.StatusCreated, func(user accounts.User, req *http.Request, body store.ServiceObjectCreateInput) (any, error) {
		key := strings.TrimSpace(req.Header.Get("Idempotency-Key"))
		result, _, err := h.store.CreateServiceObject(req.Context(), user, req.PathValue("caseID"), body, key)
		return result, err
	})
}

func (h *handler) getServiceObject(w http.ResponseWriter, r *http.Request) {
	serveClientJSONLookup(h, w, r, func(user accounts.User, req *http.Request) (any, error) {
		return h.store.GetServiceObject(req.Context(), user, req.PathValue("caseID"), req.PathValue("objectID"))
	})
}

func (h *handler) listServiceObjectVersions(w http.ResponseWriter, r *http.Request) {
	serveClientJSONLookup(h, w, r, func(user accounts.User, req *http.Request) (any, error) {
		cursor, limit, err := serviceObjectPageQuery(req)
		if err != nil {
			return nil, err
		}
		return h.store.ListServiceObjectVersions(req.Context(), user, req.PathValue("caseID"), req.PathValue("objectID"), cursor, limit)
	})
}

func (h *handler) getServiceObjectVersion(w http.ResponseWriter, r *http.Request) {
	serveClientJSONLookup(h, w, r, func(user accounts.User, req *http.Request) (any, error) {
		version, err := strconv.Atoi(req.PathValue("version"))
		if err != nil || version < 1 {
			return nil, fault.Invalid("服务对象版本无效")
		}
		return h.store.GetServiceObjectVersion(req.Context(), user, req.PathValue("caseID"), req.PathValue("objectID"), version)
	})
}

func (h *handler) listServiceObjectAssociations(w http.ResponseWriter, r *http.Request) {
	serveClientJSONLookup(h, w, r, func(user accounts.User, req *http.Request) (any, error) {
		cursor, limit, err := serviceObjectPageQuery(req)
		if err != nil {
			return nil, err
		}
		return h.store.ListServiceObjectAssociations(req.Context(), user, req.PathValue("caseID"), req.PathValue("objectID"), cursor, limit)
	})
}

func (h *handler) getServiceObjectAssociation(w http.ResponseWriter, r *http.Request) {
	serveClientJSONLookup(h, w, r, func(user accounts.User, req *http.Request) (any, error) {
		version, err := strconv.Atoi(req.PathValue("associationVersion"))
		if err != nil || version < 1 {
			return nil, fault.Invalid("服务对象关联版本无效")
		}
		return h.store.GetServiceObjectAssociation(req.Context(), user, req.PathValue("caseID"), req.PathValue("objectID"), version)
	})
}

func (h *handler) getServiceObjectAssociationCandidates(w http.ResponseWriter, r *http.Request) {
	serveClientJSONLookup(h, w, r, func(user accounts.User, req *http.Request) (any, error) {
		query := req.URL.Query()
		materialVersion, err := strconv.Atoi(query.Get("material_version"))
		if err != nil || materialVersion < 1 {
			return nil, fault.Invalid("材料版本无效")
		}
		input := store.ServiceObjectAssociationPreviewInput{
			RunID:            query.Get("run_id"),
			AttemptID:        query.Get("attempt_id"),
			MaterialID:       query.Get("material_id"),
			MaterialVersion:  materialVersion,
			DocumentID:       query.Get("document_id"),
			ParsedDocumentID: query.Get("parsed_document_id"),
		}
		return h.store.PreviewServiceObjectAssociation(req.Context(), user, req.PathValue("caseID"), req.PathValue("objectID"), input)
	})
}

func (h *handler) createServiceObjectAssociation(w http.ResponseWriter, r *http.Request) {
	serveClientJSONCommand(h, w, r, http.StatusCreated, func(user accounts.User, req *http.Request, body store.ServiceObjectAssociationConfirmInput) (any, error) {
		key := strings.TrimSpace(req.Header.Get("Idempotency-Key"))
		result, _, err := h.store.ConfirmServiceObjectAssociation(req.Context(), user, req.PathValue("caseID"), req.PathValue("objectID"), key, body)
		return result, err
	})
}

func serviceObjectPageQuery(r *http.Request) (string, int, error) {
	limit := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			return "", 0, fault.Invalid("服务对象分页范围为1到100")
		}
		limit = parsed
	}
	return r.URL.Query().Get("cursor"), limit, nil
}
