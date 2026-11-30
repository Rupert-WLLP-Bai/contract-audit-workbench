// File metadata (manifest mirror):
// Purpose: Evidence request verification records an authorized human attestation only after a later frozen review produces the requested condition and identifies the receipt as evidence, and the append-only request event history.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-26
// Updated: 2026-11-26
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/agentflow"
	"contractaudit/internal/docversion"
	"contractaudit/internal/fault"
)

// VerifyEvidenceRequest records an authorized attestation only after the later
// frozen review actually produced the requested condition and identified the
// receipt as evidence for that check. Unknown, insufficient, missing or
// unlinked observations remain unresolved.
func (s *Store) VerifyEvidenceRequest(ctx context.Context, user accounts.User, caseID, requestID string, input EvidenceRequestVerifyInput) (EvidenceRequest, error) {
	ctx = commandContext(ctx, user)
	if err := evidenceRequestWritable(s); err != nil {
		return EvidenceRequest{}, err
	}
	input.Reason = strings.TrimSpace(input.Reason)
	if !experienceIdentity(requestID) || !experienceIdentity(input.RunID) || !experienceIdentity(input.AttemptID) ||
		(input.EvaluationID == "") == (input.GapID == "") || input.EvaluationID != "" && !experienceIdentity(input.EvaluationID) ||
		input.GapID != "" && !experienceIdentity(input.GapID) || !experienceIdentity(input.ReceiptID) || input.ExpectedVersion < 1 ||
		!evidenceRequestKey(input.IdempotencyKey) || !validBusinessText(input.Reason, 2000) || len(input.Evidence) == 0 || len(input.Evidence) > 32 {
		return EvidenceRequest{}, fault.Invalid("核验需要新执行记录、检查结果、提交记录、理由和本次审查使用的证据")
	}
	for _, ref := range input.Evidence {
		if !experienceIdentity(ref.DocumentID) || !experienceIdentity(ref.ParsedDocumentID) || ref.Quote == "" ||
			runeCount(ref.Quote) > 4096 || ref.Start < 0 || ref.End <= ref.Start {
			return EvidenceRequest{}, fault.Invalid("核验证据定位不完整")
		}
		if ref.NormalizedDigest != "" {
			if _, err := docversion.ParseDigest(ref.NormalizedDigest); err != nil {
				return EvidenceRequest{}, fault.Invalid("核验证据摘要无效")
			}
		}
	}
	hash, err := evidenceRequestHash("verified", input)
	if err != nil {
		return EvidenceRequest{}, err
	}
	tx, current, item, err := s.beginExperienceCase(ctx, user, caseID, access.Decide)
	if err != nil {
		return EvidenceRequest{}, err
	}
	defer tx.Rollback(context.Background())
	if !accounts.CanDecide(current.Role) {
		return EvidenceRequest{}, fault.Forbidden("当前角色不能核验补充材料")
	}
	if err := businessWritable(item); err != nil {
		return EvidenceRequest{}, err
	}
	prior, found, err := evidenceRequestReplay(ctx, tx, item, current.ID, "verified", input.IdempotencyKey, hash, requestID)
	if err != nil {
		return EvidenceRequest{}, err
	}
	if found {
		if err := tx.Commit(ctx); err != nil {
			return EvidenceRequest{}, err
		}
		return prior.Request, nil
	}
	request, err := evidenceRequestByID(ctx, tx, item, requestID)
	if err != nil {
		return EvidenceRequest{}, err
	}
	if request.Version != input.ExpectedVersion || request.Status != "received" {
		return EvidenceRequest{}, fault.Conflict("补充材料请求状态或版本已变化")
	}
	receipt, err := evidenceReceiptByID(ctx, tx, item, requestID, input.ReceiptID)
	if err != nil {
		return EvidenceRequest{}, err
	}
	if input.AttemptID == request.SourceAttemptID {
		return EvidenceRequest{}, fault.Conflict("请使用提交材料之后的新审查执行记录")
	}
	sourceState, sourceAttempt, _, err := s.evidenceAttempt(ctx, tx, item, request.SourceRunID, request.SourceAttemptID)
	if err != nil {
		return EvidenceRequest{}, err
	}
	if *sourceAttempt.InputHash != request.SourceInputHash || *sourceAttempt.OutputHash != request.SourceOutputHash {
		return EvidenceRequest{}, fault.Conflict("原审查保存的记录编号不一致")
	}
	var source ConstraintEval
	var sourceReview agentflow.AgentReview
	if request.SourceGap == nil {
		if request.SourceEvaluation == nil {
			return EvidenceRequest{}, fault.Conflict("原待补充检查的编号不完整")
		}
		var ok bool
		source, ok = evidenceEvaluation(sourceState, item.ID, request.SourceRunID, request.SourceAttemptID, request.SourceEvaluation.ID)
		if input.EvaluationID == "" || !ok || !evidenceMissingEvaluation(source) {
			return EvidenceRequest{}, fault.Conflict("原始缺失检查不一致")
		}
	} else {
		if input.GapID == "" {
			return EvidenceRequest{}, fault.Conflict("核验必须使用同一智能审查缺口")
		}
		sourceReview, err = evidenceAgentReview(ctx, tx, item, request.SourceRunID, request.SourceAttemptID, *sourceAttempt.InputHash)
		if err != nil {
			return EvidenceRequest{}, err
		}
		observed, ok := evidenceGap(sourceReview, request.SourceGap.GapID)
		if !ok || !evidenceMissingGap(observed) || !sameEvidenceGap(*request.SourceGap, observed) {
			return EvidenceRequest{}, fault.Conflict("原始智能审查缺口不一致")
		}
	}
	laterState, laterAttempt, laterInput, err := s.evidenceAttempt(ctx, tx, item, input.RunID, input.AttemptID)
	if err != nil {
		return EvidenceRequest{}, err
	}
	var laterRunSequence int64
	err = tx.QueryRow(ctx, `SELECT seq FROM review_runs WHERE tenant_id=$1 AND org_id=$2 AND case_id=$3 AND id=$4`,
		item.TenantID, item.OwnerOrgID, item.ID, input.RunID).Scan(&laterRunSequence)
	if err != nil {
		return EvidenceRequest{}, err
	}
	if laterRunSequence < receipt.ReviewWatermarkRunSequence || laterRunSequence == receipt.ReviewWatermarkRunSequence &&
		laterAttempt.Ordinal <= receipt.ReviewWatermarkAttemptOrdinal {
		return EvidenceRequest{}, fault.Conflict("复核执行必须在材料提交后受理")
	}
	before, after := sourceState.snapshotOf(request.SourceRunID), laterState.snapshotOf(input.RunID)
	if before.RuleSetHash != after.RuleSetHash || before.PlaybookHash != after.PlaybookHash || before.ComparatorRef != after.ComparatorRef ||
		!sameRunRulePackIdentity(before, after) || sourceAttempt.RulePackCompilerRef != laterAttempt.RulePackCompilerRef {
		return EvidenceRequest{}, fault.Conflict("复核使用的检查规则与原审查无法比较")
	}
	var evaluation ConstraintEval
	var observedGap agentflow.GapReport
	var laterReview agentflow.AgentReview
	if request.SourceGap == nil {
		var ok bool
		evaluation, ok = matchingEvidenceEvaluation(laterState, source, item.ID, input.RunID, input.AttemptID, input.EvaluationID)
		if !ok {
			return EvidenceRequest{}, fault.Conflict("复核没有找到唯一匹配的检查结果")
		}
		if (request.VerificationCondition != "compatible" && request.VerificationCondition != "conflict") || evaluation.Relation != request.VerificationCondition {
			return EvidenceRequest{}, fault.Conflict("复核检查未达到请求的核验条件")
		}
	} else {
		if !samePlannerConfiguration(before, after) {
			return EvidenceRequest{}, fault.Conflict("复核的智能审查配置与原审查无法比较")
		}
		laterReview, err = evidenceAgentReview(ctx, tx, item, input.RunID, input.AttemptID, *laterAttempt.InputHash)
		if err != nil {
			return EvidenceRequest{}, err
		}
		if sourceReview.Planner.RuntimeVersion != laterReview.Planner.RuntimeVersion ||
			sourceReview.Planner.ToolCatalogVersion != laterReview.Planner.ToolCatalogVersion ||
			sourceReview.Planner.SchemaVersion != laterReview.Planner.SchemaVersion {
			return EvidenceRequest{}, fault.Conflict("复核的智能审查项目与原审查无法比较")
		}
		var ok bool
		observedGap, ok = evidenceGap(laterReview, input.GapID)
		if !ok || !sameEvidenceGap(*request.SourceGap, observedGap) ||
			request.VerificationCondition != "resolved" || !evidenceResolvedGap(laterReview, observedGap) {
			return EvidenceRequest{}, fault.Conflict("复核没有找到唯一匹配的待补充检查")
		}
	}
	evidence := append([]ExperienceEvidenceRef(nil), input.Evidence...)
	for i := range evidence {
		ref := &evidence[i]
		if ref.NormalizedDigest == "" {
			for _, document := range laterInput.Documents {
				if document.Document.ID == ref.DocumentID && document.ParsedDocumentID == ref.ParsedDocumentID && document.NormalizedHash != nil {
					ref.NormalizedDigest = *document.NormalizedHash
				}
			}
			if ref.NormalizedDigest == "" {
				return EvidenceRequest{}, fault.Invalid("核验证据不属于复核时保存的解析结果")
			}
		}
		if err := verifyFeedbackEvidence(ctx, tx, item, input.RunID, input.AttemptID, laterInput.Documents, *ref); err != nil {
			return EvidenceRequest{}, err
		}
	}
	matchedReceipt := false
	if request.SourceGap == nil {
		matchedReceipt, err = observedEvaluationReceipt(ctx, tx, item, laterState, laterInput, request, receipt, evaluation, evidence)
		if err != nil {
			return EvidenceRequest{}, err
		}
	} else {
		matchedReceipt = observedGapReceipt(request, receipt, laterInput, observedGap, laterReview, evidence)
	}
	if !matchedReceipt {
		return EvidenceRequest{}, fault.Conflict("复核检查没有使用本次提交且能在原文中找到的材料或答复")
	}
	now := time.Now().UTC()
	request.Status, request.Version, request.UpdatedAt = "verified", request.Version+1, now
	request.Verification = &EvidenceRequestVerification{RunID: input.RunID, AttemptID: input.AttemptID, EvaluationID: evaluation.ID,
		Relation: evaluation.Relation, GapID: observedGap.GapID, GapStatus: observedGap.Status,
		InputHash: *laterAttempt.InputHash, OutputHash: *laterAttempt.OutputHash,
		ReceiptID: receipt.ID, Evidence: evidence, Reason: input.Reason,
		VerifiedBy: current.ID, VerifiedAt: now}
	if err := updateEvidenceRequest(ctx, tx, item, input.ExpectedVersion, request); err != nil {
		return EvidenceRequest{}, err
	}
	if err := insertEvidenceEvent(ctx, tx, item, current.ID, "verified", input.IdempotencyKey, hash, request, evidenceEventDetail{}); err != nil {
		return EvidenceRequest{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return EvidenceRequest{}, err
	}
	return request, nil
}

// ListEvidenceRequestHistory includes the original request and every receipt or
// human verification snapshot; no subsequent review mutates prior history.
func (s *Store) ListEvidenceRequestHistory(ctx context.Context, user accounts.User, caseID, requestID string) ([]EvidenceRequestEvent, error) {
	ctx = commandContext(ctx, user)
	if !experienceIdentity(requestID) {
		return nil, fault.NotFound("没有找到对应补充材料请求")
	}
	tx, _, item, err := s.beginExperienceCase(ctx, user, caseID, access.Read)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.Background())
	if _, err := evidenceRequestByID(ctx, tx, item, requestID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT version,event_type,actor_id,record_json,detail_json,occurred_at FROM evidence_request_events
		WHERE tenant_id=$1 AND org_id=$2 AND case_id=$3 AND request_id=$4 ORDER BY version`, item.TenantID, item.OwnerOrgID, item.ID, requestID)
	if err != nil {
		return nil, err
	}
	out := []EvidenceRequestEvent{}
	for rows.Next() {
		var event EvidenceRequestEvent
		var version int
		var raw, detail []byte
		if err := rows.Scan(&version, &event.Type, &event.ActorID, &raw, &detail, &event.OccurredAt); err != nil {
			rows.Close()
			return nil, err
		}
		if err := json.Unmarshal(raw, &event.Request); err != nil {
			rows.Close()
			return nil, err
		}
		var data evidenceEventDetail
		if err := json.Unmarshal(detail, &data); err != nil {
			rows.Close()
			return nil, err
		}
		if event.Request.ID != requestID || event.Request.CaseID != item.ID || event.Request.Version != version {
			rows.Close()
			return nil, fmt.Errorf("evidence request history revision %d has inconsistent identity", version)
		}
		event.Receipt = data.Receipt
		out = append(out, event)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return out, nil
}
