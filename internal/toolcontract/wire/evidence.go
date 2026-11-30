// File metadata (manifest mirror):
// Purpose: Defines the standard-library MCP wire contract for versioned frozen evidence, identifiers and public limits.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-28
// Updated: 2026-11-28
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

// Package wire owns the versioned MCP evidence wire format.
package wire

import (
	"regexp"
	"time"
)

const (
	MCPProtocolVersion     = "2026-07-28"
	FrozenEvidenceToolName = "frozen_evidence_read"
	EvidenceSchemaVersion  = "frozen-evidence/v1"
	EvidenceToolVersion    = "frozen-evidence/v1"
	EvidenceFound          = "found"
	EvidenceNoStatement    = "no_supported_statement"

	EvidenceMaxPayloadBytes    = 64 << 10
	EvidenceMaxFacts           = 32
	EvidenceMaxQuoteRunes      = 4096
	EvidenceMaxDeadline        = 60 * time.Second
	EvidenceIdentifierMaxBytes = 128
	EvidenceIdentifierPattern  = `^[A-Za-z0-9._:-]+$`
)

var evidenceIdentifier = regexp.MustCompile(EvidenceIdentifierPattern)

// ValidEvidenceIdentifier checks identifiers shared by discovery, execution and accounting.
func ValidEvidenceIdentifier(value string) bool {
	return len(value) <= EvidenceIdentifierMaxBytes && evidenceIdentifier.MatchString(value)
}

// Evidence is the structured JSON inside the MCP text result.
// The recipient independently corroborates it against the frozen attempt.
type Evidence struct {
	SchemaVersion string         `json:"schema_version"`
	ToolVersion   string         `json:"tool_version"`
	CaseID        string         `json:"case_id"`
	RunID         string         `json:"run_id"`
	AttemptID     string         `json:"attempt_id"`
	CapabilityID  string         `json:"capability_id"`
	Status        string         `json:"status"`
	Facts         []EvidenceFact `json:"facts"`
}

type EvidenceFact struct {
	RuleID            string             `json:"rule_id"`
	ObjectRef         string             `json:"object_ref"`
	Value             string             `json:"value"`
	Unit              string             `json:"unit"`
	MeasurementWindow string             `json:"measurement_window,omitempty"`
	TimeZone          string             `json:"time_zone,omitempty"`
	Calendar          string             `json:"calendar,omitempty"`
	OutageDefinition  string             `json:"outage_definition,omitempty"`
	Exclusions        []string           `json:"exclusions,omitempty"`
	Basis             string             `json:"basis,omitempty"`
	Citations         []EvidenceCitation `json:"citations"`
}

type EvidenceCitation struct {
	DocumentID           string `json:"document_id"`
	Filename             string `json:"filename"`
	DocumentRole         string `json:"document_role"`
	OriginalDigest       string `json:"original_digest"`
	ParsedDocumentID     string `json:"parsed_document_id"`
	ParserID             string `json:"parser_id"`
	ParserVersion        string `json:"parser_version"`
	ConfigHash           string `json:"config_hash"`
	NormalizationVersion string `json:"normalization_version"`
	NormalizedDigest     string `json:"normalized_digest"`
	ArtifactDigest       string `json:"artifact_digest"`
	SourceVersion        string `json:"source_version"`
	SourceDigest         string `json:"source_digest"`
	Start                int    `json:"start"`
	End                  int    `json:"end"`
	Quote                string `json:"quote"`
}
