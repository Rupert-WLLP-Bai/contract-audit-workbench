// File metadata (manifest mirror):
// Purpose: Tool observation recording, building and clipping for the planner input.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package agentflow

import "slices"

func (state *execution) recordToolObservations(call Call, callID string, findings []Finding) {
	for _, finding := range findings {
		if len(state.toolObservations) == maxPlannerObservations {
			state.omittedObservations++
			continue
		}
		state.toolObservations = append(state.toolObservations, buildToolObservation(state.round, call, callID, finding))
	}
}

func buildToolObservation(round int, call Call, callID string, finding Finding) ToolObservation {
	summary, clipped := clipPlannerField(finding.Summary, maxPlannerFieldBytes)
	observation := ToolObservation{Round: round, CallID: callID, GapID: call.GapID, ToolID: call.ToolID,
		Relation: finding.Relation, ReasonCode: finding.ReasonCode, Summary: summary,
		ClaimStatus: "tool_reported_not_independently_verified", FactIDs: []string{}, EvidenceIDs: []string{}, Truncated: clipped}
	appendObservationFacts(&observation, finding.Facts)
	appendObservationEvidence(&observation, finding.Citations)
	return observation
}

func appendObservationFacts(observation *ToolObservation, facts []SemanticFact) {
	for _, fact := range facts {
		if len(observation.FactIDs) == maxObservationIDs {
			observation.Truncated = true
			return
		}
		observation.FactIDs = append(observation.FactIDs, fact.ID)
	}
}

func appendObservationEvidence(observation *ToolObservation, citations []Citation) {
	for _, citation := range citations {
		if slices.Contains(observation.EvidenceIDs, citation.EvidenceID) {
			continue
		}
		if len(observation.EvidenceIDs) == maxObservationIDs {
			observation.Truncated = true
			return
		}
		observation.EvidenceIDs = append(observation.EvidenceIDs, citation.EvidenceID)
	}
}

// Page and element locations require a frozen document IR mapping. This runtime
// receives normalized text only, so it retains text offsets but cannot attest
// source-page or element metadata returned by a tool.
func clearUnverifiedLocations(findings []Finding) {
	for i := range findings {
		for j := range findings[i].Citations {
			findings[i].Citations[j].Page = nil
			findings[i].Citations[j].ElementID = ""
		}
		for j := range findings[i].Facts {
			findings[i].Facts[j].Citation.Page = nil
			findings[i].Facts[j].Citation.ElementID = ""
		}
	}
}
