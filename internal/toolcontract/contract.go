// File metadata (manifest mirror):
// Purpose: Defines the shared Tool Gateway contract for frozen evidence, worker authority and call accounting.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-28
// Updated: 2026-11-28
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

// Package toolcontract defines the frozen evidence and worker authority exchanged
// at the read-only Tool Gateway boundary.
package toolcontract

import (
	"errors"
	"time"

	"contractaudit/internal/accounts"
	"contractaudit/internal/telecom"
)

// SupportsDedicatedLineService defines the case scope for frozen evidence tools.
func SupportsDedicatedLineService(businessLine, scenario, contractType string) bool {
	return businessLine == "ENT" && scenario == "telecom_dedicated_line" && contractType == "service"
}

// ErrScopeUnavailable signals that the presented job context no longer has a
// matching durable claim.
var ErrScopeUnavailable = errors.New("current tool job scope is unavailable")

// InvocationContext carries routing hints from a durable claim. Resolution
// must check every identity against the current claim before granting access.
type InvocationContext struct {
	TenantID   string
	OrgID      string
	JobID      string
	WorkerID   string
	Generation int64
	CaseID     string
	RunID      string
	AttemptID  string
}

// Authority is the trusted actor and exact scope resolved for one tool call.
type Authority struct {
	User      accounts.User
	TenantID  string
	OrgID     string
	CaseID    string
	RunID     string
	AttemptID string
	JobID     string
}

// CallRequest identifies one bounded read against an exact frozen attempt.
type CallRequest struct {
	CaseID, RunID, AttemptID, CapabilityID, ToolVersion string
	Deadline                                            time.Time
}

type FrozenWorkspace struct {
	Case          CaseScope
	SnapshotRunID string
	Attempt       *FrozenAttempt
	Documents     []EvidenceDocument
}

type CaseScope struct {
	ID, TenantID, BusinessLine, Scenario, ContractType string
}

type FrozenAttempt struct {
	ID, RunID, HistoryKind string
	InputHash              *string
	ParsedDocumentIDs      []string
}

type EvidenceDocument struct {
	Document       OriginalDocument
	ParsedDocument *ParsedDocument
	Ready          bool
	Text           string
}

type OriginalDocument struct {
	ID, CaseID, TenantID, Role, Filename, Digest string
}

type ParsedDocument struct {
	ID, DocumentID, OriginalDigest, ArtifactDigest, Status, Text                string
	ParserID, ParserVersion, ConfigHash, NormalizationVersion, NormalizedDigest string
}

// EvidenceCapability binds a supported v1 tool capability to its built-in rule.
type EvidenceCapability struct {
	CapabilityID string
	RuleID       string
}

// EvidenceCapabilities returns the v1 profile order used by discovery and
// Worker calls. The same three capabilities are accepted by the ledger.
func EvidenceCapabilities() [3]EvidenceCapability {
	return [3]EvidenceCapability{
		{CapabilityID: telecom.DedicatedLineBandwidthCapabilityID, RuleID: telecom.DedicatedLineBandwidthRuleID},
		{CapabilityID: telecom.DedicatedLineAvailabilityCapabilityID, RuleID: telecom.DedicatedLineAvailabilityRuleID},
		{CapabilityID: telecom.AdvancePaymentCeilingCapabilityID, RuleID: telecom.AdvancePaymentCeilingRuleID},
	}
}

func LookupEvidenceCapability(id string) (EvidenceCapability, bool) {
	for _, capability := range EvidenceCapabilities() {
		if id == capability.CapabilityID {
			return capability, true
		}
	}
	return EvidenceCapability{}, false
}
