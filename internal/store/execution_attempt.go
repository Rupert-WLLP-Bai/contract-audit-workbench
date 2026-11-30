// File metadata (manifest mirror):
// Purpose: Executes a review attempt: in-process launch and worker execution, frozen input preparation, terminal persistence, execution event recording and late model event settlement.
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
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"contractaudit/internal/accounts"
	"contractaudit/internal/docir"
	"contractaudit/internal/engine"
	"contractaudit/internal/execution"
	executionapp "contractaudit/internal/execution/app"
	"contractaudit/internal/model"

	"github.com/jackc/pgx/v5"
)

func (s *Store) launchAttempt(ctx context.Context, runID, attemptID string, models Models, caseItem Case, user accounts.User) error {
	ctx = commandContext(ctx, user)
	actorID := user.ID
	scope := model.DelegatedScope{Kind: "execution", Action: "embedded_review", TenantID: caseItem.TenantID, OrgID: caseItem.OwnerOrgID, CaseID: caseItem.ID, ActorID: actorID, RunID: runID, AttemptID: attemptID}
	_, admitted := user.CommandAuthority()
	if admitted {
		var err error
		scope, err = s.prepareEmbeddedAuthority(ctx, user, caseItem, runID, attemptID)
		if err != nil {
			return err
		}
	} else {
		st, err := s.embeddedAuthorityState(ctx, user, scope)
		if err != nil || len(st.Attempts) != 1 || st.Attempts[0].TenantLiveEpoch == nil {
			return errAttemptAuthorizationRevoked
		}
		scope.TenantLiveEpoch = strconv.FormatInt(*st.Attempts[0].TenantLiveEpoch, 10)
		ticket, err := s.issueOperationTicket(ctx, user, scope)
		if err != nil {
			return err
		}
		scope.OperationTicket = ticket
	}
	s.claimMu.Lock()
	if s.operationContexts == nil {
		s.operationContexts = map[string]model.DelegatedScope{}
	}
	s.operationContexts[attemptID] = scope
	s.claimMu.Unlock()
	claim, hasClaim := s.claimForAttempt(attemptID)
	installedClaim := false
	if !hasClaim {
		claim = JobClaim{
			TenantID: caseItem.TenantID, OrgID: caseItem.OwnerOrgID, CaseID: caseItem.ID,
			RunID: runID, AttemptID: attemptID, ActorID: actorID, Kind: "review",
		}
		s.setClaim(claim)
		installedClaim = true
	}
	go func() {
		defer s.releaseExecution()
		if installedClaim {
			defer s.clearClaim(claim)
		}
		s.executeAttemptContext(model.WithDelegatedScope(withEmbeddedAdmission(context.Background(), user, admitted), scope), runID, attemptID, models)
	}()
	return nil
}

func (s *Store) executeAttemptContext(parent context.Context, runID, attemptID string, models Models) {
	started := time.Now()
	work, cancel := context.WithCancel(parent)
	defer cancel()
	ctx, cancelPreparation := context.WithDeadline(work, started.Add(reviewExecutionLimit))
	defer cancelPreparation()
	scope, bound := model.DelegatedScopeFromContext(ctx)
	if !bound || (scope.Kind != "execution" && scope.Kind != "execution_prepare") {
		if claim, ok := s.claimForAttempt(attemptID); ok {
			ctx = withExecutionClaim(ctx, claim)
			scope, bound = model.DelegatedScopeFromContext(ctx)
		}
	}
	if bound && scope.Kind == "execution" {
		ctx = model.WithDelegatedScope(ctx, modelScope(scope, models))
	}
	s.runningMu.Lock()
	s.running[attemptID] = cancel
	s.runningMu.Unlock()
	defer func() {
		s.runningMu.Lock()
		delete(s.running, attemptID)
		s.runningMu.Unlock()
	}()

	recorder := attemptRecorder{store: s, attemptID: attemptID, failure: &recorderFailure{}}
	if err := s.markAttemptStarted(ctx, runID, attemptID); err != nil {
		if scope.Kind == "execution_prepare" {
			s.settleEmbeddedPreparation(parent, ctx, runID, attemptID, err)
		} else {
			_ = s.finishAttemptAfterExecution(parent, ctx, runID, attemptID, "failed", "", "execution_persistence_failed")
		}
		return
	}
	if scope.Kind == "execution_prepare" {
		var err error
		ctx, err = s.prepareAndPromoteEmbedded(ctx, scope, models)
		if err != nil {
			s.settleEmbeddedPreparation(parent, model.WithDelegatedScope(ctx, scope), runID, attemptID, err)
			return
		}
	}
	initial, err := s.snapshotForAttemptMetadataContext(ctx, attemptID)
	if err != nil {
		_ = s.finishAttemptAfterExecution(parent, ctx, runID, attemptID, "failed", "", "execution_persistence_failed")
		return
	}
	if err := ctx.Err(); err != nil {
		_ = s.finishAttemptAfterExecution(parent, ctx, runID, attemptID, "failed", "", "execution_persistence_failed")
		return
	}
	limit := reviewExecutionLimit
	if claim, ok := s.claimForAttempt(attemptID); ok && longFactsReview(initial, claim, runID, attemptID) {
		limit += model.DefaultRequestTimeout
	}
	// Preparation is limited separately, but the chosen deadline is always
	// measured from the original start and remains a child of the same parent.
	ctx, cancelExecution := reviewWorkContext(work, ctx, started, limit)
	defer cancelExecution()
	frozenScope := initial.snapshotOf(runID)
	if engine.HasSingleContractIdentity(frozenScope.RuleSetHash, frozenScope.PlaybookHash) {
		if !isSingleContractSnapshot(frozenScope) {
			_ = s.finishAttemptAfterExecution(parent, ctx, runID, attemptID, "failed", "", "rule_mapping_integrity_failed")
			return
		}
		s.executeSingleContractPrecheck(parent, ctx, runID, attemptID, models, recorder)
		return
	}
	if s.telecomAttempt(initial, runID) {
		telecomRecorder := recorder
		telecomRecorder.runID = runID
		telecomCtx := execution.WithSpan(ctx, attemptID)
		telecomCtx = model.WithCallObserver(telecomCtx, attemptModelObserver{recorder: telecomRecorder})
		s.executeTelecomAttempt(parent, telecomCtx, runID, attemptID, models, telecomRecorder)
		return
	}
	runCtx := execution.WithSpan(ctx, attemptID)
	runCtx = model.WithCallObserver(runCtx, attemptModelObserver{recorder: recorder})
	attempt := executionapp.FrozenAttempt{RunID: runID, AttemptID: attemptID, CaseID: runIDCase(initial, runID), RuleSetHash: frozenScope.RuleSetHash, PlaybookHash: frozenScope.PlaybookHash}
	if item, ok := initial.caseByID(attempt.CaseID); ok {
		attempt.TenantID, attempt.OrgID = item.TenantID, item.OwnerOrgID
	}
	var warranty executionapp.WarrantyModel
	if models != nil {
		warranty = models
	}
	bridge := standardExecutionBridge{store: s, parent: parent, models: models, recorder: recorder}
	executionapp.RunStandard(parent, runCtx, attempt, warranty, errModelNotConfigured, attemptFinalizeTimeout, bridge, recorder, standardExecutionCodec{}, standardExecutionCodec{})
}

func reviewWorkContext(work, preparation context.Context, started time.Time, limit time.Duration) (context.Context, context.CancelFunc) {
	if preparation.Err() != nil {
		return preparation, func() {}
	}
	if !time.Now().Before(started.Add(reviewExecutionLimit)) {
		return context.WithDeadline(preparation, started.Add(reviewExecutionLimit))
	}
	if resolvedScope, ok := model.DelegatedScopeFromContext(preparation); ok {
		work = model.WithDelegatedScope(work, resolvedScope)
	}
	return context.WithDeadline(work, started.Add(limit))
}

// longFactsReview only changes the time allowance for a live durable attempt
// whose accepted, valid configuration includes the facts capability.
func longFactsReview(st state, claim JobClaim, runID, attemptID string) bool {
	if claim.JobID == "" || claim.RunID != runID || claim.AttemptID != attemptID || !isSingleContractSnapshot(st.snapshotOf(runID)) {
		return false
	}
	run, ok := st.runByID(runID)
	if !ok {
		return false
	}
	item, ok := st.caseByID(run.CaseID)
	if !ok || isGovernedReviewCase(item) {
		return false
	}
	attempt, ok := st.attemptByID(attemptID)
	if !ok || attempt.RunID != runID {
		return false
	}
	planner, err := FrozenPlannerConfiguration(attempt)
	return err == nil && planner.ContractFacts != nil && planner.ContractFacts.Validate() == nil
}

func (s *Store) markAttemptStarted(ctx context.Context, runID, attemptID string) error {
	claim, hasClaim := s.claimForAttempt(attemptID)
	if executionScopeRequiresClaim(ctx) && (!hasClaim || !claimMatchesExecutionScope(ctx, claim)) {
		return errLeaseLost
	}
	if !hasClaim || claim.AttemptID != attemptID || claim.RunID != runID {
		return errExecutionEventScope
	}
	if claim.JobID != "" {
		if claim.Generation <= 0 || claim.stopReason != "" {
			return errExecutionEventScope
		}
		generation := claim.Generation
		return s.scopedAttemptMutationWithTx(ctx, runID, attemptID, false, func(tx pgx.Tx, next *state) error {
			occurred, recorded, err := attemptStartTimestamps(ctx, tx)
			if err != nil {
				return err
			}
			return markAttemptStartedInState(next, runID, attemptID, &generation, occurred, recorded)
		})
	}
	allowPreparation := false
	if scope, ok := model.DelegatedScopeFromContext(ctx); ok && scope.Kind == "execution_prepare" {
		allowPreparation = true
	}
	return s.scopedAttemptMutationInternal(ctx, runID, attemptID, false, allowPreparation, func(tx pgx.Tx, next *state) error {
		occurred, recorded, err := attemptStartTimestamps(ctx, tx)
		if err != nil {
			return err
		}
		return markAttemptStartedInState(next, runID, attemptID, nil, occurred, recorded)
	})
}

func attemptStartTimestamps(ctx context.Context, tx pgx.Tx) (string, string, error) {
	occurred := time.Now().UTC().Format(time.RFC3339Nano)
	var recorded time.Time
	if err := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&recorded); err != nil {
		return "", "", err
	}
	return occurred, recorded.UTC().Format(time.RFC3339Nano), nil
}

// A live durable generation records at most one start observation. A takeover
// gets its own generation-bound event while preserving the original StartedAt.
func markAttemptStartedInState(st *state, runID, attemptID string, generation *int64, occurred, recorded string) error {
	attemptIndex, runIndex := -1, -1
	for i := range st.Attempts {
		if st.Attempts[i].ID == attemptID && st.Attempts[i].RunID == runID {
			attemptIndex = i
			break
		}
	}
	for i := range st.Runs {
		if st.Runs[i].ID == runID {
			runIndex = i
			break
		}
	}
	if attemptIndex < 0 || runIndex < 0 {
		return errAttemptMissing
	}
	attempt := &st.Attempts[attemptIndex]
	if !attemptActive(attempt.State) {
		return errAttemptTerminal
	}
	const eventKey = "attempt/started"
	for _, event := range st.ExecutionEvents {
		if event.AttemptID != attemptID || event.EventType != "attempt_started" || event.EventKey == nil || *event.EventKey != eventKey {
			continue
		}
		if generation == nil && event.Generation == nil || generation != nil && event.Generation != nil && *generation == *event.Generation {
			if attempt.State != "running" || attempt.StartedAt == nil {
				return errors.New("attempt start event and state differ")
			}
			return nil
		}
	}
	attempt.State = "running"
	if attempt.StartedAt == nil {
		attempt.StartedAt = new(occurred)
	}
	if st.Runs[runIndex].State != "running" {
		st.Runs[runIndex].State = "running"
		st.Runs[runIndex].UpdatedAt = occurred
		appendRunEvent(st, runID, "running")
	}
	appendExecutionEvent(st, ExecutionEvent{
		AttemptID: attemptID, SpanID: new(attemptID), NodeKind: "attempt", Phase: "execution",
		EventType: "attempt_started", At: occurred, RecordedAt: new(recorded), EventKey: stringPointer(eventKey),
		Generation: generation, Status: "running",
	})
	return nil
}

type preparedAttempt struct {
	documents []Interpreted
	inputHash string
}

func (s *Store) prepareAttempt(ctx context.Context, runID, attemptID string, models Models) ([]Interpreted, error) {
	result, err := s.prepareAttemptResult(ctx, runID, attemptID, models)
	return result.documents, err
}

func (s *Store) prepareAttemptResult(ctx context.Context, runID, attemptID string, models Models) (preparedAttempt, error) {
	if err := ctx.Err(); err != nil {
		return preparedAttempt{}, err
	}
	st, err := s.snapshotForAttemptContext(ctx, attemptID)
	if err != nil {
		return preparedAttempt{}, err
	}
	snapshot := st.snapshotOf(runID)
	if input, ok := st.attemptInput(attemptID); ok {
		if input.RunID != runID || input.AttemptID != attemptID {
			return preparedAttempt{}, errors.New("attempt frozen input identity mismatch")
		}
		inputHash, err := frozenInputHash(snapshot, input.Documents)
		if err != nil || inputHash != input.InputHash || !frozenInputMatchesSnapshot(snapshot, input.Documents) ||
			!attemptSelectionsMatchFrozen(st.parseSelectionsForAttempt(attemptID), input.Documents) {
			return preparedAttempt{}, errors.New("attempt frozen input integrity check failed")
		}
		if err := s.verifyFrozenDocumentsContext(ctx, st, input.Documents); err != nil {
			return preparedAttempt{}, fmt.Errorf("attempt parsed artifact integrity check failed: %w", err)
		}
		return preparedAttempt{documents: interpretedFromFrozen(input.Documents), inputHash: input.InputHash}, nil
	}
	attempt, ok := st.attemptByID(attemptID)
	if !ok || attempt.RunID != runID || !attemptActive(attempt.State) {
		return preparedAttempt{}, errors.New("attempt is not active for input preparation")
	}
	selections := st.parseSelectionsForAttempt(attemptID)
	if len(selections) == 0 || len(selections) != len(snapshot.DocumentIDs) {
		return preparedAttempt{}, errors.New("attempt has no complete pinned parse selection")
	}
	frozen := make([]FrozenDocument, len(selections))
	artifacts := make([]ParsedDocument, 0, len(selections))
	requireRemote, documentPreparer := s.remoteDocumentPreparer()
	var claim JobClaim
	if requireRemote {
		if documentPreparer == nil {
			return preparedAttempt{}, ErrRemoteDocumentPreparationRequired
		}
		var hasClaim bool
		claim, hasClaim = s.claimForAttempt(attemptID)
		if !hasClaim || claim.JobID == "" || claim.AttemptID != attemptID || claim.RunID != runID {
			return preparedAttempt{}, errors.New("remote document preparation requires the current durable job claim")
		}
		if !claimMatchesExecutionScope(ctx, claim) {
			return preparedAttempt{}, errLeaseLost
		}
	}
	for i, selection := range selections {
		if err := ctx.Err(); err != nil {
			return preparedAttempt{}, err
		}
		if requireRemote {
			prepared, err := documentPreparer.PrepareAttemptDocument(ctx, PrepareDocumentRequest{
				TenantID: claim.TenantID, OrgID: claim.OrgID,
				JobID: claim.JobID, WorkerID: claim.WorkerID, Generation: claim.Generation,
				RunID: runID, AttemptID: attemptID, DocumentID: selection.DocumentID, Selection: selection,
			})
			if err != nil {
				return preparedAttempt{}, err
			}
			parsed := parsedDocumentFromFrozen(prepared)
			if prepared.Document.ID != selection.DocumentID || prepared.Document.Digest != selection.OriginalDigest ||
				prepared.Document.CaseID != claim.CaseID || prepared.Document.TenantID != claim.TenantID || prepared.Document.OrgID != claim.OrgID ||
				prepared.OriginalHash != selection.OriginalDigest || parsed.ID != selection.ParsedDocumentID || parsed.SelectionOrder != selection.SelectionOrder ||
				parsed.ParserID != selection.ParserID || parsed.ParserVersion != selection.ParserVersion || parsed.ConfigHash != selection.ConfigHash ||
				parsed.NormalizationVersion != selection.NormalizationVersion || (selection.ArtifactDigest != "" && parsed.ArtifactDigest != selection.ArtifactDigest) {
				return preparedAttempt{}, errors.New("remote document response differs from the pinned parse selection")
			}
			if err := verifyParsed(parsed, prepared.Document); err != nil {
				return preparedAttempt{}, fmt.Errorf("remote parsed artifact integrity check failed: %w", err)
			}
			frozen[i] = prepared
			bindFrozenMaterialIdentity(st, &frozen[i])
			continue
		}
		doc, ok := st.documentByIdentity(selection.DocumentID, selection.OriginalDigest)
		if !ok || doc.CaseID != runIDCase(st, runID) {
			return preparedAttempt{}, errors.New("pinned parse selection original is unavailable")
		}
		parsed, exists := st.parsedByID(selection.ParsedDocumentID)
		if !exists {
			parserID, parserVersion, configHash := s.parserConfigurationWithModels(doc, models)
			if parserID != selection.ParserID || parserVersion != selection.ParserVersion || configHash != selection.ConfigHash ||
				selection.NormalizationVersion != docir.NormalizationVersion {
				return preparedAttempt{}, errors.New("pinned parser configuration is unavailable")
			}
			parseCtx, parseModels := ctx, models
			var ocrChild model.DelegatedScope
			if scope, ok := model.DelegatedScopeFromContext(ctx); ok && scope.Kind == "execution_prepare" {
				switch fileKind(doc.Filename, doc.MediaType) {
				case kindImage:
					user, ok := ctx.Value(embeddedAdmissionKey{}).(accounts.User)
					if !ok {
						return preparedAttempt{}, errAttemptAuthorizationRevoked
					}
					child, err := s.mintEmbeddedOCRAuthority(ctx, user, scope, doc, selection)
					if err != nil {
						return preparedAttempt{}, err
					}
					ocrChild = child
					parseCtx = model.WithDelegatedScope(ctx, modelScope(child, models))
				case kindPDF, kindDOCX:
					user, ok := ctx.Value(embeddedAdmissionKey{}).(accounts.User)
					if !ok {
						return preparedAttempt{}, errAttemptAuthorizationRevoked
					}
					parseCtx = s.withEmbeddedDerivedOCR(ctx, user, scope, doc, selection, models)
				}
			}
			interpreted := s.interpretUnpersistedWithModels(parseCtx, doc, parseModels)
			if ocrChild.Action != "" {
				if _, err := s.ResolveOperationAuthority(ctx, ocrChild, "document"); err != nil {
					return preparedAttempt{}, errAttemptAuthorizationRevoked
				}
			}
			var err error
			parsed, err = makeParsedWithSelection(doc, interpreted, selection)
			if err != nil {
				return preparedAttempt{}, err
			}
			artifacts = append(artifacts, parsed)
		}
		if parsed.ID != selection.ParsedDocumentID || parsed.SelectionOrder != selection.SelectionOrder ||
			parsed.DocumentID != selection.DocumentID || parsed.OriginalDigest != selection.OriginalDigest ||
			parsed.ParserID != selection.ParserID || parsed.ParserVersion != selection.ParserVersion || parsed.ConfigHash != selection.ConfigHash ||
			parsed.NormalizationVersion != selection.NormalizationVersion ||
			(selection.ArtifactDigest != "" && selection.ArtifactDigest != parsed.ArtifactDigest) {
			return preparedAttempt{}, errors.New("pinned parse selection differs from its artifact")
		}
		if exists {
			scope, preparing := model.DelegatedScopeFromContext(ctx)
			if preparing && scope.Kind == "execution_prepare" {
				if err := verifyParsed(parsed, doc); err != nil {
					return preparedAttempt{}, fmt.Errorf("attempt parsed artifact integrity check failed: %w", err)
				}
			} else if err := s.verifyParsedRecordContext(ctx, parsed, doc); err != nil {
				return preparedAttempt{}, fmt.Errorf("attempt parsed artifact integrity check failed: %w", err)
			}
		} else if err := verifyParsed(parsed, doc); err != nil {
			return preparedAttempt{}, fmt.Errorf("attempt parsed artifact integrity check failed: %w", err)
		}
		frozen[i] = frozenFromParsed(doc, parsed)
		if err := bindGenerationTemplate(&st, &frozen[i]); err != nil {
			return preparedAttempt{}, err
		}
		bindFrozenMaterialIdentity(st, &frozen[i])
	}
	if !frozenInputMatchesSnapshot(snapshot, frozen) {
		return preparedAttempt{}, errors.New("pinned parse selection does not match the run snapshot")
	}
	inputHash, err := frozenInputHash(snapshot, frozen)
	if err != nil {
		return preparedAttempt{}, err
	}
	input := AttemptInput{AttemptID: attemptID, RunID: runID, InputHash: inputHash, FrozenAt: stamp(), Documents: frozen}
	if err := s.updateExecutionContext(ctx, attemptID, func(next *state) error {
		if s.telecomAttempt(*next, runID) {
			if _, err := s.authorizeAttemptExecution(*next, runID, attemptID); err != nil {
				return err
			}
		}
		if !sameRunSignature(next.snapshotOf(runID), snapshot) {
			return errors.New("run snapshot changed during input preparation")
		}
		currentSelections := next.parseSelectionsForAttempt(attemptID)
		if len(currentSelections) != len(selections) {
			return errors.New("pinned parse selection changed during input preparation")
		}
		// Full and claim-scoped readers may return the same pinned selections
		// in insertion or generation order. Their immutable identities must match.
		for _, selection := range selections {
			if !slices.Contains(currentSelections, selection) {
				return errors.New("pinned parse selection changed during input preparation")
			}
		}
		if _, exists := next.attemptInput(attemptID); exists {
			return errors.New("attempt input was frozen concurrently")
		}
		// Parsed artifacts belong to the document service. The remote preparation
		// path above returns the frozen artifact instead of appending here, so
		// this list is only ever populated by a service that owns parsed_documents.
		// Fail closed rather than silently dropping an artifact if that ever
		// changes, because a silent drop would freeze an attempt without the
		// artifact its input hash covers.
		if len(artifacts) > 0 && !ownedTable(s.serviceOwner, "parsed_documents") {
			return errors.New("service cannot persist parsed artifacts it does not own")
		}
		for _, parsed := range artifacts {
			if existing, exists := next.parsedByID(parsed.ID); exists {
				if existing.ArtifactDigest != parsed.ArtifactDigest {
					return errors.New("reserved parsed artifact identity was reused")
				}
				continue
			}
			next.ParsedDocuments = append(next.ParsedDocuments, parsed)
		}
		currentAttempt, exists := next.attemptByID(attemptID)
		if !exists || currentAttempt.RunID != runID || !attemptActive(currentAttempt.State) {
			return errAttemptTerminal
		}
		next.AttemptInputs = append(next.AttemptInputs, input)
		for i := range next.Attempts {
			if next.Attempts[i].ID == attemptID {
				next.Attempts[i].HistoryKind = "frozen"
				next.Attempts[i].InputHash = new(inputHash)
			}
		}
		return appendAudit(next, runID, "system", "attempt_input_frozen", []string{attemptID})
	}); err != nil {
		return preparedAttempt{}, err
	}
	if scope, ok := model.DelegatedScopeFromContext(ctx); ok && scope.Kind == "execution_prepare" {
		return preparedAttempt{documents: interpretedFromFrozen(frozen), inputHash: inputHash}, nil
	}
	latest, err := s.snapshotForAttemptContext(ctx, attemptID)
	if err != nil {
		return preparedAttempt{}, err
	}
	if err := s.verifyFrozenDocumentsContext(ctx, latest, frozen); err != nil {
		return preparedAttempt{}, fmt.Errorf("attempt parsed artifact integrity check failed: %w", err)
	}
	return preparedAttempt{documents: interpretedFromFrozen(frozen), inputHash: inputHash}, nil
}

func (s *Store) recordFirstVerifiedFinding(ctx context.Context, recorder attemptRecorder, attemptID string) error {
	st, err := s.snapshotForAttemptMetadataContext(ctx, attemptID)
	if err != nil {
		return err
	}
	for _, event := range st.executionEvents(attemptID) {
		if event.EventType == "finding_verified" {
			return nil
		}
	}
	spanCtx, finish, err := execution.StartSpan(ctx, recorder, "citation_verification", "verified_finding", "")
	if err != nil {
		return err
	}
	spanID := execution.ParentSpanID(spanCtx)
	parentID := execution.ParentSpanID(ctx)
	verified := execution.Event{
		SpanID: spanID, ParentSpanID: parentID, NodeKind: "citation_verification", Phase: "verified_finding",
		EventType: "finding_verified", At: time.Now().UTC(), Status: "verified",
	}
	if err := recorder.RecordExecutionEvent(spanCtx, verified); err != nil {
		_ = finish(execution.SpanCompletion{EventType: "span_failed", Status: "failed", ErrorCode: "event_persistence_failed"})
		return err
	}
	return finish(execution.SpanCompletion{EventType: "span_completed", Status: "completed"})
}

// A failed or partial attempt may need to settle after the execution deadline,
// but worker shutdown or lease loss still cancels its bounded cleanup context.
func (s *Store) finishAttemptAfterExecution(parent, workCtx context.Context, runID, attemptID, stateName, partialReason, errorCode string) error {
	if stateName == "completed" {
		return s.finishAttempt(workCtx, runID, attemptID, stateName, partialReason, errorCode)
	}
	ctx, cancel := context.WithTimeout(parent, attemptFinalizeTimeout)
	defer cancel()
	if scope, ok := model.DelegatedScopeFromContext(workCtx); ok {
		ctx = model.WithDelegatedScope(ctx, scope)
	}
	return s.finishAttempt(ctx, runID, attemptID, stateName, partialReason, errorCode)
}

// Wait for the shared projection lock only while the operation remains live.
func (s *Store) lockExecutionContext(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.mu.TryLock() {
		return nil
	}
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if s.mu.TryLock() {
				return nil
			}
		}
	}
}

func withExecutionClaim(ctx context.Context, claim JobClaim) context.Context {
	return model.WithDelegatedScope(ctx, model.DelegatedScope{
		Kind: "execution", TenantID: claim.TenantID, OrgID: claim.OrgID, CaseID: claim.CaseID,
		ActorID: claim.ActorID, JobID: claim.JobID, RunID: claim.RunID, AttemptID: claim.AttemptID,
		WorkerID: claim.WorkerID, Generation: claim.Generation,
	})
}

func executionScopeRequiresClaim(ctx context.Context) bool {
	scope, ok := model.DelegatedScopeFromContext(ctx)
	return ok && scope.Kind == "execution" && scope.JobID != ""
}

// A delayed cleanup must not adopt another execution's newer in-process claim.
func claimMatchesExecutionScope(ctx context.Context, claim JobClaim) bool {
	scope, ok := model.DelegatedScopeFromContext(ctx)
	if !ok || scope.Kind != "execution" {
		return true
	}
	return scope.TenantID == claim.TenantID && scope.OrgID == claim.OrgID && scope.CaseID == claim.CaseID &&
		scope.ActorID == claim.ActorID && scope.JobID == claim.JobID && scope.RunID == claim.RunID &&
		scope.AttemptID == claim.AttemptID && scope.WorkerID == claim.WorkerID && scope.Generation == claim.Generation
}

func (s *Store) finishAttempt(ctx context.Context, runID, attemptID, stateName, partialReason, errorCode string) error {
	claim, ok := s.claimForAttempt(attemptID)
	if executionScopeRequiresClaim(ctx) && (!ok || !claimMatchesExecutionScope(ctx, claim)) {
		return errLeaseLost
	}
	if ok && claim.JobID != "" {
		if claim.AttemptID != attemptID || claim.RunID != runID {
			return errExecutionEventScope
		}
		// Durable worker path: the terminal transition is committed under the
		// shared case/attempt keys with the attempt version CAS and the claim
		// fence, using the same canonical output hash.
		return s.finishAttemptNarrow(ctx, runID, attemptID, stateName, partialReason, errorCode)
	}
	finishedAt := stamp()
	return s.updateExecutionContext(ctx, attemptID, func(st *state) error {
		attempt, ok := st.attemptByID(attemptID)
		if !ok || !attemptActive(attempt.State) {
			return errAttemptTerminal
		}
		if s.telecomAttempt(*st, runID) {
			if _, err := s.authorizeAttemptExecution(*st, runID, attemptID); errors.Is(err, errAttemptAuthorizationRevoked) {
				stateName, partialReason, errorCode = "cancelled", "", "authorization_revoked"
			} else if err != nil {
				return err
			}
		}
		for i := range st.Attempts {
			if st.Attempts[i].ID == attemptID {
				st.Attempts[i].State = stateName
				st.Attempts[i].FinishedAt = &finishedAt
				if errorCode != "" {
					code := errorCode
					st.Attempts[i].ErrorCode = &code
				}
				st.Attempts[i].OutputHash = nil
			}
		}
		findings := findingsForAttempt(*st, runID, attemptID)
		if stateName == "completed" && len(findings) > 0 {
			stateName = "completed"
		}
		for i := range st.Runs {
			if st.Runs[i].ID != runID {
				continue
			}
			st.Runs[i].State = stateName
			st.Runs[i].PartialReason = partialReason
			st.Runs[i].FailureMessage = ""
			if stateName == "failed" {
				st.Runs[i].FailureMessage = "这次运行未能完成。"
			}
			if stateName == "completed" && len(findings) > 0 {
				st.Runs[i].State = "awaiting_human"
			}
			st.Runs[i].UpdatedAt = finishedAt
		}
		reviewDigest := ""
		if run, ok := st.runByID(runID); ok {
			if caseItem, ok := st.caseByID(run.CaseID); ok {
				digest, digestErr := s.agentReviewDigestForContext(ctx, caseItem.TenantID, caseItem.OwnerOrgID, attemptID)
				if digestErr != nil {
					return digestErr
				}
				reviewDigest = digest
			}
		}
		outputHash, err := attemptOutputHash(*st, runID, attemptID, reviewDigest)
		if err != nil {
			return err
		}
		for i := range st.Attempts {
			if st.Attempts[i].ID == attemptID {
				st.Attempts[i].OutputHash = &outputHash
			}
		}
		var errorCodePointer *string
		if errorCode != "" {
			errorCodePointer = &errorCode
		}
		appendExecutionEvent(st, ExecutionEvent{
			AttemptID: attemptID, SpanID: new(attemptID), NodeKind: "attempt",
			Phase: "terminal_persistence", EventType: "attempt_finished", At: finishedAt,
			Status: stateName, ErrorCode: errorCodePointer,
		})
		appendRunEvent(st, runID, stateName)
		return nil
	})
}

func (s *Store) updateExecutionContext(ctx context.Context, attemptID string, fn func(*state) error) error {
	claim, hasClaim := s.claimForAttempt(attemptID)
	if executionScopeRequiresClaim(ctx) && (!hasClaim || !claimMatchesExecutionScope(ctx, claim)) {
		return errLeaseLost
	}
	if !hasClaim || claim.AttemptID != attemptID {
		return errExecutionEventScope
	}
	return s.scopedAttemptMutation(ctx, claim.RunID, attemptID, fn)
}

func insertExecutionEvent(ctx context.Context, tx pgx.Tx, event ExecutionEvent) error {
	var usage, trace any
	if event.Usage != nil {
		encoded, err := jsonText(event.Usage)
		if err != nil {
			return err
		}
		usage = encoded
	}
	if event.Trace != nil {
		encoded, err := jsonText(event.Trace)
		if err != nil {
			return err
		}
		trace = encoded
	}
	_, err := tx.Exec(ctx, `INSERT INTO execution_events (attempt_id, event_seq, span_id, parent_span_id, node_kind, phase, event_type, occurred_at, duration_ms, status, error_code, model_ref, usage, trace, recorded_at, event_key, generation)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) ON CONFLICT (attempt_id,event_seq) DO NOTHING`,
		event.AttemptID, event.Seq, event.SpanID, event.ParentSpanID, event.NodeKind, event.Phase,
		event.EventType, event.At, event.DurationMS, event.Status, event.ErrorCode, event.ModelRef, usage, trace, event.RecordedAt, event.EventKey, event.Generation)
	return err
}

func (r attemptRecorder) RecordExecutionEvent(ctx context.Context, event execution.Event) error {
	if event.At.IsZero() {
		event.At = time.Now().UTC()
	}
	var parentID *string
	if event.ParentSpanID != "" {
		parentID = new(event.ParentSpanID)
	}
	var spanID *string
	if event.SpanID != "" {
		spanID = new(event.SpanID)
	}
	var modelRef *string
	if event.ModelRef != "" {
		modelRef = new(event.ModelRef)
	}
	var errorCode *string
	if event.ErrorCode != "" {
		errorCode = new(event.ErrorCode)
	}
	var usage *UsageObservation
	if event.Usage != nil {
		usage = &UsageObservation{
			Source: event.Usage.Source, InputTokens: event.Usage.InputTokens,
			OutputTokens: event.Usage.OutputTokens, TotalTokens: event.Usage.TotalTokens,
		}
	}
	stored := ExecutionEvent{
		AttemptID: r.attemptID, SpanID: spanID, ParentSpanID: parentID, NodeKind: event.NodeKind,
		Phase: event.Phase, EventType: event.EventType, At: event.At.UTC().Format(time.RFC3339Nano),
		DurationMS: event.DurationMS, Status: event.Status, ErrorCode: errorCode, ModelRef: modelRef, Usage: usage,
		Trace: event.Trace,
	}
	if event.EventKey != "" {
		stored.EventKey = new(event.EventKey)
	}
	var err error
	if claim, claimed := r.store.claimForAttempt(r.attemptID); claimed && r.runID != "" &&
		claim.JobID != "" && claim.AttemptID == r.attemptID && claim.RunID == r.runID {
		// The durable worker path appends telemetry through the fenced narrow
		// write: attempt row + job lease + per-attempt sequence, no global lock.
		err = r.store.appendExecutionEventFenced(ctx, r.runID, r.attemptID, stored)
	} else if r.runID != "" {
		err = r.store.updateAuthorizedExecution(ctx, r.runID, r.attemptID, func(st *state) error {
			appendExecutionEvent(st, stored)
			return nil
		})
	} else {
		err = r.store.updateExecutionContext(ctx, r.attemptID, func(st *state) error {
			appendExecutionEvent(st, stored)
			return nil
		})
	}
	if event.NodeKind == "model_call" && (event.EventType == "model_completed" || event.EventType == "model_failed") &&
		(errors.Is(err, errAttemptTerminal) || ctx.Err() != nil) {
		lateCtx := ctx
		cancelLate := func() {}
		if ctx.Err() != nil {
			// Only a late physical model observation may outlive the work context.
			// Retain its claim identity and bound the cancelled-attempt write.
			lateCtx, cancelLate = context.WithTimeout(context.WithoutCancel(ctx), attemptFinalizeTimeout)
		}
		err = r.store.persistLateModelEvent(lateCtx, r.attemptID, stored)
		cancelLate()
	}
	if err == nil {
		r.store.recordTelemetry(r.runID, r.attemptID, event)
	} else if !errors.Is(err, errAttemptTerminal) {
		r.remember(err)
	}
	return err
}

func (r attemptRecorder) StartModelCall(ctx context.Context, modelRef string) (context.Context, func(model.CallObservation)) {
	phase := model.CallPurpose(ctx)
	if phase == "" {
		phase = "model_request"
	}
	spanCtx, finish, err := execution.StartSpan(ctx, r, "model_call", phase, modelRef)
	if err != nil {
		r.remember(err)
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		return cancelled, func(model.CallObservation) {}
	}
	return spanCtx, func(result model.CallObservation) {
		var usage *execution.Usage
		if result.Usage != nil {
			usage = &execution.Usage{
				Source: result.Usage.Source, InputTokens: result.Usage.InputTokens,
				OutputTokens: result.Usage.OutputTokens, TotalTokens: result.Usage.TotalTokens,
			}
		}
		completion := execution.SpanCompletion{Usage: usage, ModelRef: result.ModelRef, Trace: result.Trace}
		if result.Status == "completed" {
			completion.EventType = "model_completed"
			completion.Status = "completed"
		} else {
			completion.EventType = "model_failed"
			completion.Status = "failed"
			completion.ErrorCode = result.ErrorCode
		}
		r.remember(finish(completion))
	}
}

type recorderFailure struct {
	mu  sync.Mutex
	err error
}

func (f *recorderFailure) remember(err error) {
	if f == nil || err == nil {
		return
	}
	f.mu.Lock()
	if f.err == nil {
		f.err = err
	}
	f.mu.Unlock()
}

func (f *recorderFailure) get() error {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

type attemptRecorder struct {
	store     *Store
	attemptID string
	runID     string
	failure   *recorderFailure
}

func (r attemptRecorder) err() error         { return r.failure.get() }
func (r attemptRecorder) remember(err error) { r.failure.remember(err) }

type attemptModelObserver struct{ recorder attemptRecorder }

func (o attemptModelObserver) StartModelCall(ctx context.Context, modelRef string) (context.Context, func(model.CallObservation)) {
	return o.recorder.StartModelCall(ctx, modelRef)
}

func (s *Store) persistLateModelEvent(ctx context.Context, attemptID string, event ExecutionEvent) error {
	claim, claimed := s.claimForAttempt(attemptID)
	if scope, scoped := model.DelegatedScopeFromContext(ctx); scoped && scope.Kind == "execution" && scope.JobID != "" &&
		(!claimed || !claimMatchesExecutionScope(ctx, claim)) {
		return errLeaseLost
	}
	if !claimed || claim.AttemptID != attemptID {
		return errExecutionEventScope
	}
	if s.serviceOwner != "" || claim.JobID != "" {
		return s.persistLateModelEventNarrow(ctx, attemptID, event)
	}
	tx, err := s.beginContextTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := setLocalScope(ctx, tx, claim.scope()); err != nil {
		return err
	}
	if err := scopedCaseLock(ctx, tx, claim.CaseID); err != nil {
		return err
	}
	if err := scopedAttemptLock(ctx, tx, attemptID); err != nil {
		return err
	}
	var runID, stateName string
	var finishedAt *string
	var errorCode *string
	if err := tx.QueryRow(ctx, `SELECT run_id, state, finished_at, error_code FROM review_attempts WHERE id=$1 FOR UPDATE`, attemptID).Scan(&runID, &stateName, &finishedAt, &errorCode); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return errAttemptMissing
		}
		return err
	}
	if stateName != "cancelled" || event.NodeKind != "model_call" || (event.EventType != "model_completed" && event.EventType != "model_failed") {
		return errAttemptTerminal
	}
	// Read the run and job rows instead of assuming their state. A cancel that
	// committed on another process may already have moved them, and this path
	// must never write a guess back into the shared in-memory projection.
	var runState string
	if err := tx.QueryRow(ctx, `SELECT state FROM review_runs WHERE id=$1`, runID).Scan(&runState); err != nil {
		return err
	}
	var jobID, jobState, jobWorkerID string
	var jobGeneration int64
	var jobLease sql.NullTime
	jobErr := tx.QueryRow(ctx, `SELECT id, state, worker_id, generation, lease_until FROM worker_jobs
		WHERE attempt_id=$1 ORDER BY created_at, id LIMIT 1`, attemptID).
		Scan(&jobID, &jobState, &jobWorkerID, &jobGeneration, &jobLease)
	if jobErr != nil && !errors.Is(jobErr, pgx.ErrNoRows) {
		return jobErr
	}
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(event_seq),0)+1 FROM execution_events WHERE attempt_id=$1`, attemptID).Scan(&event.Seq); err != nil {
		return err
	}
	if err := insertExecutionEvent(ctx, tx, event); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if err := s.lockExecutionContext(ctx); err != nil {
		return nil // The event was already committed.
	}
	defer s.mu.Unlock()
	for i := range s.st.Attempts {
		if s.st.Attempts[i].ID == attemptID {
			s.st.Attempts[i].State = stateName
			s.st.Attempts[i].FinishedAt = finishedAt
			s.st.Attempts[i].ErrorCode = errorCode
		}
	}
	latest, hasLatest := s.st.latestAttempt(runID)
	if !hasLatest || latest.ID == attemptID {
		for i := range s.st.Runs {
			if s.st.Runs[i].ID == runID {
				s.st.Runs[i].State = runState
			}
		}
	}
	if jobErr == nil {
		for i := range s.st.Jobs {
			if s.st.Jobs[i].ID == jobID && s.st.Jobs[i].Generation <= jobGeneration {
				s.st.Jobs[i].State = jobState
				s.st.Jobs[i].WorkerID = jobWorkerID
				s.st.Jobs[i].Generation = jobGeneration
				if jobLease.Valid {
					lease := jobLease.Time
					s.st.Jobs[i].LeaseUntil = &lease
				} else {
					s.st.Jobs[i].LeaseUntil = nil
				}
			}
		}
	}
	s.st.ExecutionEvents = mergeExecutionEventSlice(s.st.ExecutionEvents, []ExecutionEvent{event})
	return nil
}

func (s *Store) persistLateModelEventNarrow(ctx context.Context, attemptID string, event ExecutionEvent) error {
	claim, ok := s.claimForAttempt(attemptID)
	if !ok || claim.JobID == "" || claim.AttemptID != attemptID || claim.RunID == "" || claim.Generation <= 0 {
		return errExecutionEventScope
	}
	if !claimMatchesExecutionScope(ctx, claim) {
		return errLeaseLost
	}
	if event.AttemptID != "" && event.AttemptID != attemptID {
		return errExecutionEventScope
	}
	if event.NodeKind != "model_call" || (event.EventType != "model_completed" && event.EventType != "model_failed") {
		return errAttemptTerminal
	}
	event.AttemptID = attemptID
	tx, err := s.beginContextTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := setLocalScope(ctx, tx, claim.scope()); err != nil {
		return err
	}
	if err := scopedCaseLock(ctx, tx, claim.CaseID); err != nil {
		return err
	}
	if err := scopedAttemptLock(ctx, tx, attemptID); err != nil {
		return err
	}
	var runID, stateName string
	if err := tx.QueryRow(ctx, `SELECT run_id, state FROM review_attempts WHERE id=$1 FOR UPDATE`, attemptID).Scan(&runID, &stateName); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return errAttemptMissing
		}
		return err
	}
	if runID != claim.RunID {
		return errExecutionEventScope
	}
	if stateName != "cancelled" {
		return errAttemptTerminal
	}
	var jobState string
	if err := tx.QueryRow(ctx, `SELECT state FROM worker_jobs
		WHERE id=$1 AND tenant_id=$2 AND org_id=$3 AND case_id=$4 AND run_id=$5 AND attempt_id=$6
			AND worker_id=$7 AND generation=$8
			AND (state='cancelled' OR (state='running' AND lease_until > clock_timestamp()))
		FOR UPDATE`, claim.JobID, claim.TenantID, claim.OrgID, claim.CaseID, claim.RunID, attemptID, claim.WorkerID, claim.Generation).Scan(&jobState); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return errLeaseLost
		}
		return err
	}
	if jobState != "cancelled" && jobState != "running" {
		return errLeaseLost
	}
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(event_seq),0)+1 FROM execution_events WHERE attempt_id=$1`, attemptID).Scan(&event.Seq); err != nil {
		return err
	}
	if err := insertExecutionEvent(ctx, tx, event); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if err := s.lockExecutionContext(ctx); err != nil {
		return nil // The authoritative event was already committed.
	}
	s.st.ExecutionEvents = mergeExecutionEventSlice(s.st.ExecutionEvents, []ExecutionEvent{event})
	s.mu.Unlock()
	return nil
}

func (s *Store) markUnfinishedInterrupted(st state) error {
	// Durable jobs are recovered by their queue lease; only in-process attempts
	// without an active durable job are interrupted on restart.
	durable := make(map[string]struct{})
	for _, job := range st.Jobs {
		if job.AttemptID != "" && (job.State == "queued" || job.State == "running") {
			durable[job.AttemptID] = struct{}{}
		}
	}
	for _, attempt := range st.Attempts {
		if !attemptActive(attempt.State) {
			continue
		}
		if _, ok := durable[attempt.ID]; ok {
			continue
		}
		run, ok := st.runByID(attempt.RunID)
		if !ok {
			return errors.New("restart recovery attempt has no run")
		}
		item, ok := st.caseByID(run.CaseID)
		if !ok || item.TenantID == "" {
			return errors.New("restart recovery attempt has no tenant-scoped case")
		}
		scope := dbScope{ActorID: "restart-recovery", Role: "api", TenantID: item.TenantID, OrgID: item.OwnerOrgID, CaseID: item.ID}
		if err := s.interruptAttempt(context.Background(), attempt.ID, run.ID, scope); err != nil {
			return err
		}
	}
	return nil
}

// interruptAttempt runs restart recovery for exactly one attempt in its own
// transaction, with the shared case and attempt keys and the attempt row lock, so
// it cannot interleave with a narrow attempt writer or a case transition. The
// attempt is re-read under those locks; an attempt that became terminal or
// finished in the meantime is left untouched.
func (s *Store) interruptAttempt(ctx context.Context, attemptID, runID string, scope dbScope) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.updateState(ctx, scope, attemptID, func(next *state) error {
		finishedAt := stamp()
		code := "process_interrupted"
		var runIDForEvent string
		interrupted := false
		for i := range next.Attempts {
			if next.Attempts[i].ID != attemptID || next.Attempts[i].RunID != runID || !attemptActive(next.Attempts[i].State) {
				continue
			}
			next.Attempts[i].State = "interrupted"
			next.Attempts[i].FinishedAt = &finishedAt
			next.Attempts[i].ErrorCode = &code
			runIDForEvent = next.Attempts[i].RunID
			interrupted = true
		}
		if !interrupted {
			return nil
		}
		for i := range next.Runs {
			if next.Runs[i].ID == runIDForEvent {
				next.Runs[i].State = "interrupted"
				next.Runs[i].UpdatedAt = finishedAt
			}
		}
		appendExecutionEvent(next, ExecutionEvent{
			AttemptID: attemptID, SpanID: new(attemptID), NodeKind: "attempt", Phase: "restart_recovery",
			EventType: "attempt_interrupted", At: finishedAt, Status: "interrupted", ErrorCode: &code,
		})
		appendRunEvent(next, runIDForEvent, "interrupted")
		return nil
	})
}
