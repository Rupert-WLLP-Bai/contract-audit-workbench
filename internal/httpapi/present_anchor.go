// File metadata (manifest mirror):
// Purpose: Projects finding evidence and anchors, verifying frozen-source identity and text location before presenting them as located.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"contractaudit/internal/docir"
	"contractaudit/internal/store"
)

func anchorDocument(anchor store.Anchor, docs map[string]store.Interpreted) store.Interpreted {
	if anchor.ParsedDocumentID != "" {
		return docs["parsed:"+anchor.ParsedDocumentID]
	}
	return docs[anchor.DocumentID]
}

func findingJSON(finding store.Finding, decisions []store.Decision, docs map[string]store.Interpreted, mark string) map[string]any {
	evidence := make([]any, len(finding.Anchors))
	for i, anchor := range finding.Anchors {
		evidence[i] = anchorJSON(anchor, anchorDocument(anchor, docs))
	}
	history := make([]any, len(decisions))
	for i, decision := range decisions {
		history[i] = map[string]any{
			"id": decision.ID, "action": decision.Action, "reason": decision.Reason,
			"actor": decision.ActorName, "decided_at": decision.CreatedAt,
			"old_disposition": decision.OldDisposition, "new_disposition": decision.NewDisposition,
		}
	}
	return map[string]any{
		"id": finding.ID, "origin": finding.Origin, "domain": finding.Domain, "claim": finding.Claim,
		"relation": finding.Relation, "confidence": nil, "evidence": evidence,
		"severity": finding.Severity, "severity_source": finding.SeveritySource,
		"disposition_suggestion": nilString(finding.DispositionSuggestion),
		"unverified_reason":      nilString(finding.UnverifiedReason), "version": finding.Version,
		"decisions": history, "revision_mark": nilString(mark),
	}
}

func anchorJSON(anchor store.Anchor, doc store.Interpreted) map[string]any {
	out := map[string]any{
		"id": anchor.ID, "document_version_id": anchor.DocumentID, "quote": anchor.Quote,
		"status": anchor.Status, "page": nil, "text_offset": nil, "bbox": nil, "element_id": nil,
		"mismatch_reason":    nilString(anchor.Reason),
		"parsed_document_id": nilString(anchor.ParsedDocumentID),
	}
	if anchor.Status != "located" {
		if anchor.Reason == "" {
			out["mismatch_reason"] = "找不到对应来源，不能把这条引用当成已验证证据。"
		}
		if anchor.Status != "missing" && anchor.Status != "unlocatable" {
			out["status"] = "unlocatable"
		}
		return out
	}
	if !anchorMatchesFrozenIdentity(anchor, doc) {
		return markAnchorUnlocatable(out, anchor, "引用对应的解析版本与本次审查原文不一致，无法在正文中标出。", false)
	}
	page, hasPage, element, located := locateFrozenAnchor(anchor, doc)
	if !located {
		return markAnchorUnlocatable(out, anchor, "定位坐标与当前正文不一致，未在正文中高亮。", true)
	}
	out["status"] = "located"
	out["text_offset"] = map[string]int{"start": anchor.Start, "end": anchor.End}
	out["mismatch_reason"] = nil
	if element != "" {
		out["element_id"] = element
	}
	if hasPage {
		out["page"] = page
	}
	return out
}

func anchorMatchesFrozenIdentity(anchor store.Anchor, doc store.Interpreted) bool {
	if anchor.DocumentID != doc.Document.ID {
		return false
	}
	if anchor.ParsedDocumentID != "" {
		parsed := doc.ParsedDocument
		if parsed == nil || parsed.ID != anchor.ParsedDocumentID || parsed.DocumentID != anchor.DocumentID ||
			parsed.Status != "ready" || parsed.OriginalDigest != doc.Document.Digest ||
			anchor.NormalizedDigest == "" || parsed.NormalizedDigest != anchor.NormalizedDigest {
			return false
		}
	}
	return anchor.NormalizedDigest == "" || anchor.NormalizedDigest == doc.IR.NormalizedDigest
}

func locateFrozenAnchor(anchor store.Anchor, doc store.Interpreted) (int, bool, string, bool) {
	quote, ok := docir.Slice(doc.Text, anchor.Start, anchor.End)
	if !doc.Ready || !ok || quote != anchor.Quote {
		return 0, false, "", false
	}
	element := doc.IR.ElementAt(anchor.Start, anchor.End)
	if anchor.ElementID != "" && element != "" && anchor.ElementID != element {
		return 0, false, "", false
	}
	page, hasPage := doc.IR.PageAt(anchor.Start, anchor.End)
	if anchor.Page != nil && (!hasPage || *anchor.Page != page) {
		return 0, false, "", false
	}
	return page, hasPage, element, true
}

func markAnchorUnlocatable(out map[string]any, anchor store.Anchor, reason string, includeQuote bool) map[string]any {
	out["status"] = "unlocatable"
	out["mismatch_reason"] = reason
	if includeQuote {
		out["quote"] = anchor.Quote
	}
	return out
}
