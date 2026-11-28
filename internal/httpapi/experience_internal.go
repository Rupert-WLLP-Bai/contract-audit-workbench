// File metadata (manifest mirror):
// Purpose: experienceResultHandler is reachable only on the Core service's internal listener. The worker sends identities, never a user or candidate body. Related `httpapi` operations include experienceResultHandler.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-28
// Updated: 2026-11-28
// Revision: r2
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"crypto/subtle"
	"net/http"

	knowledgeApp "contractaudit/internal/knowledge/app"
)

// experienceResultHandler is reachable only on the Core service's internal
// listener. The worker sends identities, never a user or candidate body.
func experienceResultHandler(acceptor knowledgeApp.ExperienceResultAcceptor, credential string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		values := r.Header.Values("X-Contract-Service-Key")
		if len(values) != 1 || subtle.ConstantTimeCompare([]byte(values[0]), []byte(credential)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "service authentication required", "code": "service_unauthenticated"})
			return
		}
		var delivery knowledgeApp.ExperienceResultDelivery
		if err := readJSON(w, r, &delivery); err != nil {
			writeErr(w, err)
			return
		}
		if err := acceptor.AcceptExperienceResult(r.Context(), delivery); err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
