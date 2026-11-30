// File metadata (manifest mirror):
// Purpose: Bounded public read models for governed rule-pack lifecycle: summary, detail, history, list and the acceptance-frozen active pack identity.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"encoding/json"
)

// RulePackSummary is the bounded public summary of one persisted version.
type RulePackSummary struct {
	ID                    string   `json:"id"`
	Version               string   `json:"version"`
	TenantID              string   `json:"tenant_id"`
	Status                string   `json:"status"`
	Revision              int64    `json:"revision"`
	ContentHash           string   `json:"content_hash"`
	SnapshotSHA256        string   `json:"snapshot_sha256"`
	EffectiveFrom         string   `json:"effective_from"`
	EffectiveUntil        string   `json:"effective_until"`
	AuthoritySources      []string `json:"authority_sources"`
	IsActive              bool     `json:"is_active"`
	ActivePointerRevision int64    `json:"active_pointer_revision"`
}

// RulePackDetail is the exact persisted manifest plus its summary.
type RulePackDetail struct {
	Pack     RulePackSummary `json:"pack"`
	Manifest json.RawMessage `json:"manifest"`
}

// RulePackHistory is the append-only governance record for one pack.
type RulePackHistory struct {
	Items []RulePackHistoryEntry `json:"items"`
}

// RulePackList is the bounded list of a tenant's pack versions.
type RulePackList struct {
	Items []RulePackSummary `json:"items"`
}

// ActiveRulePack is the immutable identity a review acceptance freezes.
type ActiveRulePack struct {
	PackID          string `json:"id"`
	Version         string `json:"version"`
	ContentHash     string `json:"content_sha256"`
	SnapshotDigest  string `json:"snapshot_sha256"`
	Snapshot        []byte `json:"-"`
	CompilerMarker  string `json:"-"`
	PointerRevision int64  `json:"pointer_revision"`
}
