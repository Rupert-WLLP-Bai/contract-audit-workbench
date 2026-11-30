// File metadata (manifest mirror):
// Purpose: Provides case detail views: detail structures and aggregated detail reads.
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

	"contractaudit/internal/accounts"
)

// CaseDetail is the case page.
type CaseDetail struct {
	CaseSummary
	Documents                           []Interpreted               `json:"documents"`
	Materials                           []MaterialProjection        `json:"materials"`
	MaterialVersions                    []MaterialVersionProjection `json:"material_versions"`
	MaterialSelection                   MaterialSelectionProjection `json:"material_selection"`
	Activities                          []Activity                  `json:"activities"`
	RevisionPending                     bool                        `json:"revision_pending"`
	ConfigurationPending                bool                        `json:"configuration_pending"`
	SubjectContextChangedAfterLatestRun bool                        `json:"subject_context_changed_after_latest_run"`
	BusinessLine                        string                      `json:"business_line"`
	Scenario                            string                      `json:"scenario"`
	BusinessStatus                      string                      `json:"business_status"`
	Generations                         []GenerationRecord          `json:"generations"`
	Remediations                        []Remediation               `json:"remediations"`
	Reports                             []ReportRecord              `json:"reports"`
	Archives                            []ArchiveRecord             `json:"archives"`
	ArchivedAt                          *string                     `json:"archived_at"`
}

func (s *Store) GetCase(user accounts.User, caseID string) (CaseDetail, error) {
	st, err := s.snapshotCaseDetail(context.Background(), user, caseID)
	if err != nil {
		return CaseDetail{}, err
	}
	item, err := s.visibleCase(&st, user, caseID)
	if err != nil {
		return CaseDetail{}, err
	}
	detail := CaseDetail{
		CaseSummary:     s.summarize(&st, item),
		Documents:       interpretLoaded(st, st.documents(item.ID)),
		RevisionPending: revisionPending(&st, item.ID),
		BusinessLine:    item.BusinessLine, Scenario: item.Scenario, BusinessStatus: item.BusinessStatus,
		ArchivedAt: item.ArchivedAt,
		Materials:  []MaterialProjection{}, MaterialVersions: []MaterialVersionProjection{},
		MaterialSelection: MaterialSelectionProjection{Version: 1, Status: "not_applicable", DocumentIDs: []string{}, CandidateDocumentIDs: []string{}},
		Generations:       []GenerationRecord{}, Remediations: []Remediation{}, Reports: []ReportRecord{}, Archives: []ArchiveRecord{},
	}
	selectedDocs := map[string]bool{}
	for _, doc := range selectedMaterialDocuments(st, item.ID) {
		selectedDocs[doc.ID] = true
		detail.MaterialSelection.DocumentIDs = append(detail.MaterialSelection.DocumentIDs, doc.ID)
	}
	var chain *CaseMaterialChain
	for i := range st.MaterialChains {
		if st.MaterialChains[i].CaseID == item.ID && st.MaterialChains[i].TenantID == item.TenantID && st.MaterialChains[i].OrgID == item.OwnerOrgID {
			chain = &st.MaterialChains[i]
			break
		}
	}
	if chain != nil {
		detail.MaterialSelection.Version = chain.SelectionVersion
		detail.MaterialSelection.Status = chain.LegacySelectionStatus
		detail.MaterialSelection.PrimaryMaterialID = chain.PrimaryMaterialID
		if chain.LegacySelectionStatus == "pending_confirmation" {
			detail.MaterialSelection.CandidateDocumentIDs = append([]string(nil), chain.SelectedDocumentIDs...)
		}
	}
	if primaryID := casePrimaryMaterialID(st, item.ID); primaryID != "" {
		detail.MaterialSelection.PrimaryMaterialID = &primaryID
	}
	for _, material := range st.Materials {
		if material.CaseID != item.ID || material.TenantID != item.TenantID || material.OrgID != item.OwnerOrgID {
			continue
		}
		selected := selectedDocs[material.CurrentDocumentID]
		detail.Materials = append(detail.Materials, MaterialProjection{MaterialID: material.ID, Role: material.Role, Purpose: material.Purpose, LegacyStatus: material.LegacyStatus, LegacySelected: material.LegacySelected, Selected: selected, CurrentDocumentID: material.CurrentDocumentID, CurrentVersion: material.CurrentVersion})
	}
	for _, version := range st.MaterialVersions {
		if version.CaseID == item.ID && version.TenantID == item.TenantID && version.OrgID == item.OwnerOrgID {
			var previous *string
			if version.PreviousDocument != "" {
				value := version.PreviousDocument
				previous = &value
			}
			detail.MaterialVersions = append(detail.MaterialVersions, MaterialVersionProjection{MaterialID: version.MaterialID, Version: version.Version, DocumentID: version.DocumentID, PreviousDocumentID: previous, CreatedAt: version.CreatedAt})
		}
	}
	if len(detail.Materials) > 0 && detail.MaterialSelection.Status == "not_applicable" {
		detail.MaterialSelection.Status = "confirmed"
	}
	if run, ok := st.latestRun(item.ID); ok {
		frozen := st.snapshotOf(run.ID)
		detail.ConfigurationPending = !sameRunConfiguration(frozen, withFrozenGovernance(s.currentSignature(nil), frozen))
		detail.SubjectContextChangedAfterLatestRun = subjectContextChangedSinceRun(st, item.ID, frozen)
	}
	for _, record := range st.Generations {
		if record.TenantID == item.TenantID && record.OrgID == item.OwnerOrgID && record.CaseID == item.ID {
			detail.Generations = append(detail.Generations, generationRecordWithMaterial(&st, record.Record))
		}
	}
	for _, record := range st.Remediations {
		if record.TenantID == item.TenantID && record.OrgID == item.OwnerOrgID && record.Record.CaseID == item.ID {
			detail.Remediations = append(detail.Remediations, record.Record)
		}
	}
	for _, record := range st.Reports {
		if record.TenantID == item.TenantID && record.OrgID == item.OwnerOrgID && record.CaseID == item.ID {
			detail.Reports = append(detail.Reports, record.Record)
		}
	}
	for _, record := range st.Archives {
		if record.TenantID == item.TenantID && record.OrgID == item.OwnerOrgID && record.Record.CaseID == item.ID {
			detail.Archives = append(detail.Archives, record.Record)
		}
	}
	for _, act := range st.Activity {
		if act.CaseID == caseID {
			detail.Activities = append(detail.Activities, act)
		}
	}
	if detail.Activities == nil {
		detail.Activities = []Activity{}
	}
	return detail, nil
}
