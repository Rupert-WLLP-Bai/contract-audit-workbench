// File metadata (manifest mirror):
// Purpose: Projects frozen run snapshot configuration, planner identity, audit records, and shared JSON helpers.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package httpapi

import (
	"encoding/json"

	"contractaudit/internal/agentflow"
	"contractaudit/internal/store"
)

func snapshotJSON(snap store.RunSnapshot) map[string]any {
	ids := make([]any, len(snap.DocumentIDs))
	for i, id := range snap.DocumentIDs {
		ids[i] = id
	}
	if ids == nil {
		ids = []any{}
	}
	out := map[string]any{
		"document_ids": ids, "rule_set_hash": snap.RuleSetHash, "playbook_hash": snap.PlaybookHash,
		"model_ref": nilString(snap.ModelRef), "comparator_ref": nilString(snap.ComparatorRef),
		"adopted_tenant_config": nil,
	}
	if snap.GovernedKnowledge != nil && snap.GovernedKnowledge.AdoptedPlaybook != nil {
		out["adopted_playbook"] = map[string]any{"ref": snap.GovernedKnowledge.AdoptedPlaybook.Ref, "content_unavailable_reason": "source_authorization_required"}
	}
	if snap.AdoptedTenantConfigVersionID != "" && snap.AdoptedTenantConfigDigest != "" {
		out["adopted_tenant_config"] = map[string]string{"version_id": snap.AdoptedTenantConfigVersionID, "digest": snap.AdoptedTenantConfigDigest}
	}
	if snap.ReviewScope != nil {
		out["review_scope"] = snap.ReviewScope
	}
	if len(snap.ParsedDocumentIDs) > 0 {
		parsed := make([]any, len(snap.ParsedDocumentIDs))
		for i, id := range snap.ParsedDocumentIDs {
			parsed[i] = id
		}
		out["parsed_document_ids"] = parsed
	}
	if snap.ParseSelectionHash != "" {
		out["parse_selection_hash"] = snap.ParseSelectionHash
	}
	if snap.ParserConfigurationID != "" {
		out["parser_configuration_id"] = snap.ParserConfigurationID
	}
	if planner := frozenPlannerIdentity(snap); planner != nil {
		out["planner"] = planner
	}
	return out
}

// frozenPlannerIdentity projects the planner configuration frozen at acceptance.
// A payload that does not match the stored configuration id is omitted.
func frozenPlannerIdentity(snap store.RunSnapshot) map[string]any {
	if snap.PlannerConfigurationID == "" || len(snap.PlannerConfiguration) == 0 {
		return nil
	}
	var configuration agentflow.PlannerConfiguration
	if err := json.Unmarshal(snap.PlannerConfiguration, &configuration); err != nil {
		return nil
	}
	if configuration.ConfigurationID == "" || configuration.ConfigurationID != snap.PlannerConfigurationID {
		return nil
	}
	switch configuration.Mode {
	case agentflow.ModeFixedChain, agentflow.ModeDeterministic, agentflow.ModeModelFixture, agentflow.ModeModelLive:
	default:
		return nil
	}
	if configuration.PromptVersion == "" || configuration.SchemaVersion == "" || configuration.RuntimeVersion == "" || configuration.ToolCatalogVersion == "" {
		return nil
	}
	var modelID any
	if configuration.ModelConfigurationID != "" {
		modelID = configuration.ModelConfigurationID
	}
	return map[string]any{
		"mode":                   configuration.Mode,
		"configuration_id":       configuration.ConfigurationID,
		"model_configuration_id": modelID,
		"prompt_version":         configuration.PromptVersion,
		"schema_version":         configuration.SchemaVersion,
		"runtime_version":        configuration.RuntimeVersion,
		"tool_catalog_version":   configuration.ToolCatalogVersion,
		"max_rounds":             configuration.Limits.MaxRounds,
	}
}

func auditJSON(events []store.AuditRecord) []any {
	out := make([]any, len(events))
	for i, event := range events {
		corr := make([]any, len(event.CorrelationIDs))
		for j, id := range event.CorrelationIDs {
			corr[j] = id
		}
		if corr == nil {
			corr = []any{}
		}
		out[i] = map[string]any{
			"event_id": event.EventID, "run_id": event.RunID, "actor": event.Actor, "seq": event.Seq,
			"event_type": event.EventType, "prev_hash": event.PrevHash, "hash": event.Hash,
			"correlation_ids": corr,
		}
	}
	return out
}

func nilString(value string) any {
	if value == "" {
		return nil
	}
	return value
}
