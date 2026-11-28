// File metadata (manifest mirror):
// Purpose: Defines shared Platform DTOs for tenant provisioning, operating projections, and monetary model budgets.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-28
// Updated: 2026-11-28
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

// Package administration owns shared inputs and read projections for tenant administration.
package administration

// TenantProvisionOperation is the durable, operator-visible record for one
// tenant onboarding or recovery attempt. Step state is a receipt, not proof
// that an external system performed the claimed action.
type TenantProvisionOperation struct {
	ID                     string                    `json:"operation_id"`
	TenantID               string                    `json:"tenant_id"`
	Kind                   string                    `json:"kind"`
	Status                 string                    `json:"status"`
	CurrentStep            string                    `json:"current_step"`
	PayloadSHA256          string                    `json:"payload_sha256"`
	Revision               string                    `json:"revision"`
	ReconciliationRequired bool                      `json:"reconciliation_required"`
	Steps                  []TenantProvisionStepView `json:"steps"`
	CreatedAt              string                    `json:"created_at"`
	UpdatedAt              string                    `json:"updated_at"`
}

type TenantProvisionStepView struct {
	Name          string  `json:"name"`
	State         string  `json:"state"`
	ReceiptSHA256 *string `json:"receipt_sha256"`
	UpdatedAt     *string `json:"updated_at"`
}

type TenantProvisionOperationsView struct {
	SchemaVersion string                     `json:"schema_version"`
	Operations    []TenantProvisionOperation `json:"operations"`
	NextCursor    *string                    `json:"next_cursor"`
}

// TenantProvisionInput is explicit desired state. Principal identifiers must
// already resolve through the trusted identity directory; the API never
// creates credentials or passwords.
type TenantProvisionInput struct {
	IdempotencyKey      string `json:"idempotency_key"`
	Kind                string `json:"kind"`
	TenantID            string `json:"tenant_id"`
	TenantName          string `json:"tenant_name"`
	JurisdictionID      string `json:"jurisdiction_id"`
	AdminPrincipalID    string `json:"admin_principal_id"`
	AdminOrgUnitID      string `json:"admin_org_unit_id"`
	AdminOrgUnitName    string `json:"admin_org_unit_name"`
	TenantConfigVersion string `json:"tenant_config_version"`
}

type TenantProvisionOperationResult struct {
	SchemaVersion string                   `json:"schema_version"`
	Operation     TenantProvisionOperation `json:"operation"`
}

type TenantProvisionStepInput struct {
	ExpectedRevision string  `json:"expected_revision"`
	State            string  `json:"state"`
	ReceiptSHA256    *string `json:"receipt_sha256"`
	Reconciliation   string  `json:"reconciliation"`
}

type JurisdictionOperationsView struct {
	SchemaVersion        string                          `json:"schema_version"`
	ObservedAt           string                          `json:"observed_at"`
	WatermarkKind        string                          `json:"watermark_kind"`
	Watermark            *string                         `json:"watermark"`
	Projection           string                          `json:"projection_state"`
	SourceSnapshotToken  *string                         `json:"source_snapshot_token"`
	BuiltAt              *string                         `json:"built_at"`
	DirtySince           *string                         `json:"dirty_since"`
	ProjectionAgeSeconds *int64                          `json:"projection_age_seconds"`
	FromDate             string                          `json:"from_date"`
	ToDate               string                          `json:"to_date"`
	Jurisdictions        []JurisdictionOperationsSummary `json:"jurisdictions"`
}

type JurisdictionOperationsSummary struct {
	JurisdictionID string                    `json:"jurisdiction_id"`
	Tenants        []TenantOperationsSummary `json:"tenants"`
	Totals         OperationsMetricSummary   `json:"totals"`
}

type TenantOperationsSummary struct {
	TenantID   string                  `json:"tenant_id"`
	TenantName string                  `json:"tenant_name"`
	Status     string                  `json:"status"`
	Metrics    OperationsMetricSummary `json:"metrics"`
}

type OperationsMetricSummary struct {
	CasesCreated      *string              `json:"cases_created"`
	RunsCompleted     *string              `json:"runs_completed"`
	AttemptsCompleted *string              `json:"attempts_completed"`
	Money             *OperationsCostView  `json:"money"`
	LogicalQuota      *OperationsQuotaView `json:"logical_quota"`
	SharedPool        *OperationsPoolView  `json:"shared_pool"`
}

type OperationsCostView struct {
	Currency         string  `json:"currency"`
	MinorUnitScale   int     `json:"minor_unit_scale"`
	Known            bool    `json:"known"`
	SettledMinor     *string `json:"settled_minor"`
	UnknownHoldMinor *string `json:"unknown_hold_minor"`
}

type OperationsQuotaView struct {
	PeriodBasis       string  `json:"period_basis"`
	Calls             *string `json:"calls"`
	ReservedTokens    *string `json:"reserved_tokens"`
	UnknownUsageCalls *string `json:"unknown_usage_calls"`
}

type OperationsPoolView struct {
	Attribution string  `json:"attribution"`
	Capacity    *string `json:"capacity"`
	InUse       *string `json:"in_use"`
}

type TenantMoneyWindow struct {
	PeriodKey        string  `json:"period_key"`
	LimitMinor       *string `json:"limit_minor"`
	ReservedMinor    string  `json:"reserved_minor"`
	SettledMinor     string  `json:"settled_minor"`
	UnknownHoldMinor string  `json:"unknown_hold_minor"`
	ExposureMinor    string  `json:"exposure_minor"`
}

type TenantMoneyPolicy struct {
	SchemaVersion string            `json:"schema_version"`
	TenantID      string            `json:"tenant_id"`
	Revision      string            `json:"revision"`
	Configured    bool              `json:"configured"`
	Currency      string            `json:"currency"`
	MinorScale    int               `json:"minor_unit_scale"`
	Timezone      string            `json:"timezone"`
	PriceState    string            `json:"price_state"`
	DayLimit      *string           `json:"day_limit_minor"`
	MonthLimit    *string           `json:"month_limit_minor"`
	Day           TenantMoneyWindow `json:"day"`
	Month         TenantMoneyWindow `json:"month"`
}

type TrustedModelPriceInput struct {
	ProviderConfigID string `json:"provider_config_id"`
	ModelRef         string `json:"model_ref"`
	InputRate        string `json:"input_micro_usd_per_million"`
	OutputRate       string `json:"output_micro_usd_per_million"`
}

type PlatformMoneyPolicyInput struct {
	ExpectedRevision string                   `json:"expected_revision"`
	GlobalDayLimit   *string                  `json:"global_day_limit_minor"`
	GlobalMonthLimit *string                  `json:"global_month_limit_minor"`
	Prices           []TrustedModelPriceInput `json:"prices"`
}

type PlatformMoneyPolicyResult struct {
	SchemaVersion string `json:"schema_version"`
	Revision      string `json:"revision"`
	PricesAdded   int    `json:"prices_added"`
}

type PlatformMoneyPolicyView struct {
	SchemaVersion    string  `json:"schema_version"`
	Revision         string  `json:"revision"`
	GlobalDayLimit   *string `json:"global_day_limit_minor"`
	GlobalMonthLimit *string `json:"global_month_limit_minor"`
	PriceSnapshots   string  `json:"price_snapshot_count"`
}

type TenantMoneyAdjustmentInput struct {
	LeaseID        string `json:"lease_id"`
	Kind           string `json:"kind"`
	AmountMinor    string `json:"amount_minor"`
	IdempotencyKey string `json:"idempotency_key"`
	Reason         string `json:"reason"`
}

type TenantMoneyAdjustmentResult struct {
	EventID     string `json:"event_id"`
	LeaseID     string `json:"lease_id"`
	Kind        string `json:"kind"`
	AmountMinor string `json:"amount_minor"`
}

type TenantMoneyPolicyInput struct {
	ExpectedRevision string  `json:"expected_revision"`
	DayLimitMinor    *string `json:"day_limit_minor" openapi:"{\"nullable\":true}"`
	MonthLimitMinor  *string `json:"month_limit_minor" openapi:"{\"nullable\":true}"`
}
