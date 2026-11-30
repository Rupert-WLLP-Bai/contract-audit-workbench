// File metadata (manifest mirror):
// Purpose: Frozen governed rule-pack parsing for accepted attempts and the idempotent replay wrapper for keyed governance mutations.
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
	"fmt"
	"strings"

	"contractaudit/internal/accounts"
	"contractaudit/internal/rulepack"
	"contractaudit/internal/telecom"

	"github.com/jackc/pgx/v5"
)

// ParseFrozenGovernedRulePack validates and parses the exact published pack
// frozen on an accepted attempt. It never queries the active pointer, so a
// publish, rollback or disable after acceptance cannot change that run. A
// synthetic attempt with no governed-pack identity returns (nil, nil); a
// partial, unknown, or corrupt identity returns an error. The caller must
// independently ensure attempt.RunID belongs to caseItem through its trusted
// run/attempt lookup.
func ParseFrozenGovernedRulePack(attempt Attempt, caseItem Case) (*rulepack.Pack, error) {
	hasPackIdentity := attempt.RulePackID != "" || attempt.RulePackVersion != "" ||
		attempt.RulePackPointerRevision != 0 || attempt.RulePackHash != "" ||
		attempt.RulePackSnapshotDigest != "" || len(attempt.RulePackSnapshot) != 0
	switch {
	case attempt.RulePackCompilerRef == "" || telecom.IsSyntheticCompiler(attempt.RulePackCompilerRef):
		if !hasPackIdentity {
			if isCloudServicesCase(caseItem) || isDeclaredReviewCase(caseItem) {
				return nil, errors.New("governed review has no frozen published RulePack")
			}
			return nil, nil
		}
		return nil, errors.New("synthetic attempt carries governed RulePack identity")
	case attempt.RulePackCompilerRef == governedCompilerMarker:
	default:
		return nil, errors.New("attempt has an unknown RulePack compiler identity")
	}
	if !isGovernedReviewCase(caseItem) || caseItem.TenantID == "" {
		return nil, errors.New("frozen governed RulePack is outside the case scope")
	}
	if attempt.RulePackID == "" || attempt.RulePackVersion == "" || attempt.RulePackPointerRevision < 1 ||
		attempt.RulePackHash == "" || attempt.RulePackSnapshotDigest == "" || len(attempt.RulePackSnapshot) == 0 {
		return nil, errors.New("frozen governed RulePack identity is incomplete")
	}
	pack, err := rulepack.Parse(attempt.RulePackSnapshot)
	if err != nil {
		return nil, fmt.Errorf("frozen governed RulePack cannot be parsed: %w", err)
	}
	manifest := pack.Manifest()
	if manifest.Lifecycle.State != rulepack.StatePublished || manifest.ID != attempt.RulePackID ||
		manifest.Version != attempt.RulePackVersion || manifest.TenantID != caseItem.TenantID {
		return nil, errors.New("frozen governed RulePack identity or tenant does not match its attempt")
	}
	for _, rule := range manifest.Rules {
		if rule.TenantID != caseItem.TenantID || rule.BusinessScope.BusinessLine != caseItem.BusinessLine ||
			rule.BusinessScope.Scenario != caseItem.Scenario || rule.BusinessScope.ContractType != caseItem.ContractType {
			return nil, errors.New("frozen governed RulePack rule is outside the case tenant or business scope")
		}
	}
	if pack.Hash() != attempt.RulePackHash || sha256Bytes(attempt.RulePackSnapshot) != attempt.RulePackSnapshotDigest {
		return nil, errors.New("frozen governed RulePack hashes do not match its bytes")
	}
	if err := requireGovernedCapabilitiesForCase(caseItem, attempt.RulePackSnapshot); err != nil {
		return nil, fmt.Errorf("frozen governed RulePack violates mandatory coverage: %w", err)
	}
	return pack, nil
}

// governanceIdempotentReplay returns the stored response for an identical replay
// of one keyed mutation, or executes fn and stores its result. Authorization is
// always rechecked by the caller before this runs, so a replay can never bypass
// a revoked grant.
func (s *Store) governanceIdempotentReplay(admin accounts.User, input GovernanceInput, request any, fn func(pgx.Tx) (RulePackDetail, error)) (RulePackDetail, error) {
	if strings.TrimSpace(input.IdempotencyKey) == "" {
		var detail RulePackDetail
		err := s.updateAdminAs(admin, func(tx pgx.Tx) error {
			var inner error
			detail, inner = fn(tx)
			return inner
		})
		return detail, err
	}
	digest, err := governanceIdempotencyKey(request)
	if err != nil {
		return RulePackDetail{}, err
	}
	var detail RulePackDetail
	err = s.updateAdminAs(admin, func(tx pgx.Tx) error {
		if err := lockGovernancePack(context.Background(), tx, accounts.Tenant(admin), input.PackID); err != nil {
			return err
		}
		stored, found, err := lookupGovernanceIdempotency(context.Background(), tx, accounts.Tenant(admin), admin.ID, input.IdempotencyKey, digest)
		if err != nil {
			return err
		}
		if found {
			if err := json.Unmarshal(stored, &detail); err != nil {
				return err
			}
			return nil
		}
		result, err := fn(tx)
		if err != nil {
			return err
		}
		response, err := json.Marshal(result)
		if err != nil {
			return err
		}
		if err := storeGovernanceIdempotency(context.Background(), tx, accounts.Tenant(admin), admin.ID, input.IdempotencyKey, digest, response); err != nil {
			return err
		}
		detail = result
		return nil
	})
	if err != nil {
		return RulePackDetail{}, err
	}
	return detail, nil
}
