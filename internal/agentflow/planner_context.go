// File metadata (manifest mirror):
// Purpose: The caller is responsible for authorization, publication, applicability and withdrawal checks on the frozen list. This validation only checks its shape and revalidates supplied… Related `agentflow` operations include validatePlannerContext, validPlannerContextCounts, validateKnowledgeReferences, validKnowledgeReference.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-28
// Updated: 2026-11-27
// Revision: r3
// Copyright: See LICENSE
// End file metadata.

package agentflow

const (
	maxContextReferences            = 128
	MaxKnowledgeRecords             = 4096
	PlannerKnowledgeReferenceBudget = 32
	PlannerKnowledgeFieldBytes      = 512
	maxPlannerReferences            = PlannerKnowledgeReferenceBudget
	maxPlannerFacts                 = 32
	maxPlannerObservations          = 64
	maxContextFieldBytes            = 16 << 10
	AdoptedPlaybookFieldBytes       = maxContextFieldBytes
	maxPlannerFieldBytes            = PlannerKnowledgeFieldBytes
	maxPlannerValueBytes            = 256
	maxObservationIDs               = 32
)
