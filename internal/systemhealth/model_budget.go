// File metadata (manifest mirror):
// Purpose: ModelBudgetCapacity describes limits enforced by the gateway's PG ledger. Related `systemhealth` operations include ModelGatewayBaseURLFromEnv, FetchModelBudgetGatewayStatus.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-01
// Updated: 2026-11-01
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

package systemhealth

import (
	"context"
	"net/http"
	"os"

	"contractaudit/internal/platform/modelbudget"
)

func ModelGatewayBaseURLFromEnv() string {
	return gatewayBaseURL(os.Getenv("MODEL_GATEWAY_URL"))
}

func FetchModelBudgetGatewayStatus(ctx context.Context, endpoint string) (modelbudget.GatewayStatus, bool) {
	endpoint = gatewayBaseURL(endpoint)
	if endpoint == "" {
		return modelbudget.GatewayStatus{}, false
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"/health/model-budget", nil)
	if err != nil {
		return modelbudget.GatewayStatus{}, false
	}
	var status modelbudget.GatewayStatus
	if err := getJSON(endpointClient, request, &status); err != nil {
		return modelbudget.GatewayStatus{}, false
	}
	if status.SchemaVersion != modelbudget.SchemaVersion || len(status.Revision) != 64 || status.WindowSeconds != modelbudget.WindowSeconds ||
		status.Tenant.MaxInFlight < 1 || status.Tenant.CallsPerMinute < 1 || status.Tenant.TokensPerMinute < 1 ||
		status.Global.MaxInFlight < 1 || status.Global.CallsPerMinute < 1 || status.Global.TokensPerMinute < 1 {
		return modelbudget.GatewayStatus{}, false
	}
	return status, true
}
