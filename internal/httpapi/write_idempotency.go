// File metadata (manifest mirror):
// Purpose: Optional keys preserve legacy callers while rejecting ambiguous repeated headers. Related `httpapi` operations include writeIdempotencyKey, writeAcceptedReviewReceipt.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-31
// Updated: 2026-10-31
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"net/http"

	"contractaudit/internal/fault"
	"contractaudit/internal/store"
)

// Optional keys preserve legacy callers while rejecting ambiguous repeated headers.
func writeIdempotencyKey(r *http.Request) (string, error) {
	values := r.Header.Values("Idempotency-Key")
	if len(values) > 1 {
		return "", fault.Invalid("Idempotency-Key必须是唯一的请求头")
	}
	if len(values) == 0 {
		return "", nil
	}
	return values[0], nil
}

func requiredIdempotencyKey(r *http.Request) (string, error) {
	key, err := writeIdempotencyKey(r)
	if err != nil {
		return "", err
	}
	if key == "" {
		return "", fault.Invalid("写命令必须携带 Idempotency-Key 请求头")
	}
	return key, nil
}

func writeAcceptedReviewReceipt(w http.ResponseWriter, accepted store.JobAcceptance, durable bool) {
	if durable {
		writeJSON(w, http.StatusAccepted, accepted)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": accepted.RunID, "attempt_id": accepted.AttemptID})
}
