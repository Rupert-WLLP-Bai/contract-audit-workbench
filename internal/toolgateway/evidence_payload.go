// File metadata (manifest mirror):
// Purpose: Defines evidence payload types, fact assembly, and result serialization for frozen-evidence v1 output.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package toolgateway

import (
	"context"
	toolwire "contractaudit/internal/toolcontract/wire"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"contractaudit/internal/accounts"
	"contractaudit/internal/rulepack"
	"contractaudit/internal/telecom"
	"contractaudit/internal/toolcontract"
)

type frozenSource struct {
	document toolcontract.OriginalDocument
	parsed   *toolcontract.ParsedDocument
	text     string
}

func encodeEvidenceResult(payload toolwire.Evidence) ([]byte, *rpcFailure) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, &rpcFailure{status: http.StatusInternalServerError, code: codeInternalError, message: "Evidence result could not be serialized."}
	}
	if len(encoded) > toolwire.EvidenceMaxPayloadBytes {
		return nil, &rpcFailure{status: http.StatusRequestEntityTooLarge, code: codeInternalError, message: "Evidence result exceeds the configured output limit.", data: map[string]string{"code": "tool_output_too_large"}}
	}
	return encoded, nil
}

func buildEvidencePayload(ctx context.Context, user accounts.User, args toolArguments, workspace toolcontract.FrozenWorkspace) (toolwire.Evidence, error) {
	if err := ctx.Err(); err != nil {
		return toolwire.Evidence{}, err
	}
	pinned, err := pinnedDocumentIDs(workspace.Attempt.ParsedDocumentIDs)
	if err != nil {
		return toolwire.Evidence{}, err
	}
	sources, ruleSources, err := selectFrozenSources(ctx, user, args, workspace, pinned)
	if err != nil {
		return toolwire.Evidence{}, err
	}
	facts, err := telecom.Extract(rulepack.Request{
		BusinessLine: workspace.Case.BusinessLine, Scenario: workspace.Case.Scenario,
		ContractType: workspace.Case.ContractType, Sources: ruleSources,
	})
	if err != nil {
		return toolwire.Evidence{}, err
	}
	selected, err := selectCapabilityFacts(ctx, facts, args.capability.RuleID)
	if err != nil {
		return toolwire.Evidence{}, err
	}
	evidence, err := assembleEvidence(ctx, user, args, sources, selected)
	if err != nil {
		return toolwire.Evidence{}, err
	}
	encoded, err := json.Marshal(evidence)
	if err != nil {
		return toolwire.Evidence{}, fmt.Errorf("encode evidence payload: %w", err)
	}
	if len(encoded) > toolwire.EvidenceMaxPayloadBytes {
		return toolwire.Evidence{}, errEvidenceLimit
	}
	return evidence, nil
}

func selectCapabilityFacts(ctx context.Context, facts []rulepack.Fact, ruleID string) ([]rulepack.Fact, error) {
	selected := make([]rulepack.Fact, 0, len(facts))
	for _, fact := range facts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if fact.RuleID == ruleID {
			selected = append(selected, fact)
		}
	}
	if len(selected) > toolwire.EvidenceMaxFacts {
		return nil, errEvidenceLimit
	}
	return selected, nil
}

func assembleEvidence(ctx context.Context, user accounts.User, args toolArguments, sources []frozenSource, selected []rulepack.Fact) (toolwire.Evidence, error) {
	sourceByID := make(map[string]frozenSource, len(sources))
	for _, source := range sources {
		sourceByID[source.document.ID] = source
	}
	evidence := toolwire.Evidence{
		SchemaVersion: toolwire.EvidenceSchemaVersion, ToolVersion: toolwire.EvidenceToolVersion,
		CaseID: args.caseID, RunID: args.runID, AttemptID: args.attemptID, CapabilityID: args.capability.CapabilityID,
		Status: toolwire.EvidenceNoStatement, Facts: make([]toolwire.EvidenceFact, 0, len(selected)),
	}
	for _, fact := range selected {
		if err := ctx.Err(); err != nil {
			return toolwire.Evidence{}, err
		}
		item, err := evidenceFactFromRuleFact(fact, sourceByID, user, args)
		if err != nil {
			return toolwire.Evidence{}, err
		}
		evidence.Facts = append(evidence.Facts, item)
	}
	sort.Slice(evidence.Facts, func(i, j int) bool {
		left, right := evidence.Facts[i], evidence.Facts[j]
		if left.RuleID != right.RuleID {
			return left.RuleID < right.RuleID
		}
		if left.Citations[0].DocumentID != right.Citations[0].DocumentID {
			return left.Citations[0].DocumentID < right.Citations[0].DocumentID
		}
		return left.Citations[0].Start < right.Citations[0].Start
	})
	if len(evidence.Facts) > 0 {
		evidence.Status = toolwire.EvidenceFound
	}
	return evidence, nil
}

func evidenceFactFromRuleFact(fact rulepack.Fact, sourceByID map[string]frozenSource, user accounts.User, args toolArguments) (toolwire.EvidenceFact, error) {
	item := toolwire.EvidenceFact{RuleID: fact.RuleID, ObjectRef: fact.ObjectRef, Value: fact.Value, Unit: fact.Unit, MeasurementWindow: fact.MeasurementWindow, TimeZone: fact.TimeZone, Calendar: fact.Calendar, OutageDefinition: fact.OutageDefinition, Exclusions: fact.Exclusions, Basis: fact.Basis, Citations: make([]toolwire.EvidenceCitation, 0, len(fact.Citations))}
	for _, cite := range fact.Citations {
		citation, err := frozenCitation(cite, sourceByID, user, args)
		if err != nil {
			return toolwire.EvidenceFact{}, err
		}
		item.Citations = append(item.Citations, citation)
	}
	if len(item.Citations) == 0 {
		return toolwire.EvidenceFact{}, errFrozenIdentity
	}
	return item, nil
}

func frozenCitation(cite rulepack.Citation, sources map[string]frozenSource, user accounts.User, args toolArguments) (toolwire.EvidenceCitation, error) {
	source, ok := sources[cite.SourceID]
	if !validCitationBinding(cite, source, ok, user, args) {
		return toolwire.EvidenceCitation{}, errFrozenIdentity
	}
	if !validCitationQuote(cite, source.text) {
		return toolwire.EvidenceCitation{}, errFrozenIdentity
	}
	return toolwire.EvidenceCitation{DocumentID: source.document.ID, Filename: source.document.Filename, DocumentRole: source.document.Role, OriginalDigest: source.document.Digest, ParsedDocumentID: source.parsed.ID, ParserID: source.parsed.ParserID, ParserVersion: source.parsed.ParserVersion, ConfigHash: source.parsed.ConfigHash, NormalizationVersion: source.parsed.NormalizationVersion, NormalizedDigest: source.parsed.NormalizedDigest, ArtifactDigest: source.parsed.ArtifactDigest, SourceVersion: cite.SourceVersion, SourceDigest: cite.SourceDigest, Start: cite.Start, End: cite.End, Quote: cite.Quote}, nil
}

func validCitationBinding(cite rulepack.Citation, source frozenSource, exists bool, user accounts.User, args toolArguments) bool {
	return exists && cite.CaseID == args.caseID && cite.TenantID == accounts.Tenant(user) && cite.SourceVersion == source.parsed.ID && cite.SourceDigest == source.parsed.NormalizedDigest
}

func validCitationQuote(cite rulepack.Citation, text string) bool {
	runes := []rune(text)
	return cite.Start >= 0 && cite.End >= cite.Start && cite.End <= len(runes) && cite.End-cite.Start <= toolwire.EvidenceMaxQuoteRunes && string(runes[cite.Start:cite.End]) == cite.Quote
}

func workspaceSignature(workspace toolcontract.FrozenWorkspace) string {
	attempt := workspace.Attempt
	pinned := make(map[string]struct{}, len(attempt.ParsedDocumentIDs))
	for _, id := range attempt.ParsedDocumentIDs {
		pinned[id] = struct{}{}
	}
	items := make([]toolcontract.EvidenceDocument, 0, len(pinned))
	for _, item := range workspace.Documents {
		if item.ParsedDocument == nil {
			continue
		}
		if _, selected := pinned[item.ParsedDocument.ID]; selected {
			items = append(items, item)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Document.ID < items[j].Document.ID })
	var builder strings.Builder
	builder.Grow(128 + len(items)*256)
	inputHash := ""
	if attempt.InputHash != nil {
		inputHash = *attempt.InputHash
	}
	fmt.Fprintf(&builder, "%s\x00%s\x00%s\x00%s\x00%s\x00", workspace.Case.ID, workspace.Case.TenantID, workspace.SnapshotRunID, attempt.ID, inputHash)
	for _, item := range items {
		parsed := item.ParsedDocument
		fmt.Fprintf(&builder, "%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00", item.Document.ID, item.Document.Digest, parsed.ID, parsed.OriginalDigest, parsed.ParserID, parsed.ParserVersion, parsed.ConfigHash, parsed.NormalizationVersion, parsed.NormalizedDigest+":"+parsed.ArtifactDigest)
	}
	return builder.String()
}
