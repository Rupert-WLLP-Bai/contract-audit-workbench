// File metadata (manifest mirror):
// Purpose: Selects frozen document sources and validates original document integrity with identity and size-limit error semantics.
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
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sort"
	"unicode/utf8"

	"contractaudit/internal/accounts"
	"contractaudit/internal/rulepack"
	"contractaudit/internal/toolcontract"
)

var (
	errFrozenIdentity = errors.New("frozen evidence identity mismatch")
	errEvidenceLimit  = errors.New("evidence processing limit exceeded")
)

func pinnedDocumentIDs(ids []string) (map[string]struct{}, error) {
	pinned := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id == "" {
			return nil, errFrozenIdentity
		}
		if _, exists := pinned[id]; exists {
			return nil, errFrozenIdentity
		}
		pinned[id] = struct{}{}
	}
	if len(pinned) > maxWorkspaceDocs {
		return nil, errEvidenceLimit
	}
	return pinned, nil
}

func selectFrozenSources(ctx context.Context, user accounts.User, args toolArguments, workspace toolcontract.FrozenWorkspace, pinned map[string]struct{}) ([]frozenSource, []rulepack.Source, error) {
	sources := make([]frozenSource, 0, len(pinned))
	ruleSources := make([]rulepack.Source, 0, len(pinned))
	seenPinned := make(map[string]struct{}, len(pinned))
	totalBytes := 0
	for _, item := range workspace.Documents {
		source, ruleSource, include, bytes, err := collectFrozenSource(ctx, item, user, args, pinned, seenPinned)
		if err != nil {
			return nil, nil, err
		}
		if !include {
			continue
		}
		totalBytes += bytes
		if totalBytes > maxSourceBytes {
			return nil, nil, errEvidenceLimit
		}
		sources = append(sources, source)
		ruleSources = append(ruleSources, ruleSource)
	}
	if err := finalizeFrozenSources(sources, ruleSources, seenPinned, pinned); err != nil {
		return nil, nil, err
	}
	return sources, ruleSources, nil
}

func collectFrozenSource(ctx context.Context, item toolcontract.EvidenceDocument, user accounts.User, args toolArguments, pinned, seen map[string]struct{}) (frozenSource, rulepack.Source, bool, int, error) {
	if err := ctx.Err(); err != nil {
		return frozenSource{}, rulepack.Source{}, false, 0, err
	}
	parsed := item.ParsedDocument
	if parsed == nil {
		return frozenSource{}, rulepack.Source{}, false, 0, nil
	}
	if _, selected := pinned[parsed.ID]; !selected {
		return frozenSource{}, rulepack.Source{}, false, 0, nil
	}
	if _, exists := seen[parsed.ID]; exists {
		return frozenSource{}, rulepack.Source{}, false, 0, errFrozenIdentity
	}
	seen[parsed.ID] = struct{}{}
	source, ruleSource, include, err := selectedFrozenSource(item, user, args)
	if err != nil || !include {
		return source, ruleSource, include, 0, err
	}
	return source, ruleSource, true, len(source.text), nil
}

func finalizeFrozenSources(sources []frozenSource, ruleSources []rulepack.Source, seenPinned, pinned map[string]struct{}) error {
	if len(seenPinned) != len(pinned) {
		return errFrozenIdentity
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].document.ID < sources[j].document.ID })
	sort.Slice(ruleSources, func(i, j int) bool { return ruleSources[i].ID < ruleSources[j].ID })
	return nil
}

func selectedFrozenSource(item toolcontract.EvidenceDocument, user accounts.User, args toolArguments) (frozenSource, rulepack.Source, bool, error) {
	if err := validateFrozenDocumentIdentity(item, user, args); err != nil {
		return frozenSource{}, rulepack.Source{}, false, err
	}
	parsed := item.ParsedDocument
	if item.Document.Role != "draft_contract" || !item.Ready || parsed.Status != "ready" {
		return frozenSource{}, rulepack.Source{}, false, nil
	}
	digest, err := validateFrozenParsedDocument(item)
	if err != nil {
		return frozenSource{}, rulepack.Source{}, false, err
	}
	source := frozenSource{document: item.Document, parsed: parsed, text: parsed.Text}
	ruleSource := rulepack.Source{ID: item.Document.ID, Version: parsed.ID, TenantID: item.Document.TenantID, CaseID: item.Document.CaseID, Role: item.Document.Role, Digest: digest, Text: parsed.Text}
	return source, ruleSource, true, nil
}

func validateFrozenDocumentIdentity(item toolcontract.EvidenceDocument, user accounts.User, args toolArguments) error {
	parsed := item.ParsedDocument
	if item.Document.CaseID != args.caseID || item.Document.TenantID != accounts.Tenant(user) || item.Document.Digest == "" || parsed.DocumentID != item.Document.ID || parsed.OriginalDigest != item.Document.Digest || parsed.ArtifactDigest == "" {
		return errFrozenIdentity
	}
	return nil
}

func validateFrozenParsedDocument(item toolcontract.EvidenceDocument) (string, error) {
	parsed := item.ParsedDocument
	if !validFrozenParsedText(item) {
		return "", errFrozenIdentity
	}
	digest := sha256.Sum256([]byte(parsed.Text))
	normalizedDigest := hex.EncodeToString(digest[:])
	if normalizedDigest != parsed.NormalizedDigest {
		return "", errFrozenIdentity
	}
	return normalizedDigest, nil
}

func validFrozenParsedText(item toolcontract.EvidenceDocument) bool {
	parsed := item.ParsedDocument
	return parsed.ParserID != "" && parsed.ParserVersion != "" && parsed.ConfigHash != "" &&
		parsed.NormalizationVersion != "" && parsed.NormalizedDigest != "" && parsed.Text != "" &&
		item.Text == parsed.Text && utf8.ValidString(parsed.Text)
}
