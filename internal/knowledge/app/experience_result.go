// File metadata (manifest mirror):
// Purpose: Defines the narrow Worker-to-Core contract for accepting fenced experience distillation results.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-28
// Updated: 2026-11-28
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package app

import "context"

// ExperienceResultDelivery contains only the immutable result identity. Core
// resolves the applicant from the stored input and checks current case access.
type ExperienceResultDelivery struct {
	TenantID     string `json:"tenant_id"`
	JobID        string `json:"job_id"`
	Generation   int64  `json:"generation"`
	InputSHA256  string `json:"input_sha256"`
	ResultSHA256 string `json:"result_sha256"`
}

// ExperienceResultAcceptor accepts the result identity for Core verification.
type ExperienceResultAcceptor interface {
	AcceptExperienceResult(context.Context, ExperienceResultDelivery) error
}
