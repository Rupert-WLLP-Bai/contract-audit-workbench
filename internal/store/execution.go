// File metadata (manifest mirror):
// Purpose: Persists execution plans and evaluations, including compatible single-contract rule identities and their frozen evidence attempts.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-30
// Revision: r13
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"errors"
	"time"
)

const (
	maxConcurrentReviews   = 2
	reviewExecutionLimit   = 90 * time.Second
	attemptFinalizeTimeout = 5 * time.Second
)

var (
	errAttemptTerminal    = errors.New("review attempt is already terminal")
	errAttemptMissing     = errors.New("review attempt does not exist")
	errModelNotConfigured = errors.New("model is not configured")
)
