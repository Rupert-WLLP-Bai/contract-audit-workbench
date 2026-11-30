// File metadata (manifest mirror):
// Purpose: Compares remediation submission drafts against original review and recheck evidence source collections.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

func sameRemediationSources(original, verification AttemptInput, submittedDraftIDs []string) bool {
	if !validSubmittedDraftIDs(submittedDraftIDs) {
		return false
	}
	before := remediationSourceMap(original.Documents)
	after, ok := readyVerificationSourceMap(verification.Documents)
	if !ok {
		return false
	}
	submitted := submittedDraftSet(submittedDraftIDs, after)
	if submitted == nil || !verificationHasOnlySubmittedDrafts(after, submitted) {
		return false
	}
	return unchangedOriginalSources(before, after)
}

func validSubmittedDraftIDs(ids []string) bool {
	return len(ids) != 0 && uniqueNonempty(ids)
}

func remediationSourceMap(documents []FrozenDocument) map[string]FrozenDocument {
	byID := make(map[string]FrozenDocument, len(documents))
	for _, frozen := range documents {
		byID[frozen.Document.ID] = frozen
	}
	return byID
}

func readyVerificationSourceMap(documents []FrozenDocument) (map[string]FrozenDocument, bool) {
	byID := make(map[string]FrozenDocument, len(documents))
	for _, frozen := range documents {
		if !frozen.Ready || frozen.ParseError != "" || frozen.ParsedDocumentID == "" {
			return nil, false
		}
		byID[frozen.Document.ID] = frozen
	}
	return byID, true
}

func submittedDraftSet(ids []string, after map[string]FrozenDocument) map[string]bool {
	submitted := make(map[string]bool, len(ids))
	for _, id := range ids {
		frozen, ok := after[id]
		if !ok || frozen.Document.Role != "draft_contract" || frozen.Document.ID == "" || frozen.OriginalHash != frozen.Document.Digest {
			return nil
		}
		submitted[id] = true
	}
	return submitted
}

func verificationHasOnlySubmittedDrafts(after map[string]FrozenDocument, submitted map[string]bool) bool {
	for id, frozen := range after {
		if frozen.Document.Role == "draft_contract" && !submitted[id] {
			return false
		}
	}
	return true
}

func unchangedOriginalSources(before, after map[string]FrozenDocument) bool {
	for id, frozen := range before {
		if frozen.Document.Role == "draft_contract" {
			continue
		}
		current, ok := after[id]
		if !ok || current.Document.Digest != frozen.Document.Digest || current.ParsedDocumentID != frozen.ParsedDocumentID ||
			current.ParsedArtifactDigest != frozen.ParsedArtifactDigest || current.OriginalHash != frozen.OriginalHash {
			return false
		}
	}
	return true
}
