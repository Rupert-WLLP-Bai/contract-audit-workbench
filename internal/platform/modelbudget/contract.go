// File metadata (manifest mirror):
// Purpose: Defines model budget limits, call leases, settlement errors, and the gateway capacity response shared by runtime and health readers.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-28
// Updated: 2026-11-28
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

// Package modelbudget defines the lease and settlement contract for model calls.
package modelbudget

import (
	"errors"
	"time"

	"contractaudit/internal/model"
)

var ErrExceeded = errors.New("model call budget is exhausted")
var ErrScopeUnavailable = errors.New("current model execution scope is unavailable")
var ErrConfigurationChanged = errors.New("frozen model configuration no longer matches the provider")
var ErrSettlementConflict = errors.New("model call settlement conflicts with its first result")

type Limits struct {
	GlobalMaxInFlight         int
	TenantMaxInFlight         int
	GlobalCallsPerMinute      int
	TenantCallsPerMinute      int
	GlobalTokensPerMinute     int64
	TenantTokensPerMinute     int64
	MaxInputTokenReservation  int64
	MaxOutputTokenReservation int64
	LeaseDuration             time.Duration
}

type Lease struct {
	ID             string
	TenantID       string
	ActorID        string
	CaseID         string
	RunID          string
	AttemptID      string
	CallerIdentity string
	ModelRef       string
	AttemptNumber  int
	Purpose        string
	JobID          string
	Generation     int64
	InputSHA256    string
}

type Result struct {
	Status             string
	ErrorCode          string
	Usage              *model.TokenUsage
	PreDispatchFailure bool
	OccurredAt         time.Time
}

const SchemaVersion = "model-budget/v1"
const WindowSeconds = 60

// Capacity describes limits enforced by the gateway's PostgreSQL ledger.
type Capacity struct {
	MaxInFlight     int64 `json:"max_in_flight" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	CallsPerMinute  int64 `json:"calls_per_minute" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
	TokensPerMinute int64 `json:"tokens_per_minute" openapi:"{\"type\":\"integer\",\"minimum\":1}"`
}

// GatewayStatus contains configured limits and their revision.
type GatewayStatus struct {
	SchemaVersion string   `json:"schema_version"`
	Revision      string   `json:"revision"`
	Mode          string   `json:"mode"`
	WindowSeconds int64    `json:"window_seconds"`
	Tenant        Capacity `json:"tenant"`
	Global        Capacity `json:"global"`
}
