// File metadata (manifest mirror):
// Purpose: In-memory parsed index lookups, acceptance parse planning, and immutable parse history verification.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"contractaudit/internal/docir"
)

func (st state) latestParsed(documentID, configHash string) (ParsedDocument, bool) {
	var latest ParsedDocument
	ok := false
	for _, parsed := range st.ParsedDocuments {
		if parsed.DocumentID != documentID || (configHash != "" && parsed.ConfigHash != configHash) {
			continue
		}
		if !ok || parsed.SelectionOrder > latest.SelectionOrder {
			latest, ok = parsed, true
		}
	}
	return latest, ok
}

func (st state) parsedByID(id string) (ParsedDocument, bool) {
	for i := len(st.ParsedDocuments) - 1; i >= 0; i-- {
		if st.ParsedDocuments[i].ID == id {
			return st.ParsedDocuments[i], true
		}
	}
	return ParsedDocument{}, false
}

func (st state) documentByIdentity(id, digest string) (Document, bool) {
	for _, doc := range st.Documents {
		if doc.ID == id && doc.Digest == digest {
			return doc, true
		}
	}
	return Document{}, false
}

func (s *Store) acceptanceParsePlan(ctx context.Context, st state, docs []Document, models Models) ([]FrozenDocument, []AttemptParseSelection, error) {
	previous := map[string]AttemptParseSelection{}
	mayReusePrevious := false
	if len(docs) > 0 {
		if run, ok := st.latestRun(docs[0].CaseID); ok {
			previousSnapshot := st.snapshotOf(run.ID)
			configuration := make([]FrozenDocument, len(docs))
			for i, doc := range docs {
				_, _, configHash := s.parserConfigurationWithModels(doc, models)
				configuration[i].ConfigHash = configHash
			}
			compilerRef := ""
			if item, exists := st.caseByID(docs[0].CaseID); exists {
				compilerRef = telecomCompilerRefForCase(item)
			}
			candidate := currentSignatureFor(documentIDs(docs), configuration, models, compilerRef)
			// Reuse is decided against the full run configuration, which now includes
			// the frozen governed pack and planner identity. Compare those from the
			// previous snapshot itself so an unchanged pending start stays idempotent.
			candidate = withFrozenGovernance(candidate, previousSnapshot)
			mayReusePrevious = sameDocumentSet(previousSnapshot.DocumentIDs, candidate.DocumentIDs) &&
				sameRunConfiguration(previousSnapshot, candidate)
			if attempt, ok := st.latestAttempt(run.ID); ok {
				for _, selection := range st.parseSelectionsForAttempt(attempt.ID) {
					previous[selection.DocumentID] = selection
				}
			}
		}
	}
	if mayReusePrevious {
		for _, selection := range previous {
			if parsed, exists := st.latestParsed(selection.DocumentID, selection.ConfigHash); exists && parsed.SelectionOrder > selection.SelectionOrder {
				mayReusePrevious = false
				break
			}
		}
	}
	frozen := make([]FrozenDocument, len(docs))
	selections := make([]AttemptParseSelection, len(docs))
	for i, doc := range docs {
		parserID, parserVersion, configHash := s.parserConfigurationWithModels(doc, models)
		parsed, hasParsed := st.latestParsed(doc.ID, configHash)
		prior, hasPrior := previous[doc.ID]
		reusePrior := mayReusePrevious && hasPrior && prior.OriginalDigest == doc.Digest && prior.ConfigHash == configHash &&
			prior.ParserID == parserID && prior.ParserVersion == parserVersion && prior.NormalizationVersion == docir.NormalizationVersion &&
			prior.SelectionOrder > 0 && prior.ParsedDocumentID != "" && (!hasParsed || prior.SelectionOrder > parsed.SelectionOrder)
		if hasPrior && hasParsed && prior.ConfigHash == configHash && prior.SelectionOrder == parsed.SelectionOrder && prior.ParsedDocumentID != parsed.ID {
			return nil, nil, errors.New("parse selection generation has conflicting artifact identities")
		}
		var selection AttemptParseSelection
		if reusePrior {
			selection = prior
		} else if hasParsed {
			if err := s.verifyParsedRecordContext(ctx, parsed, doc); err != nil {
				return nil, nil, err
			}
			selection = AttemptParseSelection{
				DocumentID: doc.ID, OriginalDigest: doc.Digest, ParsedDocumentID: parsed.ID,
				SelectionOrder: parsed.SelectionOrder, ParserID: parsed.ParserID, ParserVersion: parsed.ParserVersion,
				ConfigHash: parsed.ConfigHash, NormalizationVersion: parsed.NormalizationVersion,
				ArtifactDigest: parsed.ArtifactDigest,
			}
		} else {
			var err error
			selection, err = s.newParseSelection(ctx, doc, models)
			if err != nil {
				return nil, nil, err
			}
		}
		selections[i] = selection
		if parsed, ok := st.parsedByID(selection.ParsedDocumentID); ok && parsed.SelectionOrder == selection.SelectionOrder {
			if err := s.verifyParsedRecordContext(ctx, parsed, doc); err != nil {
				return nil, nil, err
			}
			frozen[i] = frozenFromParsed(doc, parsed)
		} else {
			frozen[i] = frozenFromSelection(doc, selection)
		}
	}
	return frozen, selections, nil
}

func (s *Store) validateLoadedParseHistory(st state) error {
	for _, attempt := range st.Attempts {
		input, hasInput := st.attemptInput(attempt.ID)
		selections := st.parseSelectionsForAttempt(attempt.ID)
		switch attempt.HistoryKind {
		case "legacy_unfrozen":
			continue
		case "preparing":
			if hasInput {
				return fmt.Errorf("preparing attempt %s already has frozen input", attempt.ID)
			}
			if err := s.verifyAttemptSelectionSnapshot(st, attempt, selections); err != nil {
				return err
			}
		case "frozen":
			if err := s.verifyAttemptSelectionSnapshot(st, attempt, selections); err != nil {
				return err
			}
			if !hasInput || input.AttemptID != attempt.ID || input.RunID != attempt.RunID {
				return fmt.Errorf("frozen attempt %s has no matching input", attempt.ID)
			}
			snapshot := st.snapshotOf(attempt.RunID)
			inputHash, err := frozenInputHash(snapshot, input.Documents)
			if err != nil || inputHash != input.InputHash || !frozenInputMatchesSnapshot(snapshot, input.Documents) ||
				!attemptSelectionsMatchFrozen(selections, input.Documents) {
				return fmt.Errorf("frozen attempt %s input does not match its immutable selection", attempt.ID)
			}
			if err := s.verifyFrozenDocuments(st, input.Documents); err != nil {
				return fmt.Errorf("frozen attempt %s artifact integrity check: %w", attempt.ID, err)
			}
		default:
			if hasInput && attempt.HistoryKind != "legacy_unfrozen" {
				return fmt.Errorf("attempt %s has input without a recognized provenance state", attempt.ID)
			}
		}
	}
	return nil
}

func (s *Store) verifyAttemptSelectionSnapshot(st state, attempt Attempt, selections []AttemptParseSelection) error {
	snapshot := st.snapshotOf(attempt.RunID)
	if len(selections) == 0 || len(selections) != len(snapshot.DocumentIDs) {
		return fmt.Errorf("attempt %s has no complete pinned parse selection", attempt.ID)
	}
	frozen := make([]FrozenDocument, len(selections))
	documentIDs := make([]string, len(selections))
	parsedIDs := make([]string, len(selections))
	for i, selection := range selections {
		if selection.AttemptID != attempt.ID || selection.RunID != attempt.RunID || selection.SelectionOrder <= 0 ||
			!validParsedID(selection.ParsedDocumentID) || selection.ParserID == "" || selection.ParserVersion == "" ||
			selection.ConfigHash == "" || !supportedNormalizationVersion(selection.NormalizationVersion) {
			return fmt.Errorf("attempt %s contains invalid parse selection metadata", attempt.ID)
		}
		doc, ok := st.documentByIdentity(selection.DocumentID, selection.OriginalDigest)
		if !ok {
			return fmt.Errorf("attempt %s parse selection references a missing original", attempt.ID)
		}
		documentIDs[i] = selection.DocumentID
		parsedIDs[i] = selection.ParsedDocumentID
		frozen[i] = frozenFromSelection(doc, selection)
		if parsed, ok := st.parsedByID(selection.ParsedDocumentID); ok {
			if parsed.SelectionOrder != selection.SelectionOrder || parsed.DocumentID != selection.DocumentID ||
				parsed.OriginalDigest != selection.OriginalDigest || parsed.ParserID != selection.ParserID ||
				parsed.ParserVersion != selection.ParserVersion || parsed.ConfigHash != selection.ConfigHash ||
				parsed.NormalizationVersion != selection.NormalizationVersion ||
				(selection.ArtifactDigest != "" && parsed.ArtifactDigest != selection.ArtifactDigest) {
				return fmt.Errorf("attempt %s parse selection differs from its artifact", attempt.ID)
			}
			if err := s.verifyParsedRecordContext(context.Background(), parsed, doc); err != nil {
				return fmt.Errorf("attempt %s parse artifact integrity check: %w", attempt.ID, err)
			}
		} else if selection.ArtifactDigest != "" {
			return fmt.Errorf("attempt %s parse selection references a missing artifact", attempt.ID)
		}
	}
	if !sameDocumentSet(snapshot.DocumentIDs, documentIDs) || !sameDocumentSet(snapshot.ParsedDocumentIDs, parsedIDs) ||
		snapshot.ParseSelectionHash != selectionHash(frozen) || snapshot.ParserConfigurationID != frozenConfigHash(frozen) {
		return fmt.Errorf("attempt %s parse selection does not match its run snapshot", attempt.ID)
	}
	return nil
}

func (s *Store) verifyFrozenDocuments(st state, docs []FrozenDocument) error {
	return s.verifyFrozenDocumentsContext(context.Background(), st, docs)
}

func (s *Store) verifyFrozenDocumentsContext(ctx context.Context, st state, docs []FrozenDocument) error {
	for _, frozen := range docs {
		if !validParsedID(frozen.ParsedDocumentID) {
			if frozen.SelectionOrder != 0 || frozen.ParsedArtifactDigest != "" || frozen.ConfigHash != "" || frozen.ParserID != "" ||
				frozen.ParserVersion != "" || frozen.NormalizationVersion != "" || frozen.IRDigest != "" ||
				frozen.ParsedCreatedAt != "" || frozen.ParsedStatus != "" || frozen.NormalizedHash != nil {
				return errors.New("legacy frozen input contains partial parse provenance")
			}
			continue
		}
		parsed, ok := st.parsedByID(frozen.ParsedDocumentID)
		if !ok || parsed.ArtifactDigest != frozen.ParsedArtifactDigest {
			return errors.New("frozen input references a missing or different parsed artifact")
		}
		doc, ok := st.documentByIdentity(frozen.Document.ID, frozen.OriginalHash)
		if !ok || doc.Digest != frozen.Document.Digest {
			return errors.New("frozen input original identity is missing")
		}
		if err := s.verifyParsedRecordContext(ctx, parsed, doc); err != nil {
			return err
		}
		if err := verifyFrozenParsedPayload(frozen, parsed); err != nil {
			return err
		}
	}
	return nil
}

func verifyFrozenParsedPayload(frozen FrozenDocument, parsed ParsedDocument) error {
	left, _ := json.Marshal(frozen.IR)
	right, _ := json.Marshal(parsed.IR)
	if frozen.Text != parsed.Text || frozen.Ready != (parsed.Status == "ready") || frozen.FromOCR != parsed.FromOCR ||
		frozen.ParseError != parsed.ParseError || string(left) != string(right) || frozen.SelectionOrder != parsed.SelectionOrder || frozen.ConfigHash != parsed.ConfigHash ||
		frozen.ParserID != parsed.ParserID || frozen.ParserVersion != parsed.ParserVersion ||
		frozen.ParsedCreatedAt != parsed.CreatedAt || frozen.ParsedStatus != parsed.Status || frozen.IRDigest != parsed.IRDigest {
		return errors.New("frozen input payload differs from its parsed artifact")
	}
	if parsed.NormalizedDigest == "" && frozen.NormalizedHash != nil || parsed.NormalizedDigest != "" &&
		(frozen.NormalizedHash == nil || *frozen.NormalizedHash != parsed.NormalizedDigest) {
		return errors.New("frozen input normalized digest differs from its parsed artifact")
	}
	return nil
}

func (s *Store) currentParserConfigurationMatches(st state, docs []FrozenDocument) bool {
	for _, frozen := range docs {
		doc, ok := st.documentByIdentity(frozen.Document.ID, frozen.Document.Digest)
		if !ok {
			return false
		}
		_, _, currentHash := s.parserConfiguration(doc)
		if currentHash != frozen.ConfigHash {
			return false
		}
	}
	return true
}

func validParsedID(id string) bool { return strings.TrimSpace(id) != "" }
