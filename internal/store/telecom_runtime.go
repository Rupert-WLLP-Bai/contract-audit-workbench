// File metadata (manifest mirror):
// Purpose: validateCloudPolicyBindings requires a frozen, published policy source for every mandatory cloud rule. The identity uses the display version in the RulePack and the… Related `store` operations include capabilitiesForCase, capabilitiesForSnapshot, isTelecomDedicatedLineCase, isCloudServicesCase.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-30
// Revision: r6
// Copyright: See LICENSE
// End file metadata.

package store

import "contractaudit/internal/telecom"

const (
	cloudBandwidthRule = "CLOUD-TECH-BW-001"
	cloudSLARule       = "CLOUD-TECH-SLA-001"
	cloudAdvanceRule   = "CLOUD-COM-ADV-001"
)

type governedCapability struct {
	ruleID, capabilityID, domain, version string
	mandatory                             bool
}

var telecomCapabilities = []governedCapability{
	{ruleID: telecom.DedicatedLineBandwidthRuleID, capabilityID: telecom.DedicatedLineBandwidthCapabilityID, domain: "technical", mandatory: true},
	{ruleID: telecom.DedicatedLineAvailabilityRuleID, capabilityID: telecom.DedicatedLineAvailabilityCapabilityID, domain: "technical", mandatory: true},
	{ruleID: telecom.AdvancePaymentCeilingRuleID, capabilityID: telecom.AdvancePaymentCeilingCapabilityID, domain: "commercial", mandatory: true},
}

var cloudCapabilities = []governedCapability{
	{ruleID: cloudBandwidthRule, capabilityID: "cloud_services.minimum_bandwidth", domain: "technical", mandatory: true},
	{ruleID: cloudSLARule, capabilityID: "cloud_services.monthly_availability", domain: "technical", mandatory: true},
	{ruleID: cloudAdvanceRule, capabilityID: "cloud_services.advance_payment_ceiling", domain: "commercial", mandatory: true},
}

type telecomSourceKey struct {
	id      string
	version string
}

type telecomReviewOutput struct {
	evaluations []ConstraintEval
	findings    []Finding
}

func isTelecomDedicatedLineCase(item Case) bool {
	return item.BusinessLine == "ENT" && item.Scenario == "telecom_dedicated_line"
}

func isCloudServicesCase(item Case) bool {
	return item.BusinessLine == "ENT" && item.Scenario == "cloud_services" && item.ContractType == "service"
}

func isDeclaredReviewCase(item Case) bool {
	if item.BusinessLine == "" || item.Scenario == "" || item.ContractType == "" ||
		item.BusinessLine == "unspecified" || item.Scenario == "unspecified" {
		return false
	}
	if isTelecomDedicatedLineCase(item) {
		switch item.ContractType {
		case "service", "procurement_ict", "network_engineering", "unspecified":
			return false
		default:
			return true
		}
	}
	return !(item.BusinessLine == "ENT" && item.Scenario == "cloud_services")
}

func isGovernedReviewCase(item Case) bool {
	return isTelecomDedicatedLineCase(item) || isCloudServicesCase(item) || isDeclaredReviewCase(item)
}
