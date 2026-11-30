// File metadata (manifest mirror):
// Purpose: Runs the schema-scoped state writer pipeline (updateState, updateStateWith, updateStateWithLocks) with ordered subject, case, attempt and worker-lease locks.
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
	"errors"

	"contractaudit/internal/config"

	"github.com/jackc/pgx/v5"
)

func (s *Store) updateState(ctx context.Context, scope dbScope, attemptID string, fn func(*state) error) error {
	return s.updateStateWith(ctx, scope, attemptID, nil, fn)
}

// updateStateWith is updateState plus an optional hook that runs inside the same
// transaction, after the advisory locks and before the state snapshot is read.
// A caller that must freeze an authoritative row (for example the governance
// active pointer) selects it in the hook, so the selection and the write it
// justifies are linearised in one transaction instead of being compared against
// itself afterwards.
func (s *Store) updateStateWith(ctx context.Context, scope dbScope, attemptID string, hook func(pgx.Tx) error, fn func(*state) error) error {
	caseIDs := []string{}
	if scope.CaseID != "" {
		caseIDs = append(caseIDs, scope.CaseID)
	}
	return s.updateStateWithLocks(ctx, scope, attemptID, nil, caseIDs, hook, fn)
}

// updateStateWithLocks extends the ordinary schema-scoped writer with ordered
// subject and case locks. Subject mutations that affect bindings in several
// cases take the schema lock first, then sorted subject locks, then sorted case
// locks before loading or changing state.
func (s *Store) updateStateWithLocks(ctx context.Context, scope dbScope, attemptID string, subjectIDs, caseIDs []string, hook func(pgx.Tx) error, fn func(*state) error) error {
	if scope.command != nil {
		p := scope.command
		ctx = context.WithValue(ctx, commandProofKey{}, commandProof{digest: p.SessionDigest, version: p.ContextVersion, revision: p.Revision, support: p.SupportID, operation: append([]byte(nil), p.OperationScope...)})
	}
	tx, err := s.beginContextTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(current_schema(), 0))`); err != nil {
		return err
	}
	if err := setLocalScope(ctx, tx, scope); err != nil {
		return err
	}
	// Lock order: schema-wide key, sorted subjects, sorted cases, attempt row,
	// then claim row. This preserves the established schema/case ordering while
	// avoiding subject-versus-case inversion for multi-case correction writes.
	if err := scopedSubjectLocks(ctx, tx, subjectIDs); err != nil {
		return err
	}
	if len(caseIDs) == 0 && scope.CaseID != "" {
		caseIDs = []string{scope.CaseID}
	}
	if err := scopedCaseLocks(ctx, tx, caseIDs); err != nil {
		return err
	}
	var expectedAttemptVersion *int64
	if attemptID != "" {
		if err := scopedAttemptLock(ctx, tx, attemptID); err != nil {
			return err
		}
		var currentState string
		var attemptVersion int64
		if err := tx.QueryRow(ctx, `SELECT state, entity_version FROM review_attempts WHERE id=$1 FOR UPDATE`, attemptID).Scan(&currentState, &attemptVersion); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return errAttemptMissing
			}
			return err
		}
		if !attemptActive(currentState) {
			return errAttemptTerminal
		}
		expectedAttemptVersion = &attemptVersion
		if scope.JobID != "" {
			var jobID string
			err := tx.QueryRow(ctx, `SELECT id FROM worker_jobs WHERE id=$1 AND tenant_id=$2 AND org_id=$3 AND attempt_id=$4 AND worker_id=$5 AND generation=$6 AND state='running' AND lease_until > clock_timestamp()
				AND tenant_runtime_fence(tenant_id,tenant_live_epoch,$7) AND EXISTS (SELECT 1 FROM review_attempts a WHERE a.id=worker_jobs.attempt_id AND a.run_id=worker_jobs.run_id AND a.tenant_id=worker_jobs.tenant_id AND a.org_id=worker_jobs.org_id AND a.tenant_live_epoch=worker_jobs.tenant_live_epoch) FOR UPDATE`, scope.JobID, scope.TenantID, scope.OrgID, attemptID, scope.WorkerID, scope.Generation, s.sel.Mode != config.ModeProduction).Scan(&jobID)
			if errors.Is(err, pgx.ErrNoRows) {
				return errLeaseLost
			}
			if err != nil {
				return err
			}
		}
	}
	previous, err := loadState(ctx, tx, true)
	if fenced, ok := tx.(*contextTx); ok && fenced.user.ID != "" {
		u := fenced.user
		previous.authorityUser = &u
	}
	if err != nil {
		return err
	}
	if hook != nil {
		if err := hook(tx); err != nil {
			return err
		}
	}
	if scope.CaseID != "" {
		caseItem, ok := previous.caseByID(scope.CaseID)
		if ok && caseItem.TenantID == scope.TenantID {
			scope.OrgID = caseItem.OwnerOrgID
			if err := setLocalScope(ctx, tx, scope); err != nil {
				return err
			}
		}
	}
	if err := loadWriteHistory(ctx, tx, &previous, caseIDs, attemptID); err != nil {
		return err
	}
	next, err := previous.clone()
	if err != nil {
		return err
	}
	next.authorityUser = previous.authorityUser
	if err := fn(&next); err != nil {
		return err
	}
	if err := s.freezeTenantConfigSnapshot(ctx, tx, previous, &next); err != nil {
		return err
	}
	if err := validateAppendOnly(previous, next); err != nil {
		return err
	}
	old, changed, err := stateDelta(previous, next)
	if err != nil {
		return err
	}
	if err := s.persist(ctx, tx, previous, next, expectedAttemptVersion); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	s.patchStateProjectionLocked(previous, old, changed)
	return nil
}
