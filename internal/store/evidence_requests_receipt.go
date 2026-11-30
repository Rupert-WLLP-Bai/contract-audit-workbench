// File metadata (manifest mirror):
// Purpose: Evidence receipt submission records a pre-existing uploaded document or an answer for a supplementary material request, plus the helper checks that tie the receipt back to frozen documents and to evidence citations in evaluations or agent gaps.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/agentflow"
	"contractaudit/internal/docversion"
	"contractaudit/internal/fault"

	"github.com/jackc/pgx/v5"
)

// SubmitEvidenceReceipt records a pre-existing uploaded document or an answer.
// Neither makes the request verified. The current task assignee or a case
// manager may submit, subject to current case review access.
func (s *Store) SubmitEvidenceReceipt(ctx context.Context, user accounts.User, caseID, requestID string, input EvidenceReceiptInput) (EvidenceRequest, EvidenceReceipt, error) {
	ctx = commandContext(ctx, user)
	if err := evidenceRequestWritable(s); err != nil {
		return EvidenceRequest{}, EvidenceReceipt{}, err
	}
	input.Answer = strings.TrimSpace(input.Answer)
	if !experienceIdentity(requestID) || input.ExpectedVersion < 1 || !evidenceRequestKey(input.IdempotencyKey) ||
		(input.DocumentID == "") == (input.Answer == "") || input.DocumentID != "" && !experienceIdentity(input.DocumentID) ||
		input.Answer != "" && !validBusinessText(input.Answer, 4000) {
		return EvidenceRequest{}, EvidenceReceipt{}, fault.Invalid("提交时需要选择一份材料或填写答复，并提供预期版本和请求标识")
	}
	hash, err := evidenceRequestHash("received", input)
	if err != nil {
		return EvidenceRequest{}, EvidenceReceipt{}, err
	}
	tx, current, item, err := s.beginExperienceCase(ctx, user, caseID, access.Review)
	if err != nil {
		return EvidenceRequest{}, EvidenceReceipt{}, err
	}
	defer tx.Rollback(context.Background())
	if err := businessWritable(item); err != nil {
		return EvidenceRequest{}, EvidenceReceipt{}, err
	}
	request, err := evidenceRequestByID(ctx, tx, item, requestID)
	if err != nil {
		return EvidenceRequest{}, EvidenceReceipt{}, err
	}
	task, err := evidenceTask(ctx, tx, item, request.TaskID)
	if err != nil {
		return EvidenceRequest{}, EvidenceReceipt{}, err
	}
	if current.ID != task.AssigneeID && !authorizeCase(item, current, access.Manage) {
		return EvidenceRequest{}, EvidenceReceipt{}, fault.Forbidden("只有当前任务责任人或案件管理人可以提交")
	}
	prior, found, err := evidenceRequestReplay(ctx, tx, item, current.ID, "received", input.IdempotencyKey, hash, requestID)
	if err != nil {
		return EvidenceRequest{}, EvidenceReceipt{}, err
	}
	if found {
		if prior.Receipt == nil {
			return EvidenceRequest{}, EvidenceReceipt{}, errors.New("receipt event has no receipt")
		}
		if err := tx.Commit(ctx); err != nil {
			return EvidenceRequest{}, EvidenceReceipt{}, err
		}
		return prior.Request, *prior.Receipt, nil
	}
	if request.Version != input.ExpectedVersion || request.Status == "verified" {
		return EvidenceRequest{}, EvidenceReceipt{}, fault.Conflict("补充材料请求状态或版本已变化")
	}
	var digest string
	if input.DocumentID != "" {
		var role string
		err := tx.QueryRow(ctx, `SELECT role,digest FROM documents WHERE tenant_id=$1 AND org_id=$2 AND case_id=$3 AND id=$4`,
			item.TenantID, item.OwnerOrgID, item.ID, input.DocumentID).Scan(&role, &digest)
		if errors.Is(err, pgx.ErrNoRows) {
			return EvidenceRequest{}, EvidenceReceipt{}, fault.Invalid("提交材料不属于当前案件")
		}
		if err != nil {
			return EvidenceRequest{}, EvidenceReceipt{}, err
		}
		if request.MaterialRole != "" && role != request.MaterialRole {
			return EvidenceRequest{}, EvidenceReceipt{}, fault.Invalid("提交材料角色与请求不一致")
		}
		if _, err := docversion.ParseDigest(digest); err != nil {
			return EvidenceRequest{}, EvidenceReceipt{}, fault.Conflict("提交材料缺少有效原件摘要")
		}
	}
	id, err := newID("ereceipt_")
	if err != nil {
		return EvidenceRequest{}, EvidenceReceipt{}, err
	}
	// Case-locked review acceptance and receipt insertion share this sequence
	// fence. It proves the later attempt was accepted after this receipt even
	// when application and database clocks disagree or have coarse precision.
	var runSequence int64
	var attemptOrdinal int
	err = tx.QueryRow(ctx, `SELECT r.seq,COALESCE(MAX(a.ordinal),0) FROM review_runs r
		LEFT JOIN review_attempts a ON a.tenant_id=r.tenant_id AND a.org_id=r.org_id AND a.run_id=r.id
		WHERE r.tenant_id=$1 AND r.org_id=$2 AND r.case_id=$3 GROUP BY r.seq ORDER BY r.seq DESC LIMIT 1`,
		item.TenantID, item.OwnerOrgID, item.ID).Scan(&runSequence, &attemptOrdinal)
	if err != nil {
		return EvidenceRequest{}, EvidenceReceipt{}, err
	}
	var createdAt time.Time
	if err := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&createdAt); err != nil {
		return EvidenceRequest{}, EvidenceReceipt{}, err
	}
	receipt := EvidenceReceipt{ID: id, RequestID: request.ID, CaseID: item.ID, DocumentID: input.DocumentID,
		DocumentDigest: digest, Answer: input.Answer, SubmittedBy: current.ID, CreatedAt: createdAt.UTC(),
		ReviewWatermarkRunSequence: runSequence, ReviewWatermarkAttemptOrdinal: attemptOrdinal}
	raw, err := json.Marshal(receipt)
	if err != nil {
		return EvidenceRequest{}, EvidenceReceipt{}, err
	}
	var documentID *string
	if input.DocumentID != "" {
		documentID = &input.DocumentID
	}
	_, err = tx.Exec(ctx, `INSERT INTO evidence_receipts (tenant_id,org_id,case_id,request_id,receipt_id,document_id,record_json,created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, item.TenantID, item.OwnerOrgID, item.ID, request.ID, id, documentID, raw, receipt.CreatedAt)
	if err != nil {
		return EvidenceRequest{}, EvidenceReceipt{}, err
	}
	request.Status, request.Version, request.UpdatedAt = "received", request.Version+1, receipt.CreatedAt
	if err := updateEvidenceRequest(ctx, tx, item, input.ExpectedVersion, request); err != nil {
		return EvidenceRequest{}, EvidenceReceipt{}, err
	}
	if err := insertEvidenceEvent(ctx, tx, item, current.ID, "received", input.IdempotencyKey, hash, request, evidenceEventDetail{Receipt: &receipt}); err != nil {
		return EvidenceRequest{}, EvidenceReceipt{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return EvidenceRequest{}, EvidenceReceipt{}, err
	}
	return request, receipt, nil
}

func evidenceReceiptByID(ctx context.Context, tx pgx.Tx, item Case, requestID, receiptID string) (EvidenceReceipt, error) {
	var raw []byte
	var createdAt time.Time
	err := tx.QueryRow(ctx, `SELECT record_json,created_at FROM evidence_receipts
		WHERE tenant_id=$1 AND org_id=$2 AND case_id=$3 AND request_id=$4 AND receipt_id=$5`,
		item.TenantID, item.OwnerOrgID, item.ID, requestID, receiptID).Scan(&raw, &createdAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return EvidenceReceipt{}, fault.NotFound("没有找到对应提交记录")
	}
	if err != nil {
		return EvidenceReceipt{}, err
	}
	var receipt EvidenceReceipt
	if err := json.Unmarshal(raw, &receipt); err != nil {
		return EvidenceReceipt{}, err
	}
	if receipt.ID != receiptID || receipt.RequestID != requestID || receipt.CaseID != item.ID || !receipt.CreatedAt.Equal(createdAt) ||
		receipt.ReviewWatermarkRunSequence < 1 || receipt.ReviewWatermarkAttemptOrdinal < 0 {
		return EvidenceReceipt{}, errors.New("stored evidence receipt identity is inconsistent")
	}
	return receipt, nil
}

func receiptMatchesEvidence(request EvidenceRequest, receipt EvidenceReceipt, documents []FrozenDocument, ref ExperienceEvidenceRef) bool {
	for _, document := range documents {
		if document.Document.ID != ref.DocumentID || request.MaterialRole != "" && document.Document.Role != request.MaterialRole {
			continue
		}
		if receipt.DocumentID != "" && document.Document.ID == receipt.DocumentID && document.Document.Digest == receipt.DocumentDigest ||
			receipt.Answer != "" && strings.Contains(ref.Quote, receipt.Answer) {
			return true
		}
	}
	return false
}

func evidenceRefCovers(outer, inner ExperienceEvidenceRef) bool {
	if outer.DocumentID != inner.DocumentID || outer.ParsedDocumentID != inner.ParsedDocumentID ||
		outer.NormalizedDigest != inner.NormalizedDigest || outer.Start > inner.Start || outer.End < inner.End || inner.End <= inner.Start {
		return false
	}
	text := []rune(outer.Quote)
	start, end := inner.Start-outer.Start, inner.End-outer.Start
	return start >= 0 && end <= len(text) && string(text[start:end]) == inner.Quote
}

// A rule result is usable only if its own frozen fact citation or finding
// identifies the submitted material. A quotation merely present elsewhere in
// the attempt is not proof that the selected check used it.
func observedEvaluationReceipt(ctx context.Context, tx pgx.Tx, item Case, st state, input AttemptInput,
	request EvidenceRequest, receipt EvidenceReceipt, evaluation ConstraintEval, supplied []ExperienceEvidenceRef) (bool, error) {
	for _, observation := range evaluation.Evidence {
		linked := observation.FactID == ""
		for _, factID := range evaluation.FactIDs {
			if factID != "" && factID == observation.FactID {
				linked = true
				break
			}
		}
		if !linked || !receiptMatchesEvidence(request, receipt, input.Documents, observation.Ref) {
			continue
		}
		for _, ref := range supplied {
			if !evidenceRefCovers(ref, observation.Ref) {
				continue
			}
			if err := verifyFeedbackEvidence(ctx, tx, item, evaluation.RunID, evaluation.AttemptID, input.Documents, observation.Ref); err != nil {
				return false, err
			}
			return true, nil
		}
	}
	if evaluation.FindingID == "" {
		return false, nil
	}
	for _, finding := range st.findingsForAttempt(evaluation.RunID, evaluation.AttemptID) {
		if finding.ID != evaluation.FindingID || finding.CaseID != item.ID || finding.Origin != "rule" ||
			finding.Domain != evaluation.Domain || finding.Relation != evaluation.Relation {
			continue
		}
		for _, anchor := range finding.Anchors {
			if anchor.Status != "located" || anchor.DocumentID == "" || anchor.ParsedDocumentID == "" || anchor.NormalizedDigest == "" ||
				anchor.Quote == "" || anchor.Start < 0 || anchor.End <= anchor.Start {
				continue
			}
			actual := ExperienceEvidenceRef{DocumentID: anchor.DocumentID, ParsedDocumentID: anchor.ParsedDocumentID,
				NormalizedDigest: anchor.NormalizedDigest, Quote: anchor.Quote, Start: anchor.Start, End: anchor.End}
			if !receiptMatchesEvidence(request, receipt, input.Documents, actual) {
				continue
			}
			for _, ref := range supplied {
				if !evidenceRefCovers(ref, actual) {
					continue
				}
				if err := verifyFeedbackEvidence(ctx, tx, item, evaluation.RunID, evaluation.AttemptID, input.Documents, actual); err != nil {
					return false, err
				}
				return true, nil
			}
		}
	}
	return false, nil
}

// Agent gap evidence IDs include the document identities actually cited by the
// verified check. A typed fact may instead be referenced by its own identity;
// in that case its located anchor must be covered by the supplied evidence.
func observedGapReceipt(request EvidenceRequest, receipt EvidenceReceipt, input AttemptInput, gap agentflow.GapReport,
	review agentflow.AgentReview, supplied []ExperienceEvidenceRef) bool {
	for _, id := range gap.EvidenceIDs {
		for _, ref := range supplied {
			if id == ref.DocumentID && receiptMatchesEvidence(request, receipt, input.Documents, ref) {
				return true
			}
		}
		for _, fact := range review.Evidence {
			anchor := fact.Anchor
			if fact.EvidenceID != id || fact.Verification != "typed_semantic_and_frozen_quote_verified" || anchor.Status != "located" {
				continue
			}
			actual := ExperienceEvidenceRef{DocumentID: anchor.DocumentID, ParsedDocumentID: anchor.ParsedDocumentID,
				NormalizedDigest: anchor.NormalizedDigest, Quote: anchor.Quote, Start: anchor.Start, End: anchor.End}
			if !receiptMatchesEvidence(request, receipt, input.Documents, actual) {
				continue
			}
			for _, ref := range supplied {
				if evidenceRefCovers(ref, actual) {
					return true
				}
			}
		}
	}
	return false
}
