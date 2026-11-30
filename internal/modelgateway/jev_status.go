// File metadata (manifest mirror):
// Purpose: Jev status/health HTTP surface: JevStatus reports the resolved provider state and jevHealth serves the readiness endpoint without leaking the API key.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package modelgateway

import "net/http"

func (s *Service) JevStatus() (mode, status, modelID string, features []string, egress, reason string) {
	return s.jev.Mode, s.jevStatus, s.jev.Model, append([]string(nil), s.jev.Features...), s.jev.Egress, s.jevReason
}

func (s *Service) jevHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	mode, status, modelID, features, egress, reason := s.JevStatus()
	body := map[string]any{
		"mode": mode, "status": status, "model": modelID, "features": features, "egress": egress,
	}
	if reason != "" {
		body["reason"] = reason
	}
	writeJSON(w, http.StatusOK, body)
}
