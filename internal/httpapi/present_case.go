// File metadata (manifest mirror):
// Purpose: Projects case summaries, case detail, document, and parsed-document views used by list and detail responses.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-27
// Updated: 2026-11-27
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"contractaudit/internal/accounts"
	"contractaudit/internal/apidocs/contracts"
	"contractaudit/internal/docir"
	"contractaudit/internal/store"
)

func summaryJSON(item store.CaseSummary) map[string]any {
	var latest any
	if item.Run != nil {
		latest = map[string]any{
			"id":         item.Run.ID,
			"state":      item.State,
			"updated_at": item.Run.UpdatedAt,
		}
	}
	body := map[string]any{
		"id":                item.Case.ID,
		"title":             item.Case.Title,
		"contract_type":     item.Case.ContractType,
		"business_line":     item.Case.BusinessLine,
		"scenario":          item.Case.Scenario,
		"business_status":   item.Case.BusinessStatus,
		"archived_at":       item.Case.ArchivedAt,
		"document_count":    item.DocumentCount,
		"pending_decisions": item.Pending,
		"latest_run":        latest,
		"updated_at":        item.Case.UpdatedAt,
	}
	if item.Identity != nil {
		body["case_number"] = item.Identity.Number
		body["customer"] = item.Identity.Customer
		body["supplier"] = item.Identity.Supplier
		body["owner_name"] = item.Identity.OwnerName
	}
	return body
}

func detailJSON(detail store.CaseDetail) map[string]any {
	body := summaryJSON(detail.CaseSummary)
	body["created_at"] = detail.Case.CreatedAt
	body["business_line"] = detail.BusinessLine
	body["scenario"] = detail.Scenario
	body["business_status"] = detail.BusinessStatus
	body["archived_at"] = detail.ArchivedAt
	if detail.Generations == nil {
		body["generations"] = []store.GenerationRecord{}
	} else {
		body["generations"] = detail.Generations
	}
	if detail.Remediations == nil {
		body["remediations"] = []store.Remediation{}
	} else {
		body["remediations"] = detail.Remediations
	}
	if detail.Reports == nil {
		body["reports"] = []store.ReportRecord{}
	} else {
		body["reports"] = detail.Reports
	}
	if detail.Archives == nil {
		body["archives"] = []store.ArchiveRecord{}
	} else {
		body["archives"] = detail.Archives
	}
	replaced := map[string]bool{}
	for _, version := range detail.MaterialVersions {
		if version.PreviousDocumentID != nil && *version.PreviousDocumentID != "" {
			replaced[*version.PreviousDocumentID] = true
		}
	}
	docs := make([]any, len(detail.Documents))
	for i, doc := range detail.Documents {
		docs[i] = documentJSON(doc, false, replaced[doc.Document.ID])
	}
	body["documents"] = docs
	if detail.Materials == nil {
		detail.Materials = []store.MaterialProjection{}
	}
	if detail.MaterialVersions == nil {
		detail.MaterialVersions = []store.MaterialVersionProjection{}
	}
	if detail.MaterialSelection.DocumentIDs == nil {
		detail.MaterialSelection.DocumentIDs = []string{}
	}
	body["materials"] = detail.Materials
	body["material_versions"] = detail.MaterialVersions
	body["material_selection"] = detail.MaterialSelection
	body["revision_pending"] = detail.RevisionPending
	body["configuration_pending"] = detail.ConfigurationPending
	body["subject_context_changed_after_latest_run"] = detail.SubjectContextChangedAfterLatestRun
	if detail.Counts == nil {
		body["finding_counts"] = nil
	} else {
		body["finding_counts"] = map[string]int{
			"total": detail.Counts.Total, "undecided": detail.Counts.Undecided,
			"conflict": detail.Counts.Conflict, "insufficient": detail.Counts.Insufficient,
		}
	}
	activity := make([]any, len(detail.Activities))
	for i, item := range detail.Activities {
		activity[i] = map[string]string{"id": item.ID, "at": item.At, "summary": item.Summary}
	}
	body["activity"] = activity
	members := make([]any, 0, len(detail.Case.MemberIDs))
	for _, id := range detail.Case.MemberIDs {
		if user, ok := accounts.ByID(id); ok {
			members = append(members, actorJSON(user))
		}
	}
	body["members"] = members
	return body
}

func documentJSON(doc store.Interpreted, withText, superseded bool) map[string]any {
	status := "failed"
	var parseError any
	if doc.Ready {
		status = "ready"
		parseError = nil
	} else if doc.ParsePending {
		status = "pending"
	} else {
		parseError = doc.ParseError
	}
	out := map[string]any{
		"id": doc.Document.ID, "role": doc.Document.Role, "filename": doc.Document.Filename,
		"media_type": doc.Document.MediaType, "size": doc.Document.Size,
		"parse_status": status, "parse_error": parseError, "created_at": doc.Document.CreatedAt,
		"superseded": superseded,
	}
	if withText {
		// The business workspace retains the exact parse identity for evidence
		// matching, but does not expose the parser's technical metadata.
		out["parsed_document"] = nil
		out["parsed_document_id"] = nil
		if doc.ParsedDocument != nil {
			out["parsed_document_id"] = doc.ParsedDocument.ID
		}
	} else {
		out["digest"] = doc.Document.Digest
		out["parsed_document"] = parsedDocumentJSON(doc.ParsedDocument)
	}
	if doc.Ready {
		out["coordinate_space"] = doc.IR.CoordinateSpace
		if !withText {
			out["normalized_text_digest"] = doc.IR.NormalizedDigest
		}
	}
	if !withText {
		return out
	}
	if !doc.Ready {
		out["text"] = nil
		out["clauses"] = []any{}
		return out
	}
	out["text"] = doc.Text
	clauses := make([]any, len(doc.IR.Clauses))
	for i, clause := range doc.IR.Clauses {
		item := map[string]any{
			"id": clause.ID, "heading": heading(clause.Heading, i+1),
			"text_offset": map[string]int{"start": clause.Start, "end": clause.End},
			"page":        nil,
		}
		if clause.Page != nil {
			item["page"] = *clause.Page
		}
		clauses[i] = item
	}
	out["clauses"] = clauses
	return out
}

func reviewTableCells(doc store.Interpreted) []contracts.ReviewTableCell {
	// The full IR stays with the frozen artifact. These spans let the reader
	// extract only authentic table values from the text it already received.
	if !doc.Ready || doc.IR.CoordinateSpace != docir.CoordinateSpace || doc.IR.NormalizedText != doc.Text ||
		len(doc.IR.Cells) == 0 || len(doc.IR.Cells) > 4096 {
		return nil
	}
	text := []rune(doc.Text)
	out := make([]contracts.ReviewTableCell, 0, len(doc.IR.Cells))
	for _, cell := range doc.IR.Cells {
		if cell.TableID == "" || cell.Row < 1 || cell.Col < 1 || cell.Start < 0 ||
			cell.End <= cell.Start || cell.End > len(text) || string(text[cell.Start:cell.End]) != cell.Text {
			return nil
		}
		out = append(out, contracts.ReviewTableCell{
			Table_id: cell.TableID, Row: int64(cell.Row), Column: int64(cell.Col),
			Text_offset: contracts.TextOffset{Start: int64(cell.Start), End: int64(cell.End)},
		})
	}
	return out
}

func parsedDocumentJSON(parsed *store.ParsedDocument) any {
	if parsed == nil {
		return nil
	}
	return map[string]any{
		"id": parsed.ID, "document_id": parsed.DocumentID, "original_digest": parsed.OriginalDigest,
		"parser_id": parsed.ParserID, "parser_version": parsed.ParserVersion, "config_hash": parsed.ConfigHash,
		"normalization_version": parsed.NormalizationVersion, "normalized_digest": nilString(parsed.NormalizedDigest),
		"ir_digest": nilString(parsed.IRDigest), "artifact_digest": parsed.ArtifactDigest,
		"created_at": parsed.CreatedAt, "status": parsed.Status,
	}
}
