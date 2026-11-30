// File metadata (manifest mirror):
// Purpose: Planner context request validation: knowledge references, canonical evaluations and verified facts shape checks.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package agentflow

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"
)

// The caller is responsible for authorization, publication, applicability and
// withdrawal checks on the frozen list. This validation only checks its shape
// and revalidates supplied typed facts against this attempt's frozen sources.
func validatePlannerContext(ctx context.Context, request Request) error {
	if !validPlannerContextCounts(request) {
		return ErrInput
	}
	if err := validateKnowledgeReferences(ctx, request.Knowledge); err != nil {
		return err
	}
	if err := validateKnowledgeSelection(request); err != nil {
		return err
	}
	if err := validateCanonicalEvaluations(request.CanonicalEvaluations); err != nil {
		return err
	}
	return validateVerifiedFacts(ctx, request)
}

func validPlannerContextCounts(request Request) bool {
	return len(request.Knowledge) <= MaxKnowledgeRecords && len(request.VerifiedFacts) <= maxContextReferences &&
		len(request.CanonicalEvaluations) <= maxContextReferences
}

func validateKnowledgeReferences(ctx context.Context, references []KnowledgeReference) error {
	seen := make(map[string]bool, len(references))
	for _, ref := range references {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !validKnowledgeReference(ref) {
			return ErrInput
		}
		key := ref.KnowledgeID + "\x00" + ref.VersionID
		if seen[key] {
			return ErrInput
		}
		seen[key] = true
	}
	return nil
}

func validKnowledgeReference(ref KnowledgeReference) bool {
	if !boundedIdentity(ref.KnowledgeID) || !boundedIdentity(ref.VersionID) || !normalizedDigest.MatchString(ref.ContentSHA256) ||
		!validKnowledgeReferenceKind(ref.Kind, ref.RequiresFactEvaluation) {
		return false
	}
	return validKnowledgeReferenceFields(ref)
}

func validKnowledgeReferenceKind(kind string, requiresFactEvaluation bool) bool {
	if !slices.Contains([]string{"policy", "guidance", "exception", "experience", "playbook"}, kind) {
		return false
	}
	return (kind != "experience" && kind != "exception" && kind != "playbook") || requiresFactEvaluation
}

func validKnowledgeReferenceFields(ref KnowledgeReference) bool {
	for _, field := range []string{ref.Summary, ref.Applicability, ref.Exclusions, ref.CheckAction,
		ref.MinimumEvidence, ref.Counterexamples, ref.SemanticChecks, ref.SourceSpans} {
		if !boundedContextField(field) {
			return false
		}
	}
	return true
}

func validateCanonicalEvaluations(evaluations []CanonicalEvaluation) error {
	seen := make(map[string]bool, len(evaluations))
	for _, evaluation := range evaluations {
		if !validCanonicalEvaluation(evaluation) || seen[evaluation.ID] {
			return ErrInput
		}
		for _, id := range evaluation.EvidenceIDs {
			if !boundedIdentity(id) {
				return ErrInput
			}
		}
		seen[evaluation.ID] = true
	}
	return nil
}

func validCanonicalEvaluation(evaluation CanonicalEvaluation) bool {
	return boundedIdentity(evaluation.ID) && validDomain(evaluation.Domain) && capabilityID.MatchString(evaluation.CapabilityID) &&
		len(evaluation.ReasonCode) <= 128 && utf8.ValidString(evaluation.ReasonCode) && len(evaluation.EvidenceIDs) <= 40 &&
		slices.Contains([]string{"compatible", "conflict", "insufficient", "unsupported", "unknown", "not_applicable"}, evaluation.Relation)
}

func validateVerifiedFacts(ctx context.Context, request Request) error {
	gaps := make(map[string]Gap, len(request.Gaps))
	for _, gap := range request.Gaps {
		gaps[gap.ID] = gap
	}
	evidence := make(map[string]Evidence, len(request.Evidence))
	for _, item := range request.Evidence {
		evidence[item.ID] = item
	}
	runesByID := make(map[string][]rune)
	seen := make(map[string]bool)
	for _, verified := range request.VerifiedFacts {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := validateVerifiedFact(verified, gaps, evidence, runesByID, seen); err != nil {
			return err
		}
	}
	return nil
}

func validateVerifiedFact(verified VerifiedFact, gaps map[string]Gap, evidence map[string]Evidence, runesByID map[string][]rune, seen map[string]bool) error {
	gap, found := gaps[verified.GapID]
	fact, citation := verified.Fact, verified.Fact.Citation
	item, exists := evidence[citation.EvidenceID]
	if !validVerifiedFactBinding(verified, gap, found, fact, citation, exists, seen) {
		return ErrInput
	}
	if !citationMatchesFrozenText(citation, item, runesByID) {
		return ErrInput
	}
	finding := Finding{Domain: verified.Domain, Capability: gap.Capability, Citations: []Citation{citation}}
	if validateSemanticFact(fact, finding, evidence) != nil {
		return ErrInput
	}
	seen[fact.ID] = true
	return nil
}

func validVerifiedFactBinding(verified VerifiedFact, gap Gap, gapFound bool, fact SemanticFact, citation Citation, evidenceFound bool, seen map[string]bool) bool {
	return gapFound && gap.Domain == verified.Domain && evidenceFound && !seen[fact.ID] && len(citation.Quote) <= maxQuoteBytes
}

func citationMatchesFrozenText(citation Citation, item Evidence, runesByID map[string][]rune) bool {
	text, loaded := runesByID[item.ID]
	if !loaded {
		text = []rune(item.Text)
		runesByID[item.ID] = text
	}
	return citation.Quote != "" && citation.Start >= 0 && citation.End > citation.Start && citation.End <= len(text) &&
		string(text[citation.Start:citation.End]) == citation.Quote
}

func boundedIdentity(value string) bool {
	return strings.TrimSpace(value) != "" && len(value) <= 128 && utf8.ValidString(value) && !strings.ContainsRune(value, '\x00')
}

func boundedContextField(value string) bool {
	return len(value) <= maxContextFieldBytes && utf8.ValidString(value)
}
