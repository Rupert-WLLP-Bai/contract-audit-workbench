// File metadata (manifest mirror):
// Purpose: Per-route ownership predicates for the shared service operation contract across cases, knowledge, subjects, admin, contracts, and internal route families.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"strconv"
	"strings"
)

func contractDraftRoute(role string, methods routeMethodSet, parts []string) bool {
	if role != "core" {
		return false
	}
	// Saved views and exports live under a literal ledger namespace so their
	// routes cannot collide with the contract-ID wildcard in ServeMux.
	if len(parts) >= 3 && parts[1] == "ledger" {
		switch {
		case len(parts) == 3 && parts[2] == "views":
			return methods.read || methods.post
		case len(parts) == 4 && parts[2] == "views":
			return methods.post || methods.delete
		case len(parts) == 3 && parts[2] == "exports":
			return methods.post
		case len(parts) == 5 && parts[2] == "exports" && parts[4] == "download":
			return methods.read
		default:
			return false
		}
	}
	if len(parts) == 2 {
		switch parts[1] {
		case "drafts":
			return methods.read
		case "legacy-imports":
			return methods.post
		case "views":
			return methods.read || methods.post
		case "exports":
			return methods.post
		default:
			return methods.read
		}
	}
	if len(parts) == 3 && parts[1] == "views" {
		return methods.delete
	}
	// A POST saved-view replacement collides with POST /contracts/{id}/revisions
	// in Go's ServeMux (neither pattern is more specific). The explicit command
	// suffix keeps both operations addressable without a wildcard dispatcher.
	if len(parts) == 4 && parts[1] == "views" && parts[3] == "replace" {
		return methods.post
	}
	if len(parts) == 4 && parts[1] == "exports" && parts[3] == "download" {
		return methods.read
	}
	if (len(parts) == 3 || len(parts) == 4) && parts[2] == "approval-rounds" {
		return methods.read
	}
	if len(parts) == 5 && parts[2] == "revisions" && parts[4] == "audit-links" {
		return methods.read || methods.post
	}
	if len(parts) == 5 && ((parts[2] == "reminders" && parts[4] == "cancel") ||
		(parts[2] == "acceptances" && parts[4] == "rectifications")) {
		return methods.post
	}
	if len(parts) == 3 {
		switch parts[2] {
		case "reminders", "deliveries", "acceptances":
			return methods.read || methods.post
		case "draft":
			return methods.put
		case "revisions":
			return methods.read || methods.post
		case "revision-diff":
			return methods.read
		case "submissions":
			return methods.post
		case "playbooks":
			return methods.read
		case "signing-checks":
			return methods.post
		case "payments":
			return methods.read
		case "lifecycle-overview", "source-capability":
			return methods.read
		case "assets":
			return methods.read
		case "asset-handovers":
			return methods.post
		case "payment-eligibility-checks":
			return methods.post
		case "registrations", "supplements":
			return methods.read || methods.post
		default:
			return false
		}
	}
	return len(parts) == 4 && parts[2] == "revisions" && methods.read
}

// approvalTaskRoute owns the read views and the decision command. The command
// is registered by the approval module; both share core ownership because both
// re-authorize the contract inside the store transaction.
func approvalTaskRoute(methods routeMethodSet, parts []string) bool {
	switch len(parts) {
	case 1, 2:
		return methods.read
	case 3:
		return (parts[2] == "decisions" || parts[2] == "credentials" || parts[2] == "transfers") && methods.post
	default:
		return false
	}
}

func knowledgeRoute(parts []string) bool {
	return len(parts) == 2 || len(parts) == 4 && parts[2] == "versions"
}

func oidcRoute(parts []string, methods routeMethodSet) bool {
	if len(parts) == 2 && parts[1] == "contexts" {
		return methods.read
	}
	if len(parts) == 3 && parts[1] == "contexts" && parts[2] == "switch" {
		return methods.post
	}
	if len(parts) == 3 && parts[1] == "oidc" && (parts[2] == "login" || parts[2] == "callback") {
		return methods.read
	}
	return len(parts) == 3 && parts[1] == "oidc" && parts[2] == "memberships" && (methods.read || methods.post)
}

func adminRoute(role string, m routeMethodSet, parts []string) bool {
	if role != "core" || len(parts) < 2 {
		return false
	}
	switch parts[1] {
	case "settings", "system-health", "tenant-operations":
		return len(parts) == 2 && m.read
	case "tenant-cost-policy":
		return len(parts) == 2 && (m.read || m.put)
	case "tenant-cost-adjustments":
		return len(parts) == 2 && m.post
	case "tenant-config":
		if len(parts) == 2 {
			return m.read
		}
		return len(parts) == 3 && (parts[2] == "preview" && m.post ||
			(parts[2] == "adoption" || parts[2] == "live-control") && m.put)
	case "jurisdiction":
		return len(parts) == 3 && parts[2] == "operations" && m.read
	case "platform":
		if len(parts) == 3 && parts[2] == "model-money-policy" {
			return m.read || m.put
		}
		if len(parts) < 3 || parts[2] != "tenant-provision-operations" {
			return false
		}
		return len(parts) == 3 && (m.read || m.post) || len(parts) == 4 && m.read ||
			len(parts) == 5 && parts[4] == "step" && m.post
	case "company-policy-sources":
		return len(parts) == 2 && m.read
	case "llm-endpoint":
		return llmEndpointRoute(m, parts[1:])
	case "governed-knowledge":
		return governedKnowledgeRoute(m, parts[1:])
	case "legal-sources":
		return legalSourceAdminRoute(m, parts[1:])
	case "rulepacks":
		return rulePackRoute(m, parts[1:])
	case "contract-workflow":
		if len(parts) == 3 && parts[2] == "templates" {
			return m.post
		}
		return len(parts) == 4 && parts[2] == "roles" && m.put
	}
	return false
}

func llmEndpointRoute(m routeMethodSet, parts []string) bool {
	if len(parts) == 1 {
		return m.read || m.put
	}
	if len(parts) != 2 {
		return false
	}
	switch parts[1] {
	case "probe":
		return m.post
	case "models":
		return m.put
	}
	return false
}

func governedKnowledgeRoute(m routeMethodSet, p []string) bool {
	if len(p) == 1 {
		return m.read || m.post
	}
	if len(p) == 4 && p[2] == "versions" {
		return m.read
	}
	if len(p) == 5 && p[2] == "versions" {
		return governedVersionCommand(m, p[4])
	}
	return len(p) == 3 && p[2] == "history" && m.read
}

func governedVersionCommand(m routeMethodSet, command string) bool {
	return command == "commands" && m.post || (command == "preview" || command == "experience-metrics") && m.read
}

func rulePackRoute(m routeMethodSet, p []string) bool {
	if len(p) == 1 {
		return m.read || m.post
	}
	if len(p) == 4 && p[2] == "versions" {
		return m.read || m.post || m.put
	}
	if len(p) == 5 && p[2] == "versions" {
		return m.post
	}
	if len(p) == 6 && p[2] == "versions" && p[4] == "shadow" {
		return m.read && (p[5] == "samples" || p[5] == "reports")
	}
	if len(p) == 7 && p[2] == "versions" && p[4] == "shadow" && p[5] == "reports" {
		return m.read
	}
	if len(p) == 3 && p[2] == "rollback" {
		return m.post
	}
	return len(p) == 3 && p[2] == "history" && m.read
}

func caseRoute(role string, m routeMethodSet, p []string) bool {
	if len(p) < 2 || p[0] != "cases" {
		return false
	}
	if len(p) == 2 {
		return role == "core" && m.read
	}
	if len(p) < 3 {
		return false
	}
	handler, exists := caseRouteHandlers[p[2]]
	return exists && handler(role, m, p)
}

type caseRouteHandler func(string, routeMethodSet, []string) bool

var caseRouteHandlers = map[string]caseRouteHandler{
	"experience-feedback": experienceFeedbackRoute, "experience-candidates": experienceCandidateRoute,
	"experience-usage": func(role string, m routeMethodSet, p []string) bool {
		return role == "core" && len(p) == 3 && (m.read || m.post)
	},
	"evidence-requests": evidenceRequestHandlerRoute, "profile": profileRoute,
	"clause-proposals": func(role string, m routeMethodSet, p []string) bool {
		return role == "core" && (len(p) == 3 && (m.read || m.post) || len(p) == 5 && m.post && (p[4] == "derived-text" || p[4] == "decisions"))
	},
	"tasks": taskRoute, "relations": relationRoute, "documents": documentRoute,
	"materials":                 materialRoute,
	"subjects":                  caseSubjectRoute,
	"subject-changes":           caseSubjectRoute,
	"subject-sources":           coreReadRoute,
	"company-policy-sources":    coreReadRoute,
	"subject-source-snapshots":  subjectSourceSnapshotRoute,
	"legal-knowledge":           caseLegalKnowledgeRoute,
	"playbooks":                 coreReadRoute,
	"legal-applicability-facts": legalApplicabilityRoute,
	"legal-sources":             caseLegalSourceRoute,
	"service-objects":           serviceObjectRoute,
	"runs":                      caseRunAttemptCitationRoute,
	"review-readiness":          reviewReadinessRoute,
	"object-bindings":           operatorMappingRoute, "object-binding-changes": operatorMappingRoute,
	"external-collection-jobs": operatorCollectionRoute,
	"external-snapshots":       coreReadRoute, "fulfillment-evaluations": fulfillmentRoute,
	"generations": documentPostRoute, "reviews": reviewRoute,
	"members": corePostRoute, "archive": corePostRoute, "support-grants": corePostRoute,
	"remediations": remediationRoute, "reports": reportRoute,
}

func reviewReadinessRoute(role string, m routeMethodSet, p []string) bool {
	return role == "execution" && len(p) == 3 && p[0] == "cases" && p[2] == "review-readiness" && m.read
}

func operatorCollectionRoute(role string, m routeMethodSet, p []string) bool {
	if role != "core" || len(p) < 3 || p[0] != "cases" || p[2] != "external-collection-jobs" {
		return false
	}
	if len(p) == 3 {
		return m.post
	}
	if len(p) == 4 && m.read && p[1] == "{caseID}" && p[3] == "{collectionID}" {
		return true
	}
	return len(p) == 4 && m.read && validCollectionPathID(p[3])
}

func validCollectionPathID(value string) bool {
	if !strings.HasPrefix(value, "col_") || (len(value) != len("col_")+16 && len(value) != len("col_")+32) {
		return false
	}
	for _, c := range value[len("col_"):] {
		if !(c >= '0' && c <= '9') && !(c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func operatorMappingRoute(role string, m routeMethodSet, p []string) bool {
	if role != "core" || len(p) < 3 || p[0] != "cases" {
		return false
	}
	if p[2] == "object-bindings" {
		if len(p) == 3 {
			return m.post
		}
		if len(p) == 5 && p[4] == "changes" {
			return m.post && p[3] != ""
		}
		if len(p) == 6 && p[4] == "changes" && p[5] == "preview" {
			return m.post && p[3] != ""
		}
		return false
	}
	if p[2] == "object-binding-changes" {
		if len(p) == 4 {
			return m.read && p[3] != ""
		}
		if len(p) == 5 && p[4] == "decision" {
			return m.post && p[3] != ""
		}
	}
	return false
}

func caseRunAttemptCitationRoute(role string, m routeMethodSet, p []string) bool {
	return caseLegalCitationRoute(role, m, p) || caseContractCitationRoute(role, m, p)
}

func caseLegalCitationRoute(role string, m routeMethodSet, p []string) bool {
	if role != "execution" || !m.read || len(p) != 8 || p[0] != "cases" || p[2] != "runs" || p[4] != "attempts" || p[6] != "legal-citations" {
		return false
	}
	// OpenAPI ownership checks pass the route template, while the gateway
	// matcher sees concrete IDs. Accept only the exact template or concrete
	// non-empty path values with the immutable citation digest shape.
	if p[1] == "{caseID}" && p[3] == "{runID}" && p[5] == "{attemptID}" && p[7] == "{citationID}" {
		return true
	}
	if p[1] == "" || p[3] == "" || p[5] == "" || len(p[7]) != 64 {
		return false
	}
	for _, c := range p[7] {
		if !(c >= '0' && c <= '9') && !(c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// caseContractCitationRoute owns the read-only reader of one verified business
// agent citation. The evidence identity is generated by the agent runtime, so
// only a non-empty single segment is required; it can never select a different
// run or attempt.
func caseContractCitationRoute(role string, m routeMethodSet, p []string) bool {
	if role != "execution" || !m.read || len(p) != 8 || p[0] != "cases" || p[2] != "runs" || p[4] != "attempts" || p[6] != "contract-citations" {
		return false
	}
	if p[1] == "{caseID}" && p[3] == "{runID}" && p[5] == "{attemptID}" {
		return p[7] == "{evidenceID}"
	}
	return p[1] != "" && p[3] != "" && p[5] != "" && p[7] != ""
}

func serviceObjectRoute(role string, m routeMethodSet, p []string) bool {
	if role != "core" || len(p) < 3 || p[0] != "cases" || p[2] != "service-objects" {
		return false
	}
	if len(p) == 3 {
		return m.read || m.post
	}
	if len(p) == 4 {
		return m.read
	}
	if len(p) == 5 {
		switch p[4] {
		case "versions", "association-candidates":
			return m.read
		case "associations":
			return m.read || m.post
		}
		return false
	}
	if len(p) == 6 && m.read && (p[4] == "versions" || p[4] == "associations") {
		if p[4] == "versions" && p[5] == "{version}" || p[4] == "associations" && p[5] == "{associationVersion}" {
			return true
		}
		version, err := strconv.Atoi(p[5])
		return err == nil && version > 0
	}
	return false
}

func corePostRoute(role string, m routeMethodSet, p []string) bool {
	return role == "core" && len(p) == 3 && m.post
}
func coreReadRoute(role string, m routeMethodSet, p []string) bool {
	return role == "core" && len(p) == 3 && m.read
}
func documentPostRoute(role string, m routeMethodSet, p []string) bool {
	return role == "document" && len(p) == 3 && m.post
}

func materialRoute(role string, m routeMethodSet, p []string) bool {
	if role != "document" {
		return false
	}
	if len(p) == 4 && p[3] == "selection" && m.post {
		return true
	}
	if len(p) == 7 && p[4] == "versions" && p[6] == "parsed-documents" && m.read {
		return true
	}
	return len(p) == 8 && p[4] == "versions" && p[6] == "parsed-documents" && m.read
}

func caseSubjectRoute(role string, m routeMethodSet, p []string) bool {
	if role != "core" || len(p) < 3 {
		return false
	}
	if p[2] == "subjects" {
		return len(p) == 3 && (m.read || m.post) || len(p) == 4 && p[3] == "bind-existing" && m.post
	}
	if p[2] != "subject-changes" {
		return false
	}
	return len(p) == 3 && (m.read || m.post) || len(p) == 4 && m.read ||
		len(p) == 5 && (p[4] == "impact" && m.read || p[4] == "decisions" && m.post)
}

func subjectSourceSnapshotRoute(role string, m routeMethodSet, p []string) bool {
	if role != "core" {
		return false
	}
	return len(p) == 3 && (m.read || m.post) || len(p) == 4 && m.read || len(p) == 5 && p[4] == "verify" && m.post
}

func legalSourceAdminRoute(m routeMethodSet, p []string) bool {
	return len(p) == 2 && p[1] == "imports" && m.post || len(p) == 4 && p[2] == "snapshots" && m.read
}

func caseLegalSourceRoute(role string, m routeMethodSet, p []string) bool {
	return role == "core" && len(p) == 5 && p[3] == "snapshots" && m.read
}

func caseLegalKnowledgeRoute(role string, m routeMethodSet, p []string) bool {
	if role != "core" || !m.read {
		return false
	}
	return len(p) == 3 || len(p) == 6 && p[4] == "versions"
}

func legalApplicabilityRoute(role string, m routeMethodSet, p []string) bool {
	if role != "core" {
		return false
	}
	return len(p) == 3 && m.read || len(p) == 4 && m.put || len(p) == 5 && p[4] == "history" && m.read
}

func subjectRoute(role string, m routeMethodSet, p []string) bool {
	if role != "core" {
		return false
	}
	if len(p) == 1 {
		return m.read || m.post
	}
	return len(p) == 2 && m.read || len(p) == 3 && m.read && (p[2] == "history" || p[2] == "case-links")
}

func experienceFeedbackRoute(role string, m routeMethodSet, p []string) bool {
	return role == "core" && experienceFeedbackPath(m, p)
}

func experienceFeedbackPath(m routeMethodSet, p []string) bool {
	if len(p) == 3 {
		return m.post
	}
	if len(p) == 4 {
		return m.read
	}
	if len(p) == 5 && p[4] == "distillations" {
		return m.post
	}
	return len(p) == 6 && p[4] == "distillations" && m.read
}

func experienceCandidateRoute(role string, m routeMethodSet, p []string) bool {
	return role == "core" && len(p) == 6 && p[4] == "versions" && m.read
}

func evidenceRequestHandlerRoute(role string, m routeMethodSet, p []string) bool {
	return role == "core" && evidenceRequestRoute(m, p)
}
func profileRoute(role string, m routeMethodSet, p []string) bool {
	return role == "core" && len(p) == 3 && m.put
}
func taskRoute(role string, m routeMethodSet, p []string) bool {
	return role == "core" && (len(p) == 3 && m.post || len(p) == 4 && m.put)
}
func relationRoute(role string, m routeMethodSet, p []string) bool {
	return role == "core" && (len(p) == 3 && m.post || len(p) == 4 && m.delete)
}
func documentRoute(role string, m routeMethodSet, p []string) bool {
	return role == "document" && (len(p) == 3 && m.post || len(p) == 5 && ((p[4] == "original" || p[4] == "derived-preview") && m.read || p[4] == "parse" && m.post))
}
func fulfillmentRoute(role string, m routeMethodSet, p []string) bool {
	return role == "core" && (len(p) == 3 && m.post || len(p) == 4 && m.read || len(p) == 5 && p[4] == "impact" && m.read)
}
func remediationRoute(role string, m routeMethodSet, p []string) bool {
	return role == "core" && m.post && (len(p) == 3 || len(p) == 5 && (p[4] == "submit" || p[4] == "verify"))
}
func reportRoute(role string, m routeMethodSet, p []string) bool {
	if len(p) == 5 && p[4] == "evidence-bundle" {
		return role == "document" && m.read
	}
	return role == "core" && (len(p) == 3 && m.post || len(p) == 4 && m.read)
}

func evidenceRequestRoute(m routeMethodSet, p []string) bool {
	return len(p) == 3 && (m.read || m.post) || len(p) == 4 && m.read ||
		len(p) == 5 && (p[4] == "history" && m.read || p[4] == "receipts" && m.post) ||
		len(p) == 7 && p[4] == "receipts" && p[6] == "verify" && m.post
}

func reviewRoute(role string, m routeMethodSet, p []string) bool {
	if len(p) == 7 && p[4] == "attempts" && p[5] != "" && p[6] == "manual-findings" {
		return role == "core" && (m.read || m.post)
	}
	if len(p) == 7 && p[4] == "findings" && p[6] == "decisions" {
		return role == "core" && m.post
	}
	if role != "execution" {
		return false
	}
	return len(p) == 3 && m.post || len(p) == 4 && m.read || len(p) == 5 && reviewAction(p[4], m)
}

func reviewAction(action string, m routeMethodSet) bool {
	return (action == "events" || action == "diagnostics") && m.read ||
		(action == "retry" || action == "cancel") && m.post
}
