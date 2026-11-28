// File metadata (manifest mirror):
// Purpose: ErrLeaseLost means a worker lease was superseded or expired. Related `store` operations include loadJobs, loadOutbox, syncJobs, syncOutbox.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-14
// Revision: r3
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"contractaudit/internal/config"
	"contractaudit/internal/fault"
	"contractaudit/internal/platform/outbox"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func loadJobs(ctx context.Context, q queryer, caseID ...string) ([]Job, error) {
	query := jobSelectSQL + ` WHERE kind <> 'fulfillment_reminder' AND state IN ('queued','running')`
	var args []any
	if len(caseID) != 0 {
		query += ` AND case_id=$1`
		args = append(args, caseID[0])
	}
	rows, err := q.Query(ctx, query+` ORDER BY created_at,id`, args...)
	if err != nil {
		return nil, err
	}
	return scanJobs(rows)
}

func loadOutbox(ctx context.Context, q queryer) ([]outbox.Record, error) {
	rows, err := q.Query(ctx, `SELECT id, job_id, tenant_id, org_id, case_id, event_type, payload, state, created_at, delivered_at FROM outbox_events WHERE state='pending' ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []outbox.Record
	for rows.Next() {
		var item outbox.Record
		if err := rows.Scan(&item.ID, &item.JobID, &item.TenantID, &item.OrgID, &item.CaseID, &item.EventType, &item.Payload, &item.State, &item.CreatedAt, &item.DeliveredAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func syncJobs(ctx context.Context, tx pgx.Tx, items []Job, allowLocalDemo ...bool) error {
	allowDemo := true // Direct embedded/test callers retain the local fixture path.
	if len(allowLocalDemo) != 0 {
		allowDemo = allowLocalDemo[0]
	}
	for _, item := range items {
		liveEpoch := item.TenantLiveEpoch
		if liveEpoch == nil {
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM worker_jobs WHERE id=$1)`, item.ID).Scan(&exists); err != nil {
				return err
			}
			if exists {
				if err := tx.QueryRow(ctx, `SELECT tenant_live_epoch FROM worker_jobs WHERE id=$1 AND tenant_id=$2 AND org_id=$3`, item.ID, item.TenantID, item.OrgID).Scan(&liveEpoch); err != nil || liveEpoch == nil {
					return errLeaseLost
				}
			}
			if !exists {
				var status string
				var epoch int64
				if err := tx.QueryRow(ctx, `SELECT status,live_epoch FROM tenant_runtime_control($1,$2)`, item.TenantID, allowDemo).Scan(&status, &epoch); err != nil {
					return fmt.Errorf("read tenant runtime control for admission: %w", err)
				}
				if status != "active" {
					return fault.New(409, "tenant_inactive", "租户已暂停，不能接收新任务")
				}
				liveEpoch = &epoch
			}
		}
		var live bool
		if err := tx.QueryRow(ctx, `SELECT tenant_runtime_fence($1,$2,$3)`, item.TenantID, liveEpoch, allowDemo).Scan(&live); err != nil || !live {
			return errLeaseLost
		}
		tag, err := tx.Exec(ctx, `INSERT INTO worker_jobs
			(id, tenant_id, org_id, case_id, run_id, attempt_id, actor_id, kind, state, generation, tenant_live_epoch, worker_id, lease_until, heartbeat_at, created_at, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
			ON CONFLICT (id) DO UPDATE SET state=EXCLUDED.state, generation=EXCLUDED.generation, worker_id=EXCLUDED.worker_id,
			lease_until=EXCLUDED.lease_until, heartbeat_at=EXCLUDED.heartbeat_at, updated_at=EXCLUDED.updated_at
			WHERE worker_jobs.generation=EXCLUDED.generation AND worker_jobs.worker_id IS NOT DISTINCT FROM EXCLUDED.worker_id
			AND worker_jobs.tenant_live_epoch=EXCLUDED.tenant_live_epoch AND tenant_runtime_fence(worker_jobs.tenant_id,worker_jobs.tenant_live_epoch,$17)
			AND worker_jobs.tenant_id=EXCLUDED.tenant_id AND worker_jobs.org_id=EXCLUDED.org_id
			AND worker_jobs.case_id=EXCLUDED.case_id AND worker_jobs.run_id IS NOT DISTINCT FROM EXCLUDED.run_id
			AND worker_jobs.attempt_id IS NOT DISTINCT FROM EXCLUDED.attempt_id AND worker_jobs.actor_id=EXCLUDED.actor_id`,
			item.ID, item.TenantID, item.OrgID, item.CaseID, item.RunID, item.AttemptID, item.ActorID, item.Kind, item.State,
			item.Generation, liveEpoch, item.WorkerID, item.LeaseUntil, item.Heartbeat, item.CreatedAt, item.UpdatedAt, allowDemo)
		if err != nil {
			return err
		}
		// The conditional update is the generation and worker-identity CAS for an
		// existing job. Zero rows means the row was claimed, re-leased, or
		// cancelled by another process after this snapshot was read; failing the
		// whole transaction keeps in-memory state from diverging from the
		// authoritative row instead of silently reporting success.
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("%w: worker job %q generation or worker identity changed", errLeaseLost, item.ID)
		}
		if item.IdentityCaptured {
			if (item.PrincipalID == "") != (item.MembershipID == "") || item.RunID == "" || item.AttemptID == "" {
				return errors.New("job membership binding is incomplete")
			}
			if item.PrincipalID != "" || admissionSessionDigest(ctx) != "" {
				digest := admissionSessionDigest(ctx)
				if digest == "" {
					return errors.New("enterprise review admission requires the authenticated session context")
				}
				if _, err := tx.Exec(ctx, `SELECT tenant_identity_bind_admission($1,$2)`, digest, item.ID); err != nil {
					return fmt.Errorf("bind review job to current membership: %w", err)
				}
				continue
			}
			_, err := tx.Exec(ctx, `INSERT INTO worker_claim_identities
				(tenant_id,job_id,org_id,case_id,run_id,attempt_id,actor_id,principal_id,membership_id)
				VALUES($1,$2,$3,$4,$5,$6,$7,NULLIF($8,'')::uuid,NULLIF($9,'')::uuid) ON CONFLICT(tenant_id,job_id) DO NOTHING`,
				item.TenantID, item.ID, item.OrgID, item.CaseID, item.RunID, item.AttemptID, item.ActorID, item.PrincipalID, item.MembershipID)
			if err != nil {
				return err
			}
			var identical bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM worker_claim_identities WHERE tenant_id=$1 AND job_id=$2
				AND org_id=$3 AND case_id=$4 AND run_id=$5 AND attempt_id=$6 AND actor_id=$7
				AND principal_id IS NOT DISTINCT FROM NULLIF($8,'')::uuid AND membership_id IS NOT DISTINCT FROM NULLIF($9,'')::uuid)`, item.TenantID, item.ID, item.OrgID,
				item.CaseID, item.RunID, item.AttemptID, item.ActorID, item.PrincipalID, item.MembershipID).Scan(&identical); err != nil {
				return err
			}
			if !identical {
				return fmt.Errorf("job %q identity binding conflicts with its immutable record", item.ID)
			}
		}
	}
	return nil
}

func syncOutbox(ctx context.Context, tx pgx.Tx, items []outbox.Record) error {
	for _, item := range items {
		if !json.Valid([]byte(item.Payload)) {
			return errInvalidOutboxPayload
		}
		if _, err := tx.Exec(ctx, `INSERT INTO outbox_events
			(id, job_id, tenant_id, org_id, case_id, event_type, payload, state, created_at, delivered_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
			item.ID, item.JobID, item.TenantID, item.OrgID, item.CaseID, item.EventType, item.Payload, item.State, item.CreatedAt, item.DeliveredAt); err != nil {
			return err
		}
	}
	return nil
}

var errInvalidOutboxPayload = errors.New("outbox payload must be one JSON value")

// ErrLeaseLost means a worker lease was superseded or expired.
var ErrLeaseLost = errors.New("worker job lease was lost")

var errLeaseLost = ErrLeaseLost

func (s *Store) claimForAttempt(attemptID string) (JobClaim, bool) {
	s.claimMu.Lock()
	defer s.claimMu.Unlock()
	claim, ok := s.claims[attemptID]
	return claim, ok
}

func (s *Store) setClaim(claim JobClaim) {
	if claim.AttemptID == "" {
		return
	}
	s.claimMu.Lock()
	s.claims[claim.AttemptID] = claim
	s.claimMu.Unlock()
}

func (s *Store) clearClaim(claim JobClaim) {
	if claim.AttemptID == "" {
		return
	}
	s.claimMu.Lock()
	if current, ok := s.claims[claim.AttemptID]; ok && current.Generation == claim.Generation && current.WorkerID == claim.WorkerID {
		delete(s.claims, claim.AttemptID)
		delete(s.operationContexts, claim.AttemptID)
	}
	s.claimMu.Unlock()
}

func (s *Store) ClaimNextJob(ctx context.Context, workerID string, lease time.Duration) (JobClaim, error) {
	if workerID == "" || lease <= 0 {
		return JobClaim{}, errors.New("worker id and positive lease are required")
	}
	if s.serviceOwner == "worker" && s.metricWorkerID.Load() == nil {
		s.metricWorkerID.CompareAndSwap(nil, workerID)
	}
	// Read-only pre-check: an idle poll must not open the claim transaction,
	// which takes the queue advisory lock and locks tenant rows even when no
	// work exists. The scheduler predicates stay authoritative — a missed
	// pre-check only costs one claim attempt, never a lost job.
	allowDemo := s.sel.Mode != config.ModeProduction
	if work, err := s.hasClaimableJob(ctx, workerID, allowDemo); err != nil {
		return JobClaim{}, err
	} else if !work {
		return JobClaim{}, pgx.ErrNoRows
	}
	tx, err := s.beginContextTx(ctx, pgx.TxOptions{})
	if err != nil {
		return JobClaim{}, err
	}
	defer tx.Rollback(ctx)
	if err := setLocalQueueScope(ctx, tx, workerID); err != nil {
		return JobClaim{}, err
	}
	claim, err := claimScheduledJob(ctx, tx, workerID, lease, s.executionQueuePolicy(), allowDemo)
	if errors.Is(err, pgx.ErrNoRows) {
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return JobClaim{}, commitErr
		}
		return JobClaim{}, pgx.ErrNoRows
	}
	if err != nil {
		return JobClaim{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return JobClaim{}, err
	}
	started := time.Now()
	if exporter := s.Telemetry(); exporter != nil {
		claim.metricStarted = started
		exporter.RecordQueueClaim(claim.reclaimed, claim.metricWait)
	}
	s.setClaim(claim)
	return claim, nil
}

func (s *Store) HeartbeatJob(ctx context.Context, claim JobClaim, lease time.Duration) (JobClaim, error) {
	ctx = machineFactContext(ctx)
	if lease <= 0 {
		return JobClaim{}, errors.New("positive lease is required")
	}
	tx, err := s.beginContextTx(ctx, pgx.TxOptions{})
	if err != nil {
		return JobClaim{}, err
	}
	defer tx.Rollback(ctx)
	if err := setLocalScope(ctx, tx, claim.scope()); err != nil {
		return JobClaim{}, err
	}
	var expiry pgtype.Timestamptz
	err = tx.QueryRow(ctx, `UPDATE worker_jobs SET
		ready_at=clock_timestamp()+($7::bigint*interval '1 microsecond')+greatest(ready_at-lease_until,interval '0'),
		lease_until=clock_timestamp()+($7::bigint*interval '1 microsecond'), heartbeat_at=clock_timestamp(), updated_at=$8
		WHERE id=$1 AND tenant_id=$2 AND org_id=$3 AND attempt_id IS NOT DISTINCT FROM NULLIF($4,'') AND worker_id=$5 AND generation=$6 AND tenant_live_epoch=$9 AND state='running' AND lease_until > clock_timestamp()
		AND tenant_runtime_fence(tenant_id,tenant_live_epoch,$10) RETURNING lease_until`, claim.JobID, claim.TenantID, claim.OrgID, claim.AttemptID, claim.WorkerID, claim.Generation, lease.Microseconds(), stamp(), claim.TenantLiveEpoch, s.sel.Mode != config.ModeProduction).Scan(&expiry)
	if errors.Is(err, pgx.ErrNoRows) {
		return JobClaim{}, errLeaseLost
	}
	if err != nil {
		return JobClaim{}, err
	}
	if !expiry.Valid {
		return JobClaim{}, errLeaseLost
	}
	if err := tx.Commit(ctx); err != nil {
		return JobClaim{}, err
	}
	claim.LeaseUntil = expiry.Time
	s.setClaim(claim)
	return claim, nil
}

func (s *Store) RunClaimedJob(ctx context.Context, claim JobClaim) error {
	if claim.JobID == "" || claim.WorkerID == "" || claim.Generation <= 0 {
		return errors.New("incomplete worker claim")
	}
	if claim.Kind == "experience_distill" {
		if claim.RunID != "" || claim.AttemptID != "" {
			return errors.New("experience task cannot use a review attempt identity")
		}
		if claim.stopReason != "" {
			// A claim can be terminal because its deadline or attempts were exhausted.
			// Give it a bounded window to reconcile an already accepted result or
			// persist the terminal failure under its current lease.
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
		} else if !claim.deadline.IsZero() {
			var cancel context.CancelFunc
			ctx, cancel = context.WithDeadline(ctx, claim.deadline)
			defer cancel()
		}
		return s.runExperienceDistill(ctx, claim)
	}
	if claim.Kind != "review" || claim.RunID == "" || claim.AttemptID == "" {
		return errors.New("unsupported or incomplete worker job")
	}
	ctx = withExecutionClaim(ctx, claim)
	s.setClaim(claim)
	defer s.clearClaim(claim)
	if claim.stopReason != "" {
		settleCtx, cancel := context.WithTimeout(ctx, attemptFinalizeTimeout)
		err := s.finishAttempt(settleCtx, claim.RunID, claim.AttemptID, "failed", "", claim.stopReason)
		cancel()
		if err != nil && !errors.Is(err, errAttemptTerminal) {
			return err
		}
	} else {
		executionContext := ctx
		if !claim.deadline.IsZero() {
			var cancel context.CancelFunc
			executionContext, cancel = context.WithDeadline(ctx, claim.deadline)
			defer cancel()
		}
		s.executeAttemptContext(executionContext, claim.RunID, claim.AttemptID, s.currentModels())
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	finishCtx, cancel := context.WithTimeout(ctx, attemptFinalizeTimeout)
	defer cancel()
	st, err := s.snapshotForAttemptMetadataContext(finishCtx, claim.AttemptID)
	if err != nil {
		return err
	}
	var attempt Attempt
	found := false
	for _, item := range st.Attempts {
		if item.ID == claim.AttemptID && item.RunID == claim.RunID {
			attempt, found = item, true
			break
		}
	}
	if !found {
		return errAttemptMissing
	}
	if attemptActive(attempt.State) {
		return errors.New("worker execution returned before the attempt became terminal")
	}
	if attempt.State != "completed" && attempt.State != "partial" && attempt.State != "failed" && attempt.State != "cancelled" {
		return errors.New("attempt has an unsupported terminal state")
	}
	return s.finishClaim(finishCtx, claim, attempt.State)
}

func (s *Store) finishClaim(ctx context.Context, claim JobClaim, state string) error {
	ctx = machineFactContext(ctx)
	if state != "completed" && state != "partial" && state != "failed" && state != "cancelled" {
		return errors.New("invalid terminal job state")
	}
	tx, err := s.beginContextTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := setLocalScope(ctx, tx, claim.scope()); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE worker_jobs SET state=$7, lease_until=NULL, updated_at=$8
		WHERE id=$1 AND tenant_id=$2 AND org_id=$3 AND attempt_id IS NOT DISTINCT FROM NULLIF($4,'') AND worker_id=$5 AND generation=$6 AND tenant_live_epoch=$9 AND state='running' AND lease_until > clock_timestamp()
		AND tenant_runtime_fence(tenant_id,tenant_live_epoch,$10)`,
		claim.JobID, claim.TenantID, claim.OrgID, claim.AttemptID, claim.WorkerID, claim.Generation, state, stamp(), claim.TenantLiveEpoch, s.sel.Mode != config.ModeProduction)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errLeaseLost
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if !claim.metricStarted.IsZero() {
		elapsed := time.Since(claim.metricStarted)
		s.Telemetry().RecordQueueCompletion(elapsed)
	}
	return nil
}
