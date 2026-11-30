// File metadata (manifest mirror):
// Purpose: Legal-source and normative-reference validation shared by validate/approve/publish, plus small governance helpers: authority list, identifier and digest helpers, and the governed compiler marker.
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
	"sort"

	"contractaudit/internal/fault"
	"contractaudit/internal/rulepack"

	"github.com/jackc/pgx/v5"
)

func validatePackLegalSources(ctx context.Context, tx pgx.Tx, tenant string, row governanceRow, candidate *rulepack.Pack) error {
	manifest := candidate.Manifest()
	var previous map[string]rulepack.Rule
	if row.PointerVersion != "" && row.PointerVersion != row.Version.Version {
		prior, err := loadGovernanceRow(ctx, tx, tenant, row.Version.ID, row.PointerVersion)
		if err == nil {
			priorPack, parseErr := rulepack.Parse(prior.Version.Manifest)
			if parseErr != nil {
				return fault.Conflict("当前发布规则包内容损坏，不能比较法律来源")
			}
			previous = make(map[string]rulepack.Rule)
			for _, rule := range priorPack.Manifest().Rules {
				previous[rule.RuleID] = rule
			}
		} else if !errors.Is(err, errGovernanceVersionMissing) {
			return err
		}
	}
	if err := validateNormativeRuleReferenceChanges(previous, manifest.Rules); err != nil {
		return err
	}
	return validateLegalAuthorityReferences(ctx, tx, tenant, candidate)
}

func validateNormativeRuleReferenceChanges(previous map[string]rulepack.Rule, rules []rulepack.Rule) error {
	for _, rule := range rules {
		normative := false
		for _, source := range rule.AuthoritySources {
			if source.Kind == "normative" {
				normative = true
				break
			}
		}
		if !normative || len(rule.LegalAuthorities) != 0 {
			continue
		}
		old, exists := previous[rule.RuleID]
		oldBytes, oldErr := json.Marshal(old)
		newBytes, newErr := json.Marshal(rule)
		if !exists || oldErr != nil || newErr != nil || string(oldBytes) != string(newBytes) {
			return fault.Conflict("新增或变更的规范性规则必须绑定精确法律条文引用")
		}
	}
	return nil
}

func authorityList(content rulepack.Manifest) []string {
	seen := map[string]struct{}{}
	out := []string{}
	for _, rule := range content.Rules {
		for _, authority := range rule.AuthoritySources {
			key := authority.ID + "@" + authority.Version + ":" + authority.Kind
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}

func sha256Bytes(raw []byte) string {
	return digestBytes(raw)
}

func validIdentifier(value string) bool { return rulepackValidIdentifier(value) }

// rulepackValidIdentifier reuses the rulepack identifier rule without exporting it.
func rulepackValidIdentifier(value string) bool {
	if len(value) == 0 || len(value) > 128 {
		return false
	}
	for i := range len(value) {
		c := value[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case i > 0 && (c == '.' || c == '_' || c == ':' || c == '/' || c == '-'):
		default:
			return false
		}
	}
	return true
}

// governedCompilerMarker marks acceptance-frozen admin-published bytes so the
// worker never recompiles or re-selects a pack for an accepted attempt.
const governedCompilerMarker = "governed-rulepack/v1"
