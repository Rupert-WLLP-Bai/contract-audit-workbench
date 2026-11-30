// File metadata (manifest mirror):
// Purpose: Experience feedback submission and query: the append-only feedback record, its validation, source-case locking, idempotency and exact frozen-citation evidence verification.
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
	"reflect"
	"strings"
	"time"

	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/docversion"
	"contractaudit/internal/fault"

	"github.com/jackc/pgx/v5"
)

type ExperienceFeedbackInput struct {
	CaseID         string                  `json:"case_id"`
	RunID          string                  `json:"run_id"`
	AttemptID      string                  `json:"attempt_id"`
	FindingID      string                  `json:"finding_id"`
	DecisionID     string                  `json:"decision_id"`
	Reason         string                  `json:"reason"`
	EvidenceRefs   []ExperienceEvidenceRef `json:"evidence_refs"`
	IdempotencyKey string                  `json:"idempotency_key"`
}

type ExperienceFeedback struct {
	FeedbackID          string                  `json:"feedback_id"`
	TenantID            string                  `json:"tenant_id"`
	OrgID               string                  `json:"org_id"`
	CaseID              string                  `json:"case_id"`
	RunID               string                  `json:"run_id"`
	AttemptID           string                  `json:"attempt_id"`
	FindingID           string                  `json:"finding_id"`
	DecisionID          string                  `json:"decision_id"`
	DecisionAction      string                  `json:"decision_action"`
	DecisionDisposition string                  `json:"decision_disposition"`
	Reason              string                  `json:"reason"`
	EvidenceRefs        []ExperienceEvidenceRef `json:"evidence_refs"`
	ApplicantID         string                  `json:"applicant_id"`
	CreatedAt           time.Time               `json:"created_at"`
}

func experienceIdentity(value string) bool {
	return value != "" && value == strings.TrimSpace(value) && len(value) <= 256
}

func validateExperienceFeedbackInput(input *ExperienceFeedbackInput) error {
	if !experienceIdentity(input.CaseID) || !experienceIdentity(input.RunID) || !experienceIdentity(input.AttemptID) ||
		!experienceIdentity(input.FindingID) || !experienceIdentity(input.DecisionID) ||
		!experienceIdentity(input.IdempotencyKey) || len(input.IdempotencyKey) > 80 {
		return fault.Invalid("反馈缺少有效的来源编号或请求标识")
	}
	input.Reason = strings.TrimSpace(input.Reason)
	if runeCount(input.Reason) < 2 || runeCount(input.Reason) > 1000 || len(input.EvidenceRefs) == 0 || len(input.EvidenceRefs) > 32 {
		return fault.Invalid("反馈需要填写纠正理由，并选择本次审查使用的原文作为证据")
	}
	for _, ref := range input.EvidenceRefs {
		if !experienceIdentity(ref.DocumentID) || !experienceIdentity(ref.ParsedDocumentID) ||
			ref.Quote == "" || runeCount(ref.Quote) > 4096 || ref.Start < 0 || ref.End <= ref.Start {
			return fault.Invalid("反馈证据的原文位置不完整")
		}
		if ref.NormalizedDigest != "" {
			if _, err := docversion.ParseDigest(ref.NormalizedDigest); err != nil {
				return fault.Invalid("反馈证据的摘要无效")
			}
		}
	}
	return nil
}

// beginExperienceCase takes the same case lock as membership and review writers,
// then resolves the case and current grants inside the transaction.
func (s *Store) beginExperienceCase(ctx context.Context, user accounts.User, caseID string, action access.Action) (pgx.Tx, accounts.User, Case, error) {
	ctx = commandContext(ctx, user)
	if ctx == nil {
		return nil, accounts.User{}, Case{}, errors.New("feedback context is nil")
	}
	current, err := trustedUser(user)
	if err != nil {
		return nil, accounts.User{}, Case{}, err
	}
	if !experienceIdentity(caseID) {
		return nil, accounts.User{}, Case{}, fault.NotFound("没有找到对应记录")
	}
	tx, err := s.beginContextTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, accounts.User{}, Case{}, err
	}
	fail := func(err error) (pgx.Tx, accounts.User, Case, error) {
		_ = tx.Rollback(context.Background())
		return nil, accounts.User{}, Case{}, err
	}
	scope := userScope(current)
	scope.CaseID = caseID
	if err := setLocalScope(ctx, tx, scope); err != nil {
		return fail(err)
	}
	if err := scopedCaseLock(ctx, tx, caseID); err != nil {
		return fail(err)
	}
	var item Case
	var members string
	err = tx.QueryRow(ctx, `SELECT id,tenant_id,org_id,owner_id,member_ids,business_status,archived_at FROM cases WHERE tenant_id=$1 AND id=$2`,
		accounts.Tenant(current), caseID).Scan(&item.ID, &item.TenantID, &item.OwnerOrgID, &item.OwnerID, &members, &item.BusinessStatus, &item.ArchivedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return fail(fault.NotFound("没有找到对应记录"))
	}
	if err != nil {
		return fail(err)
	}
	if err := json.Unmarshal([]byte(members), &item.MemberIDs); err != nil {
		return fail(err)
	}
	if !authorizeCase(item, current, access.Read) {
		return fail(fault.NotFound("没有找到对应记录"))
	}
	if !authorizeCase(item, current, action) {
		return fail(fault.Forbidden("当前授权不能执行此案件操作"))
	}
	scope.OrgID = item.OwnerOrgID
	if err := setLocalScope(ctx, tx, scope); err != nil {
		return fail(err)
	}
	return tx, current, item, nil
}

func feedbackRequestHash(input ExperienceFeedbackInput) (string, error) {
	raw, err := json.Marshal(struct {
		Schema string                  `json:"schema"`
		Input  ExperienceFeedbackInput `json:"input"`
	}{Schema: "experience-feedback-request/v1", Input: input})
	if err != nil {
		return "", err
	}
	return sha256Bytes(raw), nil
}

func scanExperienceFeedback(row pgx.Row) (ExperienceFeedback, string, error) {
	var feedback ExperienceFeedback
	var refs []byte
	var requestHash string
	err := row.Scan(&feedback.FeedbackID, &feedback.TenantID, &feedback.OrgID, &feedback.CaseID,
		&feedback.RunID, &feedback.AttemptID, &feedback.FindingID, &feedback.DecisionID,
		&feedback.DecisionAction, &feedback.DecisionDisposition, &feedback.Reason, &refs,
		&feedback.ApplicantID, &feedback.CreatedAt, &requestHash)
	if err != nil {
		return ExperienceFeedback{}, "", err
	}
	if err := json.Unmarshal(refs, &feedback.EvidenceRefs); err != nil {
		return ExperienceFeedback{}, "", err
	}
	return feedback, requestHash, nil
}

const feedbackSelectColumns = `feedback_id,tenant_id,org_id,case_id,run_id,attempt_id,finding_id,decision_id,
 decision_action,decision_disposition,reason,evidence_refs,applicant_id,created_at,request_sha256`

// SubmitExperienceFeedback appends a suggestion while leaving the referenced
// human decision and the frozen review untouched. A repeated key returns the
// original receipt only for the same canonical request and current case grant.
func (s *Store) SubmitExperienceFeedback(ctx context.Context, user accounts.User, input ExperienceFeedbackInput) (ExperienceFeedback, error) {
	ctx = commandContext(ctx, user)
	if s.ReadOnly() {
		return ExperienceFeedback{}, fault.New(503, "read_only", "只读模式下不能提交反馈")
	}
	if s.serviceOwner != "" && s.serviceOwner != "core" {
		return ExperienceFeedback{}, fault.Forbidden("当前服务不能提交反馈")
	}
	if err := validateExperienceFeedbackInput(&input); err != nil {
		return ExperienceFeedback{}, err
	}
	input.EvidenceRefs = append([]ExperienceEvidenceRef(nil), input.EvidenceRefs...)
	requestHash, err := feedbackRequestHash(input)
	if err != nil {
		return ExperienceFeedback{}, err
	}
	tx, current, caseItem, err := s.beginExperienceCase(ctx, user, input.CaseID, access.Decide)
	if err != nil {
		return ExperienceFeedback{}, err
	}
	defer tx.Rollback(context.Background())
	stored, existingHash, err := scanExperienceFeedback(tx.QueryRow(ctx, `SELECT `+feedbackSelectColumns+` FROM experience_feedback
		WHERE tenant_id=$1 AND applicant_id=$2 AND idempotency_key=$3`, caseItem.TenantID, current.ID, input.IdempotencyKey))
	if err == nil {
		if stored.CaseID != caseItem.ID || existingHash != requestHash {
			return ExperienceFeedback{}, fault.Conflict("这个请求标识已用于另一条反馈")
		}
		if !authorizeCase(caseItem, current, access.Read) || !authorizeCase(caseItem, current, access.Decide) {
			return ExperienceFeedback{}, fault.NotFound("没有找到对应记录")
		}
		if err := tx.Commit(ctx); err != nil {
			return ExperienceFeedback{}, err
		}
		return stored, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return ExperienceFeedback{}, err
	}
	var action, disposition, frozenJSON string
	err = tx.QueryRow(ctx, `SELECT d.action,d.new_disposition,i.documents
		FROM review_runs r
		JOIN review_attempts a ON a.tenant_id=r.tenant_id AND a.org_id=r.org_id AND a.run_id=r.id
		JOIN review_attempt_inputs i ON i.tenant_id=a.tenant_id AND i.org_id=a.org_id AND i.run_id=r.id AND i.attempt_id=a.id AND i.input_hash=a.input_hash
		JOIN findings f ON f.tenant_id=r.tenant_id AND f.org_id=r.org_id AND f.case_id=r.case_id AND f.run_id=r.id AND f.attempt_id=a.id
		JOIN decisions d ON d.tenant_id=f.tenant_id AND d.org_id=f.org_id AND d.case_id=f.case_id AND d.run_id=f.run_id AND d.finding_id=f.id
		WHERE r.tenant_id=$1 AND r.org_id=$2 AND r.case_id=$3 AND r.id=$4 AND a.id=$5 AND f.id=$6 AND d.id=$7
		AND a.history_kind='frozen' AND a.input_hash IS NOT NULL AND a.input_hash<>''`,
		caseItem.TenantID, caseItem.OwnerOrgID, caseItem.ID, input.RunID, input.AttemptID, input.FindingID, input.DecisionID).
		Scan(&action, &disposition, &frozenJSON)
	if errors.Is(err, pgx.ErrNoRows) {
		return ExperienceFeedback{}, fault.NotFound("没有找到对应记录")
	}
	if err != nil {
		return ExperienceFeedback{}, err
	}
	if expected, ok := decisionActions[action]; !ok || expected != disposition {
		return ExperienceFeedback{}, fault.Conflict("来源审查判断的类型和状态不一致")
	}
	var frozen []FrozenDocument
	if err := json.Unmarshal([]byte(frozenJSON), &frozen); err != nil {
		return ExperienceFeedback{}, err
	}
	for i := range input.EvidenceRefs {
		ref := &input.EvidenceRefs[i]
		if ref.NormalizedDigest == "" {
			for _, source := range frozen {
				if source.Document.ID == ref.DocumentID && source.ParsedDocumentID == ref.ParsedDocumentID && source.NormalizedHash != nil {
					ref.NormalizedDigest = *source.NormalizedHash
					break
				}
			}
		}
		if err := verifyFeedbackEvidence(ctx, tx, caseItem, input.RunID, input.AttemptID, frozen, *ref); err != nil {
			return ExperienceFeedback{}, err
		}
	}
	id, err := newID("feedback_")
	if err != nil {
		return ExperienceFeedback{}, err
	}
	refs, err := json.Marshal(input.EvidenceRefs)
	if err != nil {
		return ExperienceFeedback{}, err
	}
	stored, _, err = scanExperienceFeedback(tx.QueryRow(ctx, `INSERT INTO experience_feedback
		(tenant_id,org_id,case_id,feedback_id,run_id,attempt_id,finding_id,decision_id,decision_action,decision_disposition,reason,evidence_refs,applicant_id,idempotency_key,request_sha256)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
		ON CONFLICT (tenant_id,applicant_id,idempotency_key) DO NOTHING RETURNING `+feedbackSelectColumns,
		caseItem.TenantID, caseItem.OwnerOrgID, caseItem.ID, id, input.RunID, input.AttemptID, input.FindingID, input.DecisionID,
		action, disposition, input.Reason, refs, current.ID, input.IdempotencyKey, requestHash))
	if errors.Is(err, pgx.ErrNoRows) {
		stored, existingHash, err = scanExperienceFeedback(tx.QueryRow(ctx, `SELECT `+feedbackSelectColumns+` FROM experience_feedback
			WHERE tenant_id=$1 AND applicant_id=$2 AND idempotency_key=$3`, caseItem.TenantID, current.ID, input.IdempotencyKey))
		if err == nil && (stored.CaseID != caseItem.ID || existingHash != requestHash) {
			return ExperienceFeedback{}, fault.Conflict("这个请求标识已用于另一条反馈")
		}
	}
	if err != nil {
		return ExperienceFeedback{}, err
	}
	if !authorizeCase(caseItem, current, access.Read) || !authorizeCase(caseItem, current, access.Decide) {
		return ExperienceFeedback{}, fault.NotFound("没有找到对应记录")
	}
	if err := tx.Commit(ctx); err != nil {
		return ExperienceFeedback{}, err
	}
	return stored, nil
}

// GetExperienceFeedback rechecks the requester's current authority over the
// source case; knowing a feedback ID or sharing its tenant is insufficient.
func (s *Store) GetExperienceFeedback(ctx context.Context, user accounts.User, caseID, feedbackID string) (ExperienceFeedback, error) {
	ctx = commandContext(ctx, user)
	tx, _, item, err := s.beginExperienceCase(ctx, user, caseID, access.Read)
	if err != nil {
		return ExperienceFeedback{}, err
	}
	defer tx.Rollback(context.Background())
	feedback, _, err := scanExperienceFeedback(tx.QueryRow(ctx, `SELECT `+feedbackSelectColumns+` FROM experience_feedback
		WHERE tenant_id=$1 AND org_id=$2 AND case_id=$3 AND feedback_id=$4`, item.TenantID, item.OwnerOrgID, item.ID, feedbackID))
	if errors.Is(err, pgx.ErrNoRows) {
		return ExperienceFeedback{}, fault.NotFound("没有找到对应记录")
	}
	if err != nil {
		return ExperienceFeedback{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ExperienceFeedback{}, err
	}
	return feedback, nil
}

func verifyFeedbackEvidence(ctx context.Context, tx pgx.Tx, item Case, runID, attemptID string, frozen []FrozenDocument, ref ExperienceEvidenceRef) error {
	invalid := func() error {
		return fault.Invalid("所选证据与本次审查使用的原文不匹配，或无法在原文中找到")
	}
	var source *FrozenDocument
	for i := range frozen {
		if frozen[i].Document.ID == ref.DocumentID {
			if source != nil {
				return invalid()
			}
			source = &frozen[i]
		}
	}
	if source == nil || !source.Ready || source.Document.TenantID != item.TenantID || source.Document.OrgID != item.OwnerOrgID ||
		source.Document.CaseID != item.ID || source.ParsedDocumentID != ref.ParsedDocumentID ||
		source.NormalizedHash == nil || *source.NormalizedHash != ref.NormalizedDigest {
		return invalid()
	}
	var payload, artifact, normalized, original, parserID, parserVersion, configHash, normalization, selectionArtifact, docDigest string
	var selectionOrder int64
	err := tx.QueryRow(ctx, `SELECT p.payload,p.artifact_digest,p.normalized_digest,s.original_digest,s.selection_order,
		s.parser_id,s.parser_version,s.config_hash,s.normalization_version,s.artifact_digest,d.digest
		FROM review_attempt_parse_selections s
		JOIN documents d ON d.tenant_id=s.tenant_id AND d.org_id=s.org_id AND d.id=s.document_id AND d.case_id=$3
		JOIN parsed_documents p ON p.tenant_id=s.tenant_id AND p.org_id=s.org_id AND p.id=s.parsed_document_id AND p.document_id=d.id
		WHERE s.tenant_id=$1 AND s.org_id=$2 AND s.run_id=$4 AND s.attempt_id=$5 AND s.document_id=$6 AND s.parsed_document_id=$7 AND p.status='ready' AND p.normalized_digest IS NOT NULL`,
		item.TenantID, item.OwnerOrgID, item.ID, runID, attemptID, ref.DocumentID, ref.ParsedDocumentID).
		Scan(&payload, &artifact, &normalized, &original, &selectionOrder, &parserID, &parserVersion, &configHash, &normalization, &selectionArtifact, &docDigest)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid()
	}
	if err != nil {
		return err
	}
	parsed, err := parsePayload(payload)
	if err != nil || verifyParsed(parsed, Document{ID: ref.DocumentID, Digest: docDigest}) != nil ||
		parsed.ID != ref.ParsedDocumentID || parsed.Status != "ready" || parsed.ArtifactDigest != artifact ||
		parsed.NormalizedDigest != normalized || normalized != ref.NormalizedDigest || original != docDigest ||
		parsed.SelectionOrder != selectionOrder || parsed.ParserID != parserID || parsed.ParserVersion != parserVersion ||
		parsed.ConfigHash != configHash || parsed.NormalizationVersion != normalization ||
		(selectionArtifact != "" && selectionArtifact != artifact) ||
		source.OriginalHash != docDigest || source.Document.Digest != docDigest || source.ParsedArtifactDigest != artifact ||
		source.SelectionOrder != selectionOrder || source.ParserID != parserID || source.ParserVersion != parserVersion ||
		source.ConfigHash != configHash || source.NormalizationVersion != normalization || source.ParsedStatus != parsed.Status ||
		source.ParsedCreatedAt != parsed.CreatedAt || source.IRDigest != parsed.IRDigest || source.Text != parsed.Text ||
		source.FromOCR != parsed.FromOCR || source.ParseError != parsed.ParseError || !reflect.DeepEqual(source.IR, parsed.IR) {
		return invalid()
	}
	text := []rune(parsed.Text)
	if ref.End > len(text) || string(text[ref.Start:ref.End]) != ref.Quote {
		return invalid()
	}
	return nil
}
