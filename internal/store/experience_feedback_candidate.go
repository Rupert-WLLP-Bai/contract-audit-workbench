// File metadata (manifest mirror):
// Purpose: Independently leased experience distill candidates: immutable job input and policy context types, readiness checks for approval, strict JSON decoding, candidate version persistence, ancestry authorization and acceptance/retrieval.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/docversion"
	"contractaudit/internal/fault"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ExperienceDistillInput is the immutable, server-created input of an
// independently leased experience_distill job. A revision names the exact
// previous version; an empty base creates the candidate's first version.
type ExperienceDistillInput struct {
	SchemaVersion        string                         `json:"schema_version"`
	TenantID             string                         `json:"tenant_id"`
	OrgID                string                         `json:"org_id"`
	CaseID               string                         `json:"case_id"`
	FeedbackID           string                         `json:"feedback_id"`
	DecisionID           string                         `json:"decision_id"`
	ApplicantID          string                         `json:"applicant_id"`
	CandidateID          string                         `json:"candidate_id"`
	BaseVersionID        string                         `json:"base_version_id"`
	ModelConfigurationID string                         `json:"model_configuration_id"`
	TemplateRef          string                         `json:"template_ref"`
	PolicyContext        ExperienceDistillPolicyContext `json:"policy_context"`
}

// ExperienceDistillPolicyContext contains only policies that were mandatory in
// the feedback's immutable review attempt. It is part of the job input hash.
type ExperienceDistillPolicyContext struct {
	RunID                   string                    `json:"run_id"`
	AttemptID               string                    `json:"attempt_id"`
	ReviewInputSHA256       string                    `json:"review_input_sha256"`
	KnowledgeSnapshotSHA256 string                    `json:"knowledge_snapshot_sha256"`
	RequiredPolicies        []ExperienceDistillPolicy `json:"required_policies"`
}

type ExperienceDistillPolicy struct {
	Ref        ExperiencePolicyRef `json:"ref"`
	Summary    string              `json:"summary"`
	ValidFrom  string              `json:"valid_from"`
	ValidUntil string              `json:"valid_until"`
}

type ExperiencePolicyRef struct {
	KnowledgeID   string `json:"knowledge_id"`
	VersionID     string `json:"version_id"`
	ContentSHA256 string `json:"content_sha256"`
}

// ExperienceCandidateContent is the result JSON. It describes a checking
// method, never a finding disposition or an approval. Empty fields are kept in
// the draft so a failed or incomplete extraction cannot look approved.
type ExperienceCandidateContent struct {
	SchemaVersion   string                `json:"schema_version"`
	Applicability   []string              `json:"applicability"`
	Exclusions      []string              `json:"exclusions"`
	CheckAction     string                `json:"check_action"`
	MinimumEvidence []string              `json:"minimum_evidence"`
	Counterexamples []string              `json:"counterexamples"`
	ValidFrom       string                `json:"valid_from"`
	ValidUntil      string                `json:"valid_until"`
	PolicyRefs      []ExperiencePolicyRef `json:"policy_refs"`
	ReviewDiff      string                `json:"review_diff"`
}

// ExperienceCandidate is one immutable draft revision and its actual job and
// model-result provenance. No candidate is adopted by saving this record.
type ExperienceCandidate struct {
	TenantID      string                     `json:"tenant_id"`
	OrgID         string                     `json:"org_id"`
	CaseID        string                     `json:"case_id"`
	FeedbackID    string                     `json:"feedback_id"`
	CandidateID   string                     `json:"candidate_id"`
	VersionID     string                     `json:"version_id"`
	BaseVersionID string                     `json:"base_version_id,omitempty"`
	ContentSHA256 string                     `json:"content_sha256"`
	JobID         string                     `json:"job_id"`
	Generation    int64                      `json:"generation"`
	InputSHA256   string                     `json:"input_sha256"`
	ResultSHA256  string                     `json:"result_sha256"`
	ModelRef      string                     `json:"model_ref"`
	TemplateRef   string                     `json:"template_ref"`
	Content       ExperienceCandidateContent `json:"content"`
	CreatedAt     time.Time                  `json:"created_at"`
}

// ApprovalReady is a necessary completeness check, not an authorization or
// publication decision. Governance must call it on the exact stored revision
// inside the approval transaction, then separately check policy authority,
// review/redaction, source-case access, content hash and expected revision.
func (candidate ExperienceCandidate) ApprovalReady(now time.Time) error {
	if now.IsZero() || !experienceIdentity(candidate.TenantID) || !experienceIdentity(candidate.OrgID) ||
		!experienceIdentity(candidate.CaseID) || !experienceIdentity(candidate.FeedbackID) ||
		!experienceIdentity(candidate.CandidateID) || !experienceIdentity(candidate.JobID) ||
		!experienceIdentity(candidate.ModelRef) || !experienceIdentity(candidate.TemplateRef) || candidate.Generation <= 0 ||
		candidate.ContentSHA256 != candidate.ResultSHA256 {
		return fault.Invalid("经验候选缺少完整的来源编号或提炼任务编号")
	}
	for _, digest := range []string{candidate.VersionID, candidate.ContentSHA256, candidate.InputSHA256, candidate.ResultSHA256} {
		if _, err := docversion.ParseDigest(digest); err != nil {
			return fault.Invalid("经验候选来源摘要无效")
		}
	}
	content := candidate.Content
	if content.SchemaVersion != "experience-candidate/v1" ||
		!nonemptyExperienceList(content.Applicability) || !nonemptyExperienceList(content.Exclusions) ||
		!nonemptyExperienceList(content.MinimumEvidence) || !nonemptyExperienceList(content.Counterexamples) ||
		strings.TrimSpace(content.CheckAction) == "" || len(content.PolicyRefs) == 0 ||
		(candidate.BaseVersionID != "" && strings.TrimSpace(content.ReviewDiff) == "") {
		return fault.Invalid("经验候选缺少批准所需的检查边界、证据、反例或差异")
	}
	from, errFrom := time.Parse(time.RFC3339Nano, content.ValidFrom)
	until, errUntil := time.Parse(time.RFC3339Nano, content.ValidUntil)
	if errFrom != nil || errUntil != nil || !until.After(from) || !until.After(now) {
		return fault.Invalid("经验候选缺少有效的起止时间")
	}
	for _, ref := range content.PolicyRefs {
		if !experienceIdentity(ref.KnowledgeID) {
			return fault.Invalid("经验候选缺少精确政策版本")
		}
		if _, err := docversion.ParseDigest(ref.VersionID); err != nil {
			return fault.Invalid("经验候选引用的制度版本编号无效")
		}
		if _, err := docversion.ParseDigest(ref.ContentSHA256); err != nil {
			return fault.Invalid("经验候选政策摘要无效")
		}
	}
	return nil
}

func nonemptyExperienceList(values []string) bool {
	if len(values) == 0 {
		return false
	}
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			return false
		}
	}
	return true
}

func decodeExperienceJSON(raw []byte, target any) error {
	if len(raw) == 0 || len(raw) > 65536 || !utf8.Valid(raw) {
		return errors.New("experience JSON size or encoding is invalid")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return errors.New("experience JSON has trailing content")
	}
	return nil
}

const candidateSelectColumns = `tenant_id,org_id,case_id,feedback_id,candidate_id,version_id,base_version_id,
 content_sha256,job_id,generation,input_sha256,result_sha256,model_ref,template_ref,content_bytes,created_at`

func scanExperienceCandidate(row pgx.Row) (ExperienceCandidate, error) {
	var candidate ExperienceCandidate
	var base *string
	var raw []byte
	if err := row.Scan(&candidate.TenantID, &candidate.OrgID, &candidate.CaseID, &candidate.FeedbackID,
		&candidate.CandidateID, &candidate.VersionID, &base, &candidate.ContentSHA256, &candidate.JobID,
		&candidate.Generation, &candidate.InputSHA256, &candidate.ResultSHA256, &candidate.ModelRef,
		&candidate.TemplateRef, &raw, &candidate.CreatedAt); err != nil {
		return ExperienceCandidate{}, err
	}
	if base != nil {
		candidate.BaseVersionID = *base
	}
	if candidate.ContentSHA256 != candidate.ResultSHA256 || sha256Bytes(raw) != candidate.ContentSHA256 {
		return ExperienceCandidate{}, errors.New("stored experience candidate content identity is invalid")
	}
	if err := decodeExperienceJSON(raw, &candidate.Content); err != nil || candidate.Content.SchemaVersion != "experience-candidate/v1" {
		return ExperienceCandidate{}, errors.New("stored experience candidate content is invalid")
	}
	return candidate, nil
}

// authorizeExperienceAncestors protects drafts derived from an older case. An
// immutable revision may contain source-sensitive details from every ancestor,
// so access to just the newest source case is not sufficient.
func authorizeExperienceAncestors(ctx context.Context, tx pgx.Tx, current accounts.User, item Case, candidateID, baseVersionID string) error {
	return authorizeExperienceAncestorsWithCaseLocks(ctx, tx, current, item, candidateID, baseVersionID, true)
}

func authorizeExperienceAncestorsWithCaseLocks(ctx context.Context, tx pgx.Tx, current accounts.User, item Case, candidateID, baseVersionID string, lockCases bool) error {
	if baseVersionID == "" {
		return nil
	}
	rows, err := tx.Query(ctx, `WITH RECURSIVE ancestors AS (
		SELECT candidate_id,version_id,base_version_id,case_id FROM experience_candidate_versions
		WHERE tenant_id=$1 AND candidate_id=$2 AND version_id=$3
		UNION ALL
		SELECT v.candidate_id,v.version_id,v.base_version_id,v.case_id FROM experience_candidate_versions v
		JOIN ancestors a ON v.tenant_id=$1 AND v.candidate_id=a.candidate_id AND v.version_id=a.base_version_id
	) SELECT DISTINCT case_id FROM ancestors`, item.TenantID, candidateID, baseVersionID)
	if err != nil {
		return err
	}
	var cases []string
	for rows.Next() {
		var caseID string
		if err := rows.Scan(&caseID); err != nil {
			rows.Close()
			return err
		}
		cases = append(cases, caseID)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if len(cases) == 0 {
		return fault.Conflict("经验候选的前一版本不存在")
	}
	for _, caseID := range cases {
		if caseID == item.ID {
			continue
		}
		if lockCases {
			// The current case is already locked. A nonblocking second lock avoids
			// a cross-case deadlock when two candidates have opposite ancestry.
			var acquired bool
			if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended(current_schema() || ':case:' || $1,0))`, caseID).Scan(&acquired); err != nil {
				return err
			}
			if !acquired {
				problem := fault.New(503, "case_busy", "关联案件正被修改，请重试")
				problem.Retryable = true
				return problem
			}
		}
		var ancestor Case
		var members string
		err := tx.QueryRow(ctx, `SELECT id,tenant_id,org_id,owner_id,member_ids FROM cases WHERE tenant_id=$1 AND id=$2`, item.TenantID, caseID).
			Scan(&ancestor.ID, &ancestor.TenantID, &ancestor.OwnerOrgID, &ancestor.OwnerID, &members)
		if errors.Is(err, pgx.ErrNoRows) {
			return fault.NotFound("没有找到对应记录")
		}
		if err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(members), &ancestor.MemberIDs); err != nil {
			return err
		}
		if !authorizeCase(ancestor, current, access.Read) {
			return fault.NotFound("没有找到对应记录")
		}
	}
	return nil
}

// AcceptExperienceCandidate loads its bytes from the Execution-owned result
// under the real job/generation lease. The caller supplies only the exact
// delivery identity; it cannot submit model content or claim a lease.
func (s *Store) AcceptExperienceCandidate(ctx context.Context, user accounts.User, caseID, feedbackID, jobID string, generation int64, inputSHA256, resultSHA256 string) (ExperienceCandidate, error) {
	ctx = commandContext(ctx, user)
	if s.ReadOnly() {
		return ExperienceCandidate{}, fault.New(503, "read_only", "只读模式下不能接纳经验候选")
	}
	if s.serviceOwner != "" && s.serviceOwner != "core" {
		return ExperienceCandidate{}, fault.Forbidden("当前服务不能接纳经验候选")
	}
	if !experienceIdentity(feedbackID) || !experienceIdentity(jobID) || generation <= 0 {
		return ExperienceCandidate{}, fault.Invalid("经验提炼结果的编号不完整")
	}
	if _, err := docversion.ParseDigest(inputSHA256); err != nil {
		return ExperienceCandidate{}, fault.Invalid("提炼输入摘要无效")
	}
	if _, err := docversion.ParseDigest(resultSHA256); err != nil {
		return ExperienceCandidate{}, fault.Invalid("提炼结果摘要无效")
	}
	tx, current, item, err := s.beginExperienceCase(ctx, user, caseID, access.Read)
	if err != nil {
		return ExperienceCandidate{}, err
	}
	defer tx.Rollback(context.Background())
	feedback, _, err := scanExperienceFeedback(tx.QueryRow(ctx, `SELECT `+feedbackSelectColumns+` FROM experience_feedback
		WHERE tenant_id=$1 AND org_id=$2 AND case_id=$3 AND feedback_id=$4`, item.TenantID, item.OwnerOrgID, item.ID, feedbackID))
	if errors.Is(err, pgx.ErrNoRows) {
		return ExperienceCandidate{}, fault.NotFound("没有找到对应记录")
	}
	if err != nil {
		return ExperienceCandidate{}, err
	}
	if feedback.ApplicantID != current.ID {
		return ExperienceCandidate{}, fault.NotFound("没有找到对应记录")
	}
	// Replaying an accepted delivery must not require the job still to be live.
	stored, err := scanExperienceCandidate(tx.QueryRow(ctx, `SELECT `+candidateSelectColumns+` FROM experience_candidate_versions
		WHERE tenant_id=$1 AND job_id=$2 AND generation=$3`, item.TenantID, jobID, generation))
	if err == nil {
		if stored.OrgID != item.OwnerOrgID || stored.CaseID != item.ID || stored.FeedbackID != feedbackID ||
			stored.InputSHA256 != inputSHA256 || stored.ResultSHA256 != resultSHA256 {
			return ExperienceCandidate{}, fault.Conflict("提炼结果已用于不同的候选")
		}
		if err := authorizeExperienceAncestors(ctx, tx, current, item, stored.CandidateID, stored.BaseVersionID); err != nil {
			return ExperienceCandidate{}, err
		}
		if !authorizeCase(item, current, access.Read) {
			return ExperienceCandidate{}, fault.NotFound("没有找到对应记录")
		}
		if err := tx.Commit(ctx); err != nil {
			return ExperienceCandidate{}, err
		}
		return stored, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return ExperienceCandidate{}, err
	}
	if !authorizeCase(item, current, access.Review) {
		return ExperienceCandidate{}, fault.Forbidden("当前授权不能接纳提炼结果")
	}
	var tenantID, orgID, sourceCase, applicantID, sourceFeedback, storedInputSHA, storedResultSHA, modelRef, templateRef string
	var inputBytes, resultBytes []byte
	err = tx.QueryRow(ctx, `SELECT tenant_id,org_id,case_id,actor_id,feedback_id,input_sha256,input_bytes,
		result_sha256,result_bytes,model_ref,template_ref FROM experience_distill_lock_result($1,$2,$3,$4)`,
		jobID, generation, inputSHA256, resultSHA256).
		Scan(&tenantID, &orgID, &sourceCase, &applicantID, &sourceFeedback, &storedInputSHA, &inputBytes,
			&storedResultSHA, &resultBytes, &modelRef, &templateRef)
	if errors.Is(err, pgx.ErrNoRows) {
		return ExperienceCandidate{}, fault.Conflict("提炼结果的任务或租约已失效")
	}
	if err != nil {
		return ExperienceCandidate{}, err
	}
	if tenantID != item.TenantID || orgID != item.OwnerOrgID || sourceCase != item.ID || applicantID != current.ID ||
		sourceFeedback != feedback.FeedbackID || storedInputSHA != inputSHA256 || storedResultSHA != resultSHA256 ||
		sha256Bytes(inputBytes) != inputSHA256 || sha256Bytes(resultBytes) != resultSHA256 ||
		!experienceIdentity(modelRef) || !experienceIdentity(templateRef) {
		return ExperienceCandidate{}, fault.Conflict("提炼结果与任务来源不一致")
	}
	var input ExperienceDistillInput
	var content ExperienceCandidateContent
	if err := decodeExperienceJSON(inputBytes, &input); err != nil || input.SchemaVersion != "experience-distill-input/v1" ||
		input.TenantID != tenantID || input.OrgID != orgID || input.CaseID != sourceCase || input.FeedbackID != feedbackID ||
		input.DecisionID != feedback.DecisionID || input.ApplicantID != applicantID || !experienceIdentity(input.CandidateID) ||
		!experienceIdentity(input.ModelConfigurationID) || !experienceIdentity(input.TemplateRef) || input.TemplateRef != templateRef {
		return ExperienceCandidate{}, fault.Conflict("提炼任务输入与反馈来源不一致")
	}
	if input.BaseVersionID != "" {
		if _, err := docversion.ParseDigest(input.BaseVersionID); err != nil {
			return ExperienceCandidate{}, fault.Conflict("经验候选的前一版本无效")
		}
		if err := authorizeExperienceAncestors(ctx, tx, current, item, input.CandidateID, input.BaseVersionID); err != nil {
			return ExperienceCandidate{}, err
		}
	}
	if err := validateExperiencePolicyContext(ctx, tx, item, feedback, input); err != nil {
		return ExperienceCandidate{}, err
	}
	if err := decodeExperienceJSON(resultBytes, &content); err != nil || content.SchemaVersion != "experience-candidate/v1" {
		return ExperienceCandidate{}, fault.Conflict("提炼结果不是可读取的经验候选")
	}
	if err := validateExperiencePolicyRefs(content, input.PolicyContext); err != nil {
		return ExperienceCandidate{}, err
	}
	versionBytes, err := json.Marshal([]any{"experience-candidate-version/v1", tenantID, input.CandidateID, jobID, generation, resultSHA256})
	if err != nil {
		return ExperienceCandidate{}, err
	}
	versionID := sha256Bytes(versionBytes)
	var base any
	if input.BaseVersionID != "" {
		base = input.BaseVersionID
	}
	stored, err = scanExperienceCandidate(tx.QueryRow(ctx, `INSERT INTO experience_candidate_versions
		(tenant_id,org_id,case_id,feedback_id,candidate_id,version_id,base_version_id,content_sha256,job_id,generation,input_sha256,result_sha256,model_ref,template_ref,content_bytes)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) RETURNING `+candidateSelectColumns,
		tenantID, orgID, sourceCase, feedbackID, input.CandidateID, versionID, base, resultSHA256,
		jobID, generation, inputSHA256, resultSHA256, modelRef, templateRef, resultBytes))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ExperienceCandidate{}, fault.Conflict("经验候选版本或提炼结果已被其他请求使用")
	}
	if err != nil {
		return ExperienceCandidate{}, fmt.Errorf("saving experience candidate: %w", err)
	}
	if !authorizeCase(item, current, access.Read) {
		return ExperienceCandidate{}, fault.NotFound("没有找到对应记录")
	}
	if !authorizeCase(item, current, access.Review) {
		return ExperienceCandidate{}, fault.Forbidden("当前授权不能接纳提炼结果")
	}
	if err := authorizeExperienceAncestors(ctx, tx, current, item, input.CandidateID, input.BaseVersionID); err != nil {
		return ExperienceCandidate{}, err
	}
	// The live result was locked before validation. It must still have a live
	// lease and a currently authorized applicant at the commit boundary.
	var live int
	err = tx.QueryRow(ctx, `SELECT 1 FROM experience_distill_lock_result($1,$2,$3,$4)`,
		jobID, generation, inputSHA256, resultSHA256).Scan(&live)
	if errors.Is(err, pgx.ErrNoRows) {
		return ExperienceCandidate{}, fault.Conflict("提炼结果的任务或租约已失效")
	}
	if err != nil {
		return ExperienceCandidate{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ExperienceCandidate{}, err
	}
	return stored, nil
}

// GetExperienceCandidate requires the exact version and current access to its
// source and all ancestor sources. Approval and publication are separate.
func (s *Store) GetExperienceCandidate(ctx context.Context, user accounts.User, caseID, candidateID, versionID string) (ExperienceCandidate, error) {
	ctx = commandContext(ctx, user)
	tx, current, item, err := s.beginExperienceCase(ctx, user, caseID, access.Read)
	if err != nil {
		return ExperienceCandidate{}, err
	}
	defer tx.Rollback(context.Background())
	candidate, err := scanExperienceCandidate(tx.QueryRow(ctx, `SELECT `+candidateSelectColumns+` FROM experience_candidate_versions
		WHERE tenant_id=$1 AND org_id=$2 AND case_id=$3 AND candidate_id=$4 AND version_id=$5`,
		item.TenantID, item.OwnerOrgID, item.ID, candidateID, versionID))
	if errors.Is(err, pgx.ErrNoRows) {
		return ExperienceCandidate{}, fault.NotFound("没有找到对应记录")
	}
	if err != nil {
		return ExperienceCandidate{}, err
	}
	if err := authorizeExperienceAncestors(ctx, tx, current, item, candidate.CandidateID, candidate.BaseVersionID); err != nil {
		return ExperienceCandidate{}, err
	}
	if !authorizeCase(item, current, access.Read) {
		return ExperienceCandidate{}, fault.NotFound("没有找到对应记录")
	}
	if err := tx.Commit(ctx); err != nil {
		return ExperienceCandidate{}, err
	}
	return candidate, nil
}
