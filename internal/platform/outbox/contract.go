// File metadata (manifest mirror):
// Purpose: Defines durable review notification records and the fenced lease contracts for review and CLM outbox relays.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-28
// Updated: 2026-11-28
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

// Package outbox owns the notification and lease contracts for durable outboxes.
package outbox

import (
	"errors"
	"time"
)

// Record is the durable acceptance notice committed with the attempt and job.
type Record struct {
	ID          string  `json:"id"`
	JobID       string  `json:"job_id"`
	TenantID    string  `json:"tenant_id"`
	OrgID       string  `json:"org_id"`
	CaseID      string  `json:"case_id"`
	EventType   string  `json:"event_type"`
	Payload     string  `json:"payload"`
	State       string  `json:"state"`
	CreatedAt   string  `json:"created_at"`
	DeliveredAt *string `json:"delivered_at,omitempty"`
}

// Claim is one durable outbox event a relay may publish. Event carries the
// existing immutable notification metadata only; Token is the monotonic fencing
// value of this claim and must be presented again to acknowledge or release it.
type Claim struct {
	Event      Record
	Owner      string
	Token      int64
	LeaseUntil time.Time
}

// ErrClaimLost reports that the relay no longer holds the claim it tries
// to acknowledge or release: another relay took the event over after the lease
// expired, or the claim token was superseded.
var ErrClaimLost = errors.New("outbox claim is no longer held")

// CLMClaim is the transport-neutral, non-sensitive identity needed to
// publish a committed CLM domain event. The payload stays in PostgreSQL.
type CLMClaim struct {
	TenantID   string
	EventID    string
	EventType  string
	OccurredAt time.Time
	Token      int64
	LeaseUntil time.Time
	MessageID  string
}

// ErrCLMClaimLost means the claim expired, was released, or was fenced
// by a later token before its broker acknowledgement or release.
var ErrCLMClaimLost = errors.New("CLM outbox claim is no longer held")
