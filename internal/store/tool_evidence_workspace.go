// File metadata (manifest mirror):
// Purpose: Projects an existing authorized review attempt to the minimum frozen evidence contract used by Tool Gateway.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-28
// Updated: 2026-11-28
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"contractaudit/internal/accounts"
	"contractaudit/internal/toolcontract"
)

// ReadToolEvidence uses the authorized attempt read and projects the fields
// the tool needs to verify scope, citations, and the frozen input.
func (s *Store) ReadToolEvidence(user accounts.User, caseID, runID, attemptID string) (toolcontract.FrozenWorkspace, error) {
	workspace, err := s.WorkspaceAttempt(user, caseID, runID, attemptID)
	if err != nil {
		return toolcontract.FrozenWorkspace{}, err
	}

	scope := workspace.Case
	evidence := toolcontract.FrozenWorkspace{
		Case: toolcontract.CaseScope{
			ID: scope.ID, TenantID: scope.TenantID, BusinessLine: scope.BusinessLine,
			Scenario: scope.Scenario, ContractType: scope.ContractType,
		},
		SnapshotRunID: workspace.Snapshot.RunID,
		Documents:     make([]toolcontract.EvidenceDocument, 0, len(workspace.Documents)),
	}
	if workspace.Execution != nil && workspace.Execution.Attempt != nil {
		attempt := workspace.Execution.Attempt
		evidence.Attempt = &toolcontract.FrozenAttempt{
			ID: attempt.ID, RunID: attempt.RunID, HistoryKind: attempt.HistoryKind,
			InputHash: attempt.InputHash, ParsedDocumentIDs: attempt.ParsedDocumentIDs,
		}
	}
	for _, item := range workspace.Documents {
		original := item.Document
		document := toolcontract.EvidenceDocument{
			Document: toolcontract.OriginalDocument{
				ID: original.ID, CaseID: original.CaseID, TenantID: original.TenantID,
				Role: original.Role, Filename: original.Filename, Digest: original.Digest,
			},
			Ready: item.Ready, Text: item.Text,
		}
		if parsed := item.ParsedDocument; parsed != nil {
			document.ParsedDocument = &toolcontract.ParsedDocument{
				ID: parsed.ID, DocumentID: parsed.DocumentID, OriginalDigest: parsed.OriginalDigest,
				ArtifactDigest: parsed.ArtifactDigest, Status: parsed.Status, Text: parsed.Text,
				ParserID: parsed.ParserID, ParserVersion: parsed.ParserVersion, ConfigHash: parsed.ConfigHash,
				NormalizationVersion: parsed.NormalizationVersion, NormalizedDigest: parsed.NormalizedDigest,
			}
		}
		evidence.Documents = append(evidence.Documents, document)
	}
	return evidence, nil
}
