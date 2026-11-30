// File metadata (manifest mirror):
// Purpose: Exercises the `toolgateway` package behavior through TestProtocolBoundaryRejectsHTTPTransportAmbiguity, TestProtocolBoundaryParsesSplitAcceptAndEncodedToolName, TestProtocolBoundaryRejectsMissingRepeatedAndMalformedMirrors, TestProtocolBoundaryRejectsMalformedContainersAndNestedAmbiguity, TestProtocolBoundaryValidatesEnvelopeTypesAndPreservesOnlyValidIDs; these checks pin observable state, error handling, or wire/database compatibility for this module. Test cases include valid id , matching credentials, canonical origin and all permitted headers, bounded .
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-28
// Revision: r2
// Copyright: See LICENSE
// End file metadata.

package toolgateway

import (
	"contractaudit/internal/accounts"
	"contractaudit/internal/toolcontract"
)

func (b *protocolBoundaryBackend) ReadToolEvidence(user accounts.User, caseID, runID, attemptID string) (toolcontract.FrozenWorkspace, error) {
	if b.workspaceRead != nil {
		b.workspaceCalls++
		return b.workspaceRead(b.workspaceCalls)
	}
	return b.gatewayFakeStore.ReadToolEvidence(user, caseID, runID, attemptID)
}

func (b *protocolRecheckBudgetBackend) ReadToolEvidence(user accounts.User, caseID, runID, attemptID string) (toolcontract.FrozenWorkspace, error) {
	workspace, err := b.gatewayFakeStore.ReadToolEvidence(user, caseID, runID, attemptID)
	if b.workspaceCalls == 2 && b.recheckErr != nil {
		return toolcontract.FrozenWorkspace{}, b.recheckErr
	}
	return workspace, err
}
