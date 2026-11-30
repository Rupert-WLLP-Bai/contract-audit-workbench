// File metadata (manifest mirror):
// Purpose: Preserves legacy Store execution types and hash entry points through concrete owner-model aliases and the original scope or shared-sort adapters.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-14
// Updated: 2026-11-28
// Revision: r2
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"sort"

	"contractaudit/internal/documentcontract"
	executionmodel "contractaudit/internal/execution/model"
)

type Run = executionmodel.Run
type Attempt = executionmodel.Attempt
type ReviewScopeIdentity = executionmodel.ReviewScopeIdentity
type AttemptParseSelection = executionmodel.AttemptParseSelection
type FrozenMaterialSelection = executionmodel.FrozenMaterialSelection
type FrozenDocument = documentcontract.FrozenDocument
type AttemptInput = executionmodel.AttemptInput[Document]
type RunSnapshot = executionmodel.RunSnapshot[PartyContextItem, ReviewKnowledgeSnapshot, ServiceObjectReviewContext]
type Anchor = executionmodel.Anchor
type EvaluationEvidenceRef = executionmodel.EvaluationEvidenceRef
type ExperienceEvidenceRef = executionmodel.EvaluationEvidenceRef
type EvaluationEvidence = executionmodel.EvaluationEvidence
type ConstraintEval = executionmodel.ConstraintEval
type FindingSeveritySource = executionmodel.FindingSeveritySource
type Finding = executionmodel.Finding

func inputHashVersion(snapshot RunSnapshot) int {
	return executionmodel.InputHashVersion(snapshot)
}

func frozenInputHash(snapshot RunSnapshot, docs []FrozenDocument) (string, error) {
	snapshot = scopeSnapshot(snapshot)
	// Preserve the old helper's observable in-place ordering of these shared
	// snapshot slices before the pure model computes from its own copy.
	sort.Strings(snapshot.DocumentIDs)
	sort.Strings(snapshot.ParsedDocumentIDs)
	return executionmodel.FrozenInputHash(snapshot, docs)
}

func selectionHash(docs []FrozenDocument) string {
	return executionmodel.SelectionHash(docs)
}

func frozenConfigHash(docs []FrozenDocument) string {
	return executionmodel.FrozenConfigHash(docs)
}

func frozenInputMatchesSnapshot(snapshot RunSnapshot, docs []FrozenDocument) bool {
	return executionmodel.FrozenInputMatchesSnapshot(snapshot, docs)
}

func attemptSelectionsMatchFrozen(selections []AttemptParseSelection, docs []FrozenDocument) bool {
	return executionmodel.AttemptSelectionsMatchFrozen(selections, docs)
}

func attemptOutputHash(st state, runID, attemptID, agentReviewDigest string) (string, error) {
	findings := st.findingsForAttempt(runID, attemptID)
	attempt, _ := st.attemptByID(attemptID)
	evaluations := st.evaluationsForAttempt(runID, attemptID)
	return executionmodel.AttemptOutputHash(findings, evaluations,
		attempt.RulePackHash, attempt.RulePackSnapshotDigest, attempt.RulePackCompilerRef, agentReviewDigest)
}
