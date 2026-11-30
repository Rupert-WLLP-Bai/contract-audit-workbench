// File metadata (manifest mirror):
// Purpose: Persists the review lifecycle: start, retry and cancel commands, their admission checks, durable job acceptance, execution capacity reservation and operational metadata.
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
	"time"

	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
	"contractaudit/internal/platform/outbox"

	"github.com/jackc/pgx/v5"
)

// StartReview retains the existing ungoverned entry point. Governed cases must
// use StartReviewAt with the business instant being reviewed.
func (s *Store) StartReview(ctx context.Context, user accounts.User, caseID string) (string, error) {
	ctx = commandContext(ctx, user)
	return s.startReview(ctx, user, caseID, "", "", false)
}

// StartReviewAt accepts an explicit RFC3339 business instant, including a time
// zone. The caller supplies the time relevant to the contract; the store derives
// tenant, organization, actor and all knowledge identities from trusted state.
func (s *Store) StartReviewAt(ctx context.Context, user accounts.User, caseID, businessAt string) (string, error) {
	ctx = commandContext(ctx, user)
	return s.StartReviewAtWithEvidenceCutoff(ctx, user, caseID, businessAt, "")
}

// StartReviewAtWithEvidenceCutoff accepts an optional explicit evidence cutoff
// in addition to the business instant. The accepted snapshot records whether
// the cutoff was explicit or sampled by the server.
func (s *Store) StartReviewAtWithEvidenceCutoff(ctx context.Context, user accounts.User, caseID, businessAt, evidenceCutoffAt string) (string, error) {
	ctx = commandContext(ctx, user)
	if _, err := knowledgeTime(businessAt); err != nil {
		return "", err
	}
	cutoff, err := canonicalizeLegalCutoffInput(evidenceCutoffAt)
	if err != nil {
		return "", err
	}
	return s.startReview(ctx, user, caseID, businessAt, cutoff, false)
}

// StartReviewScope accepts an explicit review scope while keeping the legacy
// empty scope and business-time behavior for existing clients.
func (s *Store) StartReviewScope(ctx context.Context, user accounts.User, caseID, businessAt, evidenceCutoffAt, scope string) (string, error) {
	ctx = commandContext(ctx, user)
	if businessAt != "" {
		if _, err := knowledgeTime(businessAt); err != nil {
			return "", err
		}
	}
	cutoff, err := canonicalizeLegalCutoffInput(evidenceCutoffAt)
	if err != nil {
		return "", err
	}
	return s.startReview(ctx, user, caseID, businessAt, cutoff, false, scope)
}

func (s *Store) StartReviewAsyncScope(ctx context.Context, user accounts.User, caseID, businessAt, evidenceCutoffAt, scope string) (JobAcceptance, error) {
	ctx = commandContext(ctx, user)
	if businessAt != "" {
		if _, err := knowledgeTime(businessAt); err != nil {
			return JobAcceptance{}, err
		}
	}
	cutoff, err := canonicalizeLegalCutoffInput(evidenceCutoffAt)
	if err != nil {
		return JobAcceptance{}, err
	}
	return s.startReviewAsync(ctx, user, caseID, businessAt, cutoff, scope)
}

// ReviewReadmission identifies the exact user-cancelled preparation that the
// caller explicitly wants to replace with a new review. It is not a retry of
// frozen input; the regular admission checks still run for the new review.
type ReviewReadmission struct {
	RunID     string
	AttemptID string
}

type reviewReadmissionKey struct{}

// WithReviewReadmission binds a new start command to its cancelled predecessor.
// A distinct idempotency key is mandatory for this command.
func WithReviewReadmission(ctx context.Context, target ReviewReadmission) context.Context {
	return context.WithValue(ctx, reviewReadmissionKey{}, target)
}

func (s *Store) StartReviewAsync(ctx context.Context, user accounts.User, caseID string) (JobAcceptance, error) {
	ctx = commandContext(ctx, user)
	return s.startReviewAsync(ctx, user, caseID, "", "")
}

// StartReviewAsyncAt is the durable counterpart of StartReviewAt.
func (s *Store) StartReviewAsyncAt(ctx context.Context, user accounts.User, caseID, businessAt string) (JobAcceptance, error) {
	ctx = commandContext(ctx, user)
	return s.StartReviewAsyncAtWithEvidenceCutoff(ctx, user, caseID, businessAt, "")
}

func (s *Store) StartReviewAsyncAtWithEvidenceCutoff(ctx context.Context, user accounts.User, caseID, businessAt, evidenceCutoffAt string) (JobAcceptance, error) {
	ctx = commandContext(ctx, user)
	if _, err := knowledgeTime(businessAt); err != nil {
		return JobAcceptance{}, err
	}
	cutoff, err := canonicalizeLegalCutoffInput(evidenceCutoffAt)
	if err != nil {
		return JobAcceptance{}, err
	}
	return s.startReviewAsync(ctx, user, caseID, businessAt, cutoff)
}

func (s *Store) startReviewAsync(ctx context.Context, user accounts.User, caseID, businessAt, evidenceCutoffAt string, scope ...string) (JobAcceptance, error) {
	ctx = commandContext(ctx, user)
	runID, err := s.startReview(ctx, user, caseID, businessAt, evidenceCutoffAt, true, scope...)
	if err != nil {
		return JobAcceptance{}, err
	}
	if accepted, _, ok := ReviewIdempotentAcceptance(ctx); ok {
		return accepted, nil
	}
	return s.jobAcceptanceForRun(ctx, user, caseID, runID, "审查任务缺少执行记录", "审查任务没有保存到任务队列")
}

type reviewPlaybookContextKey struct{}

// WithReviewPlaybook carries the explicitly selected immutable reference.
func WithReviewPlaybook(ctx context.Context, ref KnowledgeRef) context.Context {
	return context.WithValue(ctx, reviewPlaybookContextKey{}, ref)
}

func (s *Store) startReview(ctx context.Context, user accounts.User, caseID, businessAt, evidenceCutoffAt string, durable bool, requestedScope ...string) (string, error) {
	ctx = commandContext(ctx, user)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	rawScope := ""
	if len(requestedScope) > 0 {
		rawScope = requestedScope[0]
	}
	scope, err := normalizeReviewScope(rawScope)
	if err != nil {
		return "", err
	}
	minimumMaterials := 2
	if scope == ReviewScopeSingleContract {
		minimumMaterials = 1
	}
	if evidenceCutoffAt != "" && businessAt == "" {
		return "", fault.Invalid("显式法律证据截止时间需要同时提供业务时间")
	}
	if s.ReadOnly() {
		return "", fault.New(503, "read_only", "只读模式下不能发起审查")
	}
	currentUser, err := trustedUser(user)
	if err != nil {
		return "", err
	}
	user = currentUser
	if !accounts.CanStart(user.Role) {
		return "", fault.Forbidden("当前角色不能发起审查")
	}
	seen, err := s.snapshotAs(user)
	if err != nil {
		return "", err
	}
	if _, err := s.writableCase(&seen, user, caseID, access.Review); err != nil {
		return "", err
	}
	playbook, adoptPlaybook := ctx.Value(reviewPlaybookContextKey{}).(KnowledgeRef)
	idempotency, _ := ctx.Value(reviewIdempotencyContextKey{}).(*reviewIdempotency)
	readmission, readmit := ctx.Value(reviewReadmissionKey{}).(ReviewReadmission)
	key, route, digest := "", "POST /api/cases/"+caseID+"/reviews", ""
	if idempotency != nil {
		key, err = optionalIdempotencyKey(idempotency.key)
		if err != nil {
			return "", err
		}
	}
	if readmit && (readmission.RunID == "" || readmission.AttemptID == "" || key == "") {
		return "", fault.Invalid("重新发起需要原审查、原执行记录和新的 Idempotency-Key")
	}
	if key != "" {
		request := []string{caseID, businessAt, evidenceCutoffAt, scope}
		if adoptPlaybook {
			request = append(request, "playbook", playbook.KnowledgeID, playbook.VersionID, playbook.ContentSHA256)
		}
		if readmit {
			request = append(request, readmission.RunID, readmission.AttemptID)
		}
		digest, err = canonicalHash(request)
		if err != nil {
			return "", err
		}
		if receipt, found, err := s.readWriteReceipt(ctx, user, executionWriteReceipts, route, key, digest, access.Review, caseID); err != nil {
			return "", err
		} else if found {
			accepted, err := decodeReviewWriteReceipt(receipt.Response)
			if err != nil {
				return "", err
			}
			idempotency.acceptance, idempotency.durable, idempotency.present = accepted.Acceptance, accepted.Durable, true
			return accepted.Acceptance.RunID, nil
		}
	}
	current := selectedMaterialDocuments(seen, caseID)
	readinessMaterials := make([]ReviewReadinessMaterial, 0, len(current))
	for _, doc := range current {
		readinessMaterials = append(readinessMaterials, ReviewReadinessMaterial{DocumentID: doc.ID, Role: doc.Role, Selected: true})
	}
	caseItem, _ := seen.caseByID(caseID)
	preflight := evaluateReviewReadiness(reviewReadinessInputs{Scope: scope, PrimaryDocumentID: currentPrimaryDraftID(seen, caseID), CanRead: true, CanStartRole: true, Writable: true,
		SelectionConfirmed: !materialSelectionPending(seen, caseID), MinimumMaterials: minimumMaterials, Materials: readinessMaterials,
		BusinessAtProvided: businessAt != "" || !isGovernedReviewCase(caseItem)})
	if err := reviewAdmissionError(preflight.Blockers); err != nil {
		return "", err
	}
	reviewDocumentIDs := documentIDs(current)
	if err := s.acquireParseLock(ctx); err != nil {
		return "", err
	}
	parseLocked := true
	defer func() {
		if parseLocked {
			s.releaseParseLock()
		}
	}()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	seen, err = s.snapshotAs(user)
	if err != nil {
		return "", err
	}
	current = selectedMaterialDocuments(seen, caseID)
	if !sameDocumentSet(documentIDs(current), reviewDocumentIDs) {
		return "", fault.Conflict("案件材料刚被更新，请重新发起审查")
	}
	models := s.currentModels()
	if err := validateReviewModelConfiguration(models); err != nil {
		return "", err
	}
	frozenDocs, selections, err := s.acceptanceParsePlan(ctx, seen, current, models)
	if err != nil {
		return "", err
	}
	if !parsedSelectionCurrent(seen, frozenDocs) {
		return "", fault.Conflict("所选的材料解析版本刚被更新，请重新发起审查")
	}
	seen, err = s.snapshotAs(user)
	if err != nil {
		return "", err
	}
	if !sameDocumentSet(documentIDs(selectedMaterialDocuments(seen, caseID)), reviewDocumentIDs) || !parsedSelectionCurrent(seen, frozenDocs) {
		return "", fault.Conflict("所选的材料解析版本刚被更新，请重新发起审查")
	}
	caseItem, ok := seen.caseByID(caseID)
	if !ok {
		return "", fault.NotFound("没有找到对应记录")
	}
	if err := businessWritable(caseItem); err != nil {
		return "", err
	}
	// GOV-03: the governed pack is selected inside the acceptance transaction, not
	// in a separate read, so the pack that is frozen is the pack the acceptance
	// write saw under its own locks. The planner configuration is frozen in the
	// same signature so a retry can never switch prompt or limits.
	factsChatModel, factsConfigurationID := "", ""
	if scope == ReviewScopeSingleContract && !isGovernedReviewCase(caseItem) && durable && models != nil {
		if factsModel, ok := models.(contractFactsModel); ok {
			factsConfigurationID = factsModel.ContractFactsConfigurationID()
			if factsConfigurationID != "" {
				factsChatModel = models.Name()
			}
		}
	}
	plannerConfiguration, err := s.plannerConfigurationForAcceptance(signatureModelConfigurationID(models), factsChatModel, factsConfigurationID)
	if err != nil {
		return "", err
	}
	var activePack *ActiveRulePack
	plannerPayload, payloadErr := json.Marshal(plannerConfiguration)
	if payloadErr != nil {
		return "", payloadErr
	}
	signature := applyReviewScope(currentSignatureWithRulePack(models, reviewDocumentIDs, frozenDocs, nil, telecomCompilerRefForCase(caseItem), plannerConfiguration.ConfigurationID, plannerPayload), scope)
	reserved := false
	jobID, outboxID := "", ""
	if durable {
		jobID, err = newID("job_")
		if err != nil {
			return "", err
		}
		outboxID, err = newID("out_")
		if err != nil {
			return "", err
		}
	}
	runID, err := newID("run_")
	if err != nil {
		return "", err
	}
	attemptID, err := newID("att_")
	if err != nil {
		return "", err
	}
	acceptedAt := stamp()
	attempt := Attempt{
		ID: attemptID, RunID: runID, Ordinal: 1, ActorID: user.ID, State: "accepted", AcceptedAt: acceptedAt,
		HistoryKind: "preparing",
	}
	var executionCase Case
	created := false
	// The same schema-then-case locked transaction resolves the case, active
	// pack and approved knowledge, and commits the resulting snapshot with the
	// run, attempt and durable job. Nothing is selected from a client identity.
	// The context planner must see the same immutable material identities the
	// worker will later freeze into AttemptInput; otherwise a retry could not
	// recompute the accepted context from the exact frozen materials.
	serviceObjectDocuments := serviceObjectFrozenMaterials(seen, frozenDocs)
	var acceptanceTx pgx.Tx
	var receipt writeReceipt
	var receiptFound bool
	var receiptResult reviewWriteReceipt
	hook := func(tx pgx.Tx) error {
		acceptanceTx = tx
		if key != "" {
			if err := lockWriteReceipt(ctx, tx, user, route, key); err != nil {
				return err
			}
			var err error
			receipt, receiptFound, err = loadWriteReceipt(ctx, tx, executionWriteReceipts, user, route, key)
			if err != nil || receiptFound {
				return err
			}
		}
		if err := validateReviewModelConfiguration(models); err != nil {
			return err
		}
		lockedCase, err := loadKnowledgeCase(ctx, tx, user, caseID)
		if err != nil {
			return err
		}
		var at time.Time
		if businessAt != "" {
			at, err = knowledgeTime(businessAt)
			if err != nil {
				return err
			}
		}
		// Service-object dependencies are authoritative for every case, not
		// only for cases that selected a governed pack. An ungoverned case that
		// already registered an object still freezes the exact version,
		// association and mapping pins, and it must name the business instant
		// itself instead of borrowing the server clock.
		if !isGovernedReviewCase(lockedCase) {
			if adoptPlaybook {
				return fault.Conflict("当前案件没有可用于手册的治理规则包")
			}
			signature = applyReviewScope(currentSignatureWithRulePack(models, reviewDocumentIDs, frozenDocs, nil, telecomCompilerRefForCase(lockedCase), plannerConfiguration.ConfigurationID, plannerPayload), scope)
			signature, err = withServiceObjectContextTx(ctx, tx, lockedCase, at, serviceObjectDocuments, signature)
			return err
		}
		if at.IsZero() {
			return fault.Invalid("必须提供带时区的业务时间")
		}
		cutoffNow := time.Now().UTC().Truncate(time.Microsecond)
		cutoffAt, cutoffMode, explicitCutoff := cutoffNow, "acceptance_time", ""
		if evidenceCutoffAt != "" {
			parsed, err := parseCanonicalLegalCutoff(evidenceCutoffAt)
			if err != nil {
				return fault.Invalid("显式法律证据截止时间必须是规范UTC微秒时间")
			}
			cutoffAt, err = time.Parse(time.RFC3339Nano, parsed)
			if err != nil || cutoffAt.After(cutoffNow) {
				return fault.Invalid("证据截止时间必须不晚于审查受理时间")
			}
			cutoffMode, explicitCutoff = "explicit", parsed
		}
		assessment, err := assessGovernedReviewTx(ctx, tx, user, lockedCase, at, cutoffAt, cutoffMode, explicitCutoff)
		if err != nil {
			return err
		}
		frozenMaterials := readinessMaterialsForFrozen(seen, frozenDocs)
		checks := reviewReadinessRuleChecks(assessment.Pack, assessment.Knowledge, frozenMaterials, lockedCase)
		readiness := evaluateReviewReadiness(reviewReadinessInputs{Scope: scope, PrimaryDocumentID: currentPrimaryDraftID(seen, caseID), CanRead: true, CanStartRole: true, Writable: true,
			SelectionConfirmed: true, BusinessAtProvided: true, MinimumMaterials: minimumMaterials, Materials: frozenMaterials, Checks: checks})
		if err := reviewAdmissionError(readiness.Blockers); err != nil {
			return err
		}
		activePack = assessment.Pack
		signature = applyReviewScope(currentSignatureWithRulePack(models, reviewDocumentIDs, frozenDocs, assessment.Pack, telecomCompilerRefForCase(lockedCase), plannerConfiguration.ConfigurationID, plannerPayload), scope)
		if adoptPlaybook {
			if assessment.Knowledge == nil {
				return fault.Conflict("采用审查手册需要保存相应的治理依据")
			}
			adopted, e := s.resolvePlaybookTx(ctx, tx, user, lockedCase, playbook, at)
			if e != nil {
				return e
			}
			assessment.Knowledge.AdoptedPlaybook = &adopted
			sealed, e := sealKnowledgeSnapshot(*assessment.Knowledge)
			if e != nil {
				return e
			}
			assessment.Knowledge = &sealed
		}
		if assessment.Knowledge != nil {
			signature.GovernedKnowledge = assessment.Knowledge
		}
		// P3 service-object identity and associations are authoritative SQL
		// state. Freeze them from this same case-locked acceptance transaction,
		// using only the material/parse versions already selected above.
		signature, err = withServiceObjectContextTx(ctx, tx, lockedCase, at, serviceObjectDocuments, signature)
		if err != nil {
			return err
		}
		return nil
	}
	saveReceipt := func(st *state, item Case) error {
		if key == "" {
			return nil
		}
		acceptedAttempt, ok := st.latestAttempt(runID)
		if !ok {
			return fault.Conflict("审查任务缺少执行记录")
		}
		accepted := JobAcceptance{RunID: runID, AttemptID: acceptedAttempt.ID}
		if durable {
			for _, job := range st.Jobs {
				if job.RunID == runID && job.AttemptID == acceptedAttempt.ID {
					accepted.JobID = job.ID
					break
				}
			}
			if accepted.JobID == "" {
				return fault.Conflict("审查任务没有保存到任务队列")
			}
		}
		receiptResult = reviewWriteReceipt{Acceptance: accepted, Durable: durable}
		return insertWriteReceipt(ctx, acceptanceTx, executionWriteReceipts, user, item, route, key, digest, receiptResult)
	}
	err = s.updateCaseAsWithContext(ctx, user, caseID, hook, func(st *state) error {
		user, err = trustedUser(user)
		if err != nil {
			return err
		}
		if !accounts.CanStart(user.Role) {
			return fault.Forbidden("当前角色不能发起审查")
		}
		currentCase, err := s.writableCase(st, user, caseID, access.Review)
		if err != nil {
			return err
		}
		if receiptFound {
			if err := checkWriteReceipt(receipt, *currentCase, digest); err != nil {
				return err
			}
			if err := validateWriteReceiptTarget(ctx, acceptanceTx, executionWriteReceipts, *currentCase, receipt); err != nil {
				return err
			}
			if err := s.validateReviewReceiptEpoch(ctx, acceptanceTx, *currentCase, receipt); err != nil {
				return err
			}
			receiptResult, err = decodeReviewWriteReceipt(receipt.Response)
			if err != nil {
				return err
			}
			runID = receiptResult.Acceptance.RunID
			return nil
		}
		executionCase = *currentCase
		epoch, err := s.admissionEpoch(ctx, acceptanceTx, currentCase.TenantID)
		if err != nil {
			return err
		}
		signature, err = withPartyContext(*st, caseID, signature)
		if err != nil {
			return err
		}
		configVersion, configDigest, err := s.acceptedTenantConfig(ctx, acceptanceTx, currentCase.TenantID)
		if err != nil {
			return err
		}
		signature.AdoptedTenantConfigVersionID, signature.AdoptedTenantConfigDigest = configVersion, configDigest
		signature.InputHashVersion = 1
		if configVersion != "" {
			signature.InputHashVersion = 2
		}
		if materialSelectionPending(*st, caseID) || !sameDocumentSet(documentIDs(selectedMaterialDocuments(*st, caseID)), reviewDocumentIDs) || !parsedSelectionCurrent(*st, frozenDocs) {
			return fault.Conflict("所选的材料解析版本刚被更新，请重新发起审查")
		}
		if scope == ReviewScopeSingleContract {
			selected := readinessMaterialsForFrozen(*st, frozenDocs)
			gate := evaluateReviewReadiness(reviewReadinessInputs{Scope: scope, PrimaryDocumentID: currentPrimaryDraftID(*st, caseID), CanRead: true, CanStartRole: true, Writable: true, SelectionConfirmed: true, BusinessAtProvided: true, MinimumMaterials: 1, Materials: selected})
			if err := reviewAdmissionError(gate.Blockers); err != nil {
				return err
			}
		}
		if readmit {
			previous, ok := st.latestRun(caseID)
			if !ok || previous.ID != readmission.RunID || previous.State != "cancelled" {
				return fault.Conflict("原审查已变化，请重新核对审查准备")
			}
			last, ok := st.latestAttempt(previous.ID)
			_, hasInput := st.attemptInput(readmission.AttemptID)
			if !ok || last.ID != readmission.AttemptID || last.State != "cancelled" ||
				last.HistoryKind != "preparing" || last.ErrorCode == nil || *last.ErrorCode != "cancelled_by_user" ||
				last.InputHash != nil || hasInput || last.TenantLiveEpoch == nil || *last.TenantLiveEpoch != *epoch {
				return fault.Conflict("原执行记录不是当前可重新发起的主动取消准备记录")
			}
		}
		if run, ok := st.latestRun(caseID); ok {
			previous := st.snapshotOf(run.ID)
			reusable := !readmit && sameRunSignature(previous, signature) && sameRunCompilerIdentity(previous, signature)
			if latest, ok := st.latestAttempt(run.ID); ok && attemptActive(latest.State) && (latest.TenantLiveEpoch == nil || *latest.TenantLiveEpoch != *epoch) {
				reusable = false
			}
			if reusable && durable {
				if err := acceptanceTx.QueryRow(ctx, `SELECT EXISTS (
					SELECT 1 FROM review_attempts a JOIN worker_jobs j ON j.attempt_id=a.id
					WHERE a.run_id=$1 AND j.run_id=$1 AND j.case_id=$2
				)`, run.ID, caseID).Scan(&reusable); err != nil {
					return err
				}
			}
			if reusable {
				if previous.GovernedKnowledge != nil {
					if err := RevalidateGovernedKnowledgeSnapshotTx(ctx, acceptanceTx, user, caseID, *previous.GovernedKnowledge); err != nil {
						return err
					}
					if isCloudServicesCase(*currentCase) {
						if _, err := validateCloudPolicyBindings(previous, *previous.GovernedKnowledge, currentCase.TenantID); err != nil {
							return fault.Conflict("云服务治理制度绑定无效：" + err.Error())
						}
					}
				}
				runID = run.ID
				return saveReceipt(st, *currentCase)
			}
		}
		if !durable {
			if !s.reserveExecution() {
				return &fault.Error{Status: 503, Code: "execution_capacity", Message: "审查执行容量已满，请稍后重试", Retryable: true}
			}
			reserved = true
		}
		now := acceptedAt
		st.Runs = append(st.Runs, Run{ID: runID, CaseID: caseID, State: "accepted", ModelRef: signature.ModelRef, CreatedAt: now, UpdatedAt: now})
		if err := sealSnapshot(st, runID, signature); err != nil {
			return err
		}
		attempt.TenantLiveEpoch = epoch
		// The accepted attempt carries the exact frozen pack bytes and planner
		// configuration, so the worker never resolves latest.
		attempt.ReviewScope = signature.ReviewScope
		attempt.RulePackSnapshot = append(json.RawMessage(nil), signature.RulePackSnapshot...)
		attempt.RulePackHash = signature.RulePackHash
		attempt.RulePackSnapshotDigest = signature.RulePackDigest
		attempt.RulePackCompilerRef = signature.RulePackCompilerRef
		attempt.RulePackID = signature.RulePackID
		attempt.RulePackVersion = signature.RulePackVersion
		attempt.PlannerConfigurationID = signature.PlannerConfigurationID
		attempt.PlannerConfiguration = append(json.RawMessage(nil), signature.PlannerConfiguration...)
		if activePack != nil {
			attempt.RulePackPointerRevision = activePack.PointerRevision
		}
		st.Attempts = append(st.Attempts, attempt)
		if durable {
			caseItem, ok := st.caseByID(caseID)
			if !ok {
				return fault.NotFound("没有找到对应记录")
			}
			acceptance := JobAcceptance{RunID: runID, AttemptID: attemptID, JobID: jobID}
			payload, err := json.Marshal(acceptance)
			if err != nil {
				return err
			}
			st.Jobs = append(st.Jobs, Job{ID: jobID, TenantID: caseItem.TenantID, OrgID: caseItem.OwnerOrgID, CaseID: caseID, RunID: runID, AttemptID: attemptID, ActorID: user.ID, PrincipalID: user.PrincipalID, MembershipID: user.MembershipID, IdentityCaptured: true, Kind: "review", State: "queued", TenantLiveEpoch: epoch, CreatedAt: acceptedAt, UpdatedAt: acceptedAt})
			st.Outbox = append(st.Outbox, outbox.Record{ID: outboxID, JobID: jobID, TenantID: caseItem.TenantID, OrgID: caseItem.OwnerOrgID, CaseID: caseID, EventType: "review.accepted", Payload: string(payload), State: "pending", CreatedAt: acceptedAt})
		}
		for _, selection := range selections {
			selection.AttemptID = attemptID
			selection.RunID = runID
			st.AttemptParseSelections = append(st.AttemptParseSelections, selection)
		}
		st.ExecutionEvents = append(st.ExecutionEvents, acceptedEvent(attempt))
		correlations := []string{caseID}
		if readmit {
			correlations = append(correlations, readmission.RunID, readmission.AttemptID)
		}
		if err := appendAudit(st, runID, user.ID, "review_started", correlations); err != nil {
			return err
		}
		appendRunEvent(st, runID, "accepted")
		activityID, err := newID("act_")
		if err != nil {
			return err
		}
		summary := "开始了一次审查"
		if _, ok := st.previousRun(Run{ID: runID, CaseID: caseID}); ok {
			summary = "开始了一次修改稿复审"
		}
		st.Activity = append(st.Activity, Activity{ID: activityID, CaseID: caseID, At: now, Summary: summary})
		if err := saveReceipt(st, *currentCase); err != nil {
			return err
		}
		created = true
		return nil
	})
	s.releaseParseLock()
	parseLocked = false
	if err == nil && key != "" {
		idempotency.acceptance, idempotency.durable, idempotency.present = receiptResult.Acceptance, receiptResult.Durable, true
	}
	if err != nil || !created {
		if reserved {
			s.releaseExecution()
		}
		return runID, err
	}
	if !durable {
		if err := s.launchAttempt(ctx, runID, attemptID, models, executionCase, user); err != nil {
			s.releaseExecution()
			return "", err
		}
	}
	return runID, nil
}

func (s *Store) Retry(ctx context.Context, user accounts.User, caseID, runID string) error {
	ctx = commandContext(ctx, user)
	return s.retry(ctx, user, caseID, runID, false)
}

func (s *Store) RetryAsync(ctx context.Context, user accounts.User, caseID, runID string) (JobAcceptance, error) {
	ctx = commandContext(ctx, user)
	if err := s.retry(ctx, user, caseID, runID, true); err != nil {
		return JobAcceptance{}, err
	}
	return s.jobAcceptanceForRun(ctx, user, caseID, runID, "重试任务缺少执行记录", "重试任务没有保存到任务队列")
}

func (s *Store) retry(ctx context.Context, user accounts.User, caseID, runID string, durable bool) error {
	ctx = commandContext(ctx, user)
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.ReadOnly() {
		return fault.New(503, "read_only", "只读模式下不能重试审查")
	}
	currentUser, err := trustedUser(user)
	if err != nil {
		return err
	}
	user = currentUser
	if !accounts.CanStart(user.Role) {
		return fault.Forbidden("当前角色不能重试审查")
	}
	seen, err := s.snapshotAs(user)
	if err != nil {
		return err
	}
	if _, err := s.visibleCase(&seen, user, caseID); err != nil {
		return err
	}
	run, ok := seen.latestRun(caseID)
	if !ok || run.ID != runID {
		return fault.NotFound("没有找到对应记录")
	}
	caseItem, ok := seen.caseByID(caseID)
	if !ok {
		return fault.NotFound("没有找到对应记录")
	}
	frozen := seen.snapshotOf(runID)
	if _, ok := seen.latestAttempt(runID); !ok {
		return fault.Conflict("较早的审查缺少当时保存的执行记录，无法安全重试")
	}
	// A duplicate request for an active run is an idempotent no-op. It must not
	// depend on AttemptInput, which the worker has not prepared yet; the locked
	// retry transaction re-checks the live attempt state before creating one.
	// One operation, one client: the retried attempt must keep the identity it
	// validated, even if the endpoint watcher applies a new revision meanwhile.
	models := s.currentModels()
	if err := validateReviewModelConfiguration(models); err != nil {
		return err
	}
	currentSignature := withFrozenGovernance(currentSignatureFor(frozen.DocumentIDs, nil, models, telecomCompilerRefForCase(caseItem)), frozen)
	currentSignature, err = withPartyContext(seen, caseID, currentSignature)
	if err != nil {
		return err
	}
	if frozen.PartyContextHash != currentSignature.PartyContextHash {
		return fault.Conflict("主体信息已变更，请发起新的审查。原审查记录会保留")
	}
	if !sameRunConfiguration(frozen, currentSignature) || !sameRunCompilerIdentity(frozen, currentSignature) {
		return fault.Conflict("规则或模型配置已变更，请发起新的审查。原审查记录会保留")
	}
	reserved := false
	jobID, outboxID := "", ""
	if durable {
		jobID, err = newID("job_")
		if err != nil {
			return err
		}
		outboxID, err = newID("out_")
		if err != nil {
			return err
		}
	}
	attemptID, err := newID("att_")
	if err != nil {
		return err
	}
	acceptedAt := stamp()
	created := false
	var executionCase Case
	var retryTx pgx.Tx
	err = s.updateCaseAsWithContext(ctx, user, caseID, func(tx pgx.Tx) error {
		if err := validateReviewModelConfiguration(models); err != nil {
			return err
		}
		// The locked callback below re-reads the live attempt state and then
		// validates the frozen object dependencies on this same transaction, so
		// an active duplicate and a real retry cannot race each other.
		retryTx = tx
		return nil
	}, func(st *state) error {
		currentCase, err := s.writableCase(st, user, caseID, access.Review)
		if err != nil {
			return err
		}
		executionCase = *currentCase
		latestRun, ok := st.latestRun(caseID)
		if !ok || latestRun.ID != runID {
			return fault.NotFound("没有找到对应记录")
		}
		currentSignature := withFrozenGovernance(currentSignatureFor(frozen.DocumentIDs, nil, models, telecomCompilerRefForCase(*currentCase)), frozen)
		currentSignature, err = withPartyContext(*st, caseID, currentSignature)
		if err != nil {
			return err
		}
		if !sameRunSignature(st.snapshotOf(runID), frozen) {
			return fault.Conflict("审查记录已变化，请重新发起审查")
		}
		if currentSignature.PartyContextHash != frozen.PartyContextHash {
			return fault.Conflict("主体信息已变更，请发起新的审查。原审查记录会保留")
		}
		if !sameRunConfiguration(frozen, currentSignature) ||
			!sameRunCompilerIdentity(frozen, currentSignature) {
			return fault.Conflict("规则或模型配置已变更，请发起新的审查。原审查记录会保留")
		}
		if frozen.GovernedKnowledge == nil {
			if isCloudServicesCase(*currentCase) || (isGovernedReviewCase(*currentCase) && frozen.RulePackID != "") {
				return fault.Conflict("较早的审查缺少当时保存的制度记录，无法安全重试")
			}
		} else {
			if err := RevalidateGovernedKnowledgeSnapshotTx(ctx, retryTx, user, caseID, *frozen.GovernedKnowledge); err != nil {
				return err
			}
			if isCloudServicesCase(*currentCase) {
				if _, err := validateCloudPolicyBindings(frozen, *frozen.GovernedKnowledge, currentCase.TenantID); err != nil {
					return fault.Conflict("云服务治理制度绑定无效：" + err.Error())
				}
			}
		}
		last, ok := st.latestAttempt(runID)
		if !ok {
			return fault.Conflict("较早的审查没有保存当时使用的输入，无法安全重试；请发起新的审查")
		}
		epoch, err := s.admissionEpoch(ctx, retryTx, currentCase.TenantID)
		if err != nil {
			return err
		}
		if attemptActive(last.State) && last.TenantLiveEpoch != nil && *last.TenantLiveEpoch == *epoch {
			return nil
		}
		if attemptActive(last.State) && last.HistoryKind != "frozen" {
			return fault.Conflict("原审查没有保存送审内容，请发起新审查")
		}
		frozenInput, ok := st.attemptInput(last.ID)
		if !ok || last.HistoryKind != "frozen" || !frozenInputMatchesSnapshot(frozen, frozenInput.Documents) ||
			!attemptSelectionsMatchFrozen(st.parseSelectionsForAttempt(last.ID), frozenInput.Documents) ||
			!s.currentParserConfigurationMatches(*st, frozenInput.Documents) {
			return fault.Conflict("本次审查保存的输入刚发生变化，无法安全重试")
		}
		if err := s.verifyFrozenDocuments(*st, frozenInput.Documents); err != nil {
			return fault.Conflict("本次审查保存的输入未通过完整性校验，无法安全重试")
		}
		expectedHash, err := frozenInputHash(frozen, frozenInput.Documents)
		if err != nil || expectedHash != frozenInput.InputHash || last.InputHash == nil || *last.InputHash != frozenInput.InputHash {
			return fault.Conflict("本次审查保存的输入摘要未通过校验，无法安全重试")
		}
		// A real retry recomputes the object and mapping dependencies under the
		// current authorization and the exact frozen material/parse pairs. Any
		// change rejects this retry before an attempt row is written, and the
		// historical snapshot keeps its original bytes.
		lockedCase, err := loadKnowledgeCase(ctx, retryTx, user, caseID)
		if err != nil {
			return err
		}
		if (frozen.ServiceObjectContext == nil) != (frozen.ServiceObjectContextHash == "") {
			return fault.Conflict("审查记录的服务对象上下文不完整，无法安全重试")
		}
		if frozen.ServiceObjectContext == nil {
			// A legacy run without a frozen object dependency keeps its nil
			// extension. It cannot silently adopt an object registered after the
			// run was accepted, so a newly present inventory is a conflict, not a
			// backfill.
			sources, err := serviceObjectReviewContextSourcesTx(ctx, retryTx, lockedCase)
			if err != nil {
				return err
			}
			if len(sources) > 0 {
				return fault.Conflict("本次审查未保存服务对象上下文，请发起新的审查。原审查记录会保留")
			}
		} else {
			recomputed := withFrozenGovernance(currentSignatureFor(frozen.DocumentIDs, nil, models, telecomCompilerRefForCase(*currentCase)), frozen)
			recomputed, err = withServiceObjectContextTx(ctx, retryTx, lockedCase, frozen.ServiceObjectContext.BusinessAt, frozenInput.Documents, recomputed)
			if err != nil {
				return err
			}
			if recomputed.ServiceObjectContextHash != frozen.ServiceObjectContextHash {
				return fault.Conflict("服务对象或当前映射已变更，请发起新的审查。原审查记录会保留")
			}
		}
		if !durable {
			if !s.reserveExecution() {
				return &fault.Error{Status: 503, Code: "execution_capacity", Message: "审查执行容量已满，请稍后重试", Retryable: true}
			}
			reserved = true
		}
		retryOf := last.ID
		attempt := Attempt{
			TenantLiveEpoch: epoch,
			ID:              attemptID, RunID: runID, Ordinal: last.Ordinal + 1, ActorID: user.ID, RetryOfAttemptID: &retryOf,
			State: "accepted", AcceptedAt: acceptedAt, HistoryKind: "frozen",
			RulePackSnapshot: append([]byte(nil), last.RulePackSnapshot...), RulePackHash: last.RulePackHash,
			RulePackSnapshotDigest: last.RulePackSnapshotDigest, RulePackCompilerRef: last.RulePackCompilerRef,
			RulePackID: last.RulePackID, RulePackVersion: last.RulePackVersion,
			RulePackPointerRevision: last.RulePackPointerRevision, PlannerConfigurationID: last.PlannerConfigurationID,
			PlannerConfiguration: append(json.RawMessage(nil), last.PlannerConfiguration...),
		}
		st.Attempts = append(st.Attempts, attempt)
		copyInput := frozenInput
		copyInput.AttemptID = attemptID
		st.AttemptInputs = append(st.AttemptInputs, copyInput)
		for _, selection := range st.parseSelectionsForAttempt(last.ID) {
			selection.AttemptID = attemptID
			st.AttemptParseSelections = append(st.AttemptParseSelections, selection)
		}
		inputHash := copyInput.InputHash
		for i := range st.Attempts {
			if st.Attempts[i].ID == attemptID {
				st.Attempts[i].InputHash = &inputHash
			}
		}
		st.ExecutionEvents = append(st.ExecutionEvents, acceptedEvent(attempt))
		if durable {
			caseItem, ok := st.caseByID(caseID)
			if !ok {
				return fault.NotFound("没有找到对应记录")
			}
			payload, err := json.Marshal(JobAcceptance{RunID: runID, AttemptID: attemptID, JobID: jobID})
			if err != nil {
				return err
			}
			st.Jobs = append(st.Jobs, Job{ID: jobID, TenantID: caseItem.TenantID, OrgID: caseItem.OwnerOrgID, CaseID: caseID, RunID: runID, AttemptID: attemptID, ActorID: user.ID, PrincipalID: user.PrincipalID, MembershipID: user.MembershipID, IdentityCaptured: true, Kind: "review", State: "queued", TenantLiveEpoch: epoch, CreatedAt: acceptedAt, UpdatedAt: acceptedAt})
			st.Outbox = append(st.Outbox, outbox.Record{ID: outboxID, JobID: jobID, TenantID: caseItem.TenantID, OrgID: caseItem.OwnerOrgID, CaseID: caseID, EventType: "review.accepted", Payload: string(payload), State: "pending", CreatedAt: acceptedAt})
		}
		for i := range st.Runs {
			if st.Runs[i].ID == runID {
				st.Runs[i].State = "accepted"
				st.Runs[i].PartialReason = ""
				st.Runs[i].FailureMessage = ""
				st.Runs[i].UpdatedAt = acceptedAt
			}
		}
		if err := appendAudit(st, runID, user.ID, "review_retried", []string{caseID}); err != nil {
			return err
		}
		appendRunEvent(st, runID, "accepted")
		activityID, err := newID("act_")
		if err != nil {
			return err
		}
		st.Activity = append(st.Activity, Activity{ID: activityID, CaseID: caseID, At: acceptedAt, Summary: "按冻结输入重试了同一次审查"})
		created = true
		return nil
	})
	if err != nil || !created {
		if reserved {
			s.releaseExecution()
		}
		return err
	}
	if !durable {
		if err := s.launchAttempt(ctx, runID, attemptID, models, executionCase, user); err != nil {
			s.releaseExecution()
			return err
		}
	}
	return nil
}

func (s *Store) CancelReview(ctx context.Context, user accounts.User, caseID, runID string) error {
	ctx = commandContext(ctx, user)
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.ReadOnly() {
		return fault.New(503, "read_only", "只读模式下不能取消审查")
	}
	if !accounts.CanStart(user.Role) {
		return fault.Forbidden("当前角色不能取消审查")
	}
	seen, err := s.snapshotAs(user)
	if err != nil {
		return err
	}
	if _, err := s.visibleCase(&seen, user, caseID); err != nil {
		return err
	}
	resolve := func(st state) (Attempt, error) {
		run, ok := st.latestRun(caseID)
		if !ok || run.ID != runID {
			return Attempt{}, fault.NotFound("没有找到对应记录")
		}
		attempt, ok := st.latestAttempt(runID)
		if !ok {
			return Attempt{}, fault.NotFound("没有找到对应记录")
		}
		return attempt, nil
	}
	attempt, err := resolve(seen)
	if err != nil {
		return err
	}
	if !attemptActive(attempt.State) {
		return nil
	}
	// The update locks the attempt row, so it cannot interleave with a worker
	// phase write or a late model event. A worker claim taken after the snapshot
	// above fails the job generation CAS closed; retry once from fresh state
	// before surfacing that conflict, because the user's cancel is still valid.
	for retry := 0; ; retry++ {
		if retry > 0 {
			seen, err = s.snapshotAs(user)
			if err != nil {
				return err
			}
			attempt, err = resolve(seen)
			if err != nil {
				return err
			}
			if !attemptActive(attempt.State) {
				return nil
			}
		}
		if s.serviceOwner != "" {
			// Distributed deployment: cancellation comes from the execution API
			// instance, which usually shares no process with the worker, so it uses
			// the trusted user plus fresh in-lock reads instead of a local claim.
			err = s.cancelAttemptNarrow(context.Background(), user, caseID, runID, attempt.ID)
			if errors.Is(err, errAttemptTerminal) {
				err = nil
			}
		} else {
			err = s.updateCaseAttemptAs(user, caseID, attempt.ID, func(st *state) error {
				return s.cancelAttemptInState(st, user, caseID, runID, attempt)
			})
		}
		if !errors.Is(err, errLeaseLost) || retry > 0 {
			break
		}
	}
	if errors.Is(err, errAttemptTerminal) {
		latest, snapshotErr := s.snapshotAs(user)
		if snapshotErr == nil {
			if current, ok := latest.attemptByID(attempt.ID); ok && current.State == "cancelled" {
				return nil
			}
		}
		return nil
	}
	if err != nil {
		return err
	}
	s.runningMu.Lock()
	cancel := s.running[attempt.ID]
	s.runningMu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

// cancelAttemptInState applies the durable cancellation inside one state
// transaction: the attempt and run become cancelled, an active job loses its
// lease, and the attempt, run and audit streams record who cancelled it.
func (s *Store) cancelAttemptInState(st *state, user accounts.User, caseID, runID string, attempt Attempt) error {
	if _, err := s.writableCase(st, user, caseID, access.Review); err != nil {
		return err
	}
	current, ok := st.latestAttempt(runID)
	if !ok || current.ID != attempt.ID {
		return fault.NotFound("没有找到对应记录")
	}
	if !attemptActive(current.State) {
		return nil
	}
	finishedAt := stamp()
	errorCode := "cancelled_by_user"
	for i := range st.Attempts {
		if st.Attempts[i].ID == attempt.ID {
			st.Attempts[i].State = "cancelled"
			st.Attempts[i].FinishedAt = &finishedAt
			st.Attempts[i].ErrorCode = &errorCode
		}
	}
	for i := range st.Runs {
		if st.Runs[i].ID == runID {
			st.Runs[i].State = "cancelled"
			st.Runs[i].UpdatedAt = finishedAt
		}
	}
	for i := range st.Jobs {
		if st.Jobs[i].AttemptID != attempt.ID {
			continue
		}
		if st.Jobs[i].State == "running" || st.Jobs[i].State == "queued" {
			st.Jobs[i].State = "cancelled"
			st.Jobs[i].LeaseUntil = nil
			st.Jobs[i].UpdatedAt = finishedAt
		}
	}
	appendExecutionEvent(st, ExecutionEvent{
		AttemptID: attempt.ID, SpanID: new(attempt.ID), NodeKind: "attempt",
		Phase: "cancellation", EventType: "attempt_cancelled", At: finishedAt,
		Status: "cancelled", ErrorCode: &errorCode,
	})
	appendRunEvent(st, runID, "cancelled")
	return appendAudit(st, runID, user.ID, "review_cancelled", []string{caseID})
}

func (s *Store) OperationalMetadata(user accounts.User) (map[string]any, error) {
	current, err := trustedUser(user)
	if err != nil {
		return nil, err
	}
	if current.Role != "admin" {
		return nil, fault.Forbidden("只有管理员可以查看审查运行的运维信息")
	}
	return s.operationalHistoryCounts(context.Background(), current)
}

func (s *Store) reserveExecution() bool {
	s.executionMu.Lock()
	defer s.executionMu.Unlock()
	if s.closing {
		return false
	}
	select {
	case s.executionSlots <- struct{}{}:
		s.executionWG.Add(1)
		return true
	default:
		return false
	}
}

func (s *Store) releaseExecution() {
	<-s.executionSlots
	s.executionWG.Done()
}
