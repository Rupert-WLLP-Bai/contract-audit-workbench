// File metadata (manifest mirror):
// Purpose: Queries case listings: visible cases, summary rows, and list aggregation.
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

	"contractaudit/internal/access"
	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
)

func (s *Store) visibleCase(st *state, user accounts.User, caseID string) (Case, error) {
	item, ok := st.caseByID(caseID)
	if !ok || !item.allows(user) {
		return Case{}, fault.NotFound("没有找到对应记录")
	}
	return item, nil
}

// CaseSummary is one row of the case list.
type CaseSummary struct {
	Case           Case
	DocumentCount  int
	Pending        int
	Run            *Run
	State          string
	PartialReason  string
	FailureMessage string
	Counts         *Counts
	Identity       *CaseListIdentity
}

// CaseListIdentity contains only profile fields already visible to a case reader.
type CaseListIdentity struct {
	Number, Customer, Supplier, OwnerName string
}

func (s *Store) ListCases(user accounts.User) []CaseSummary {
	items, err := s.ListCasesChecked(user)
	if err != nil {
		return nil
	}
	return items
}

func (s *Store) ListCasesChecked(user accounts.User) ([]CaseSummary, error) {
	current, err := trustedUser(user)
	if err != nil {
		return nil, err
	}
	st, err := s.snapshotCaseList(context.Background(), current)
	if err != nil {
		return nil, err
	}
	profiles := make(map[string]caseProfileRecord, len(st.Profiles))
	for _, record := range st.Profiles {
		profiles[record.Profile.CaseID] = record
	}
	owners := make(map[string]accounts.User)
	for _, member := range accounts.List() {
		if member.Enabled && accounts.Tenant(member) == current.TenantID {
			owners[member.ID] = member
		}
	}
	var out []CaseSummary
	for i := len(st.Cases) - 1; i >= 0; i-- {
		item := st.Cases[i]
		if !authorizeCase(item, current, access.Read) {
			continue
		}
		summary := s.summarize(&st, item)
		if record, ok := profiles[item.ID]; ok && record.TenantID == item.TenantID && record.OrgID == item.OwnerOrgID {
			profile := record.Profile
			identity := &CaseListIdentity{Number: profile.Number, Customer: profile.Customer, Supplier: profile.Supplier}
			if owner, ok := owners[profile.OwnerID]; ok && isCaseMember(item, owner.ID) {
				identity.OwnerName = owner.DisplayName
			}
			summary.Identity = identity
		}
		out = append(out, summary)
	}
	return out, nil
}

func (s *Store) summarize(st *state, item Case) CaseSummary {
	summary := CaseSummary{Case: item, DocumentCount: len(st.documents(item.ID))}
	run, ok := st.latestRun(item.ID)
	if !ok {
		return summary
	}
	view := s.viewRun(st, run)
	run.State = view.State
	run.UpdatedAt = max(view.Run.UpdatedAt, item.UpdatedAt)
	summary.Run = &run
	summary.State = view.State
	summary.PartialReason = view.PartialReason
	summary.FailureMessage = view.FailureMessage
	summary.Pending = view.Counts.Undecided
	counts := view.Counts
	summary.Counts = &counts
	return summary
}
