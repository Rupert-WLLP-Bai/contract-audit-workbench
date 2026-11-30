// File metadata (manifest mirror):
// Purpose: Provides functional test helpers for publishing and managing synthetic governed rule packs and policy versions.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-30
// Updated: 2026-11-30
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

import { apiURL, body, coreCommandHeaders, expect, type APIRequestContext } from "./helpers";
import {
  parseRulePackDetail,
  type RulePackDetail,
  type RulePackManifestInput,
} from "../../src/api/rulepacks";
import {
  parseKnowledgeVersion,
  type KnowledgeContent,
  type KnowledgeVersion,
} from "../../src/api/governed-knowledge";

const ENT = { business_line: "ENT", scenario: "telecom_dedicated_line", contract_type: "service" };
const POLICY_STATEMENTS = [
  { ruleID: "ENT-TECH-BW-001", quote: "带宽不低于100 Mbit/s", suffix: "" },
  {
    ruleID: "ENT-TECH-SLA-001",
    quote: "月可用率不低于99.9%",
    suffix:
      "，统计周期为自然月，时区Asia/Shanghai，公历gregorian，故障口径all_service_unavailability，无排除项",
  },
  { ruleID: "ENT-COM-ADV-001", quote: "预付款比例不超过1/3", suffix: "，预付款以合同总额为基础" },
] as const;
type Rule = RulePackManifestInput["rules"][number];

function rule(
  ruleID: string,
  domain: string,
  capabilityID: string,
  comparator: Rule["comparator"],
  threshold: Rule["threshold"],
  fact: Rule["required_fact"],
  tenant: string,
  authorityID: string,
  authorityVersion: string,
): Rule {
  return {
    rule_id: ruleID,
    version: "1",
    domain,
    capability_id: capabilityID,
    mandatory: true,
    business_scope: ENT,
    tenant_id: tenant,
    comparator,
    threshold,
    required_fact: fact,
    authority_sources: [{ id: authorityID, version: authorityVersion, kind: "internal_policy" }],
  };
}

function manifest(
  id: string,
  version: string,
  tenant: string,
  authorityID: string,
  authorityVersion: string,
): RulePackManifestInput {
  return {
    schema_version: "rulepack/v1",
    id,
    version,
    tenant_id: tenant,
    effective_from: "2020-01-01T00:00:00Z",
    effective_until: "2100-01-01T00:00:00Z",
    rules: [
      rule(
        "ENT-TECH-BW-001",
        "technical",
        "dedicated_line.minimum_bandwidth",
        "minimum_bandwidth",
        { value: "100", unit: "Mbit/s" },
        {
          dimension: "minimum_bandwidth",
          source_roles: ["draft_contract"],
          object_required: true,
          unit_family: "bandwidth_decimal",
          exclusions: null,
        },
        tenant,
        authorityID,
        authorityVersion,
      ),
      rule(
        "ENT-TECH-SLA-001",
        "technical",
        "dedicated_line.monthly_availability",
        "monthly_sla",
        { value: "99.9", unit: "percent" },
        {
          dimension: "monthly_availability",
          source_roles: ["draft_contract"],
          object_required: true,
          unit_family: "percentage",
          measurement_window: "calendar_month",
          time_zone: "Asia/Shanghai",
          calendar: "gregorian",
          outage_definition: "all_service_unavailability",
          exclusions: [],
        },
        tenant,
        authorityID,
        authorityVersion,
      ),
      rule(
        "ENT-COM-ADV-001",
        "commercial",
        "payment.advance_ratio.ceiling",
        "advance_payment_ceiling",
        { value: "1/3", unit: "ratio", basis: "contract_total" },
        {
          dimension: "advance_payment_ratio",
          source_roles: ["draft_contract"],
          object_required: true,
          unit_family: "ratio",
          basis: "contract_total",
          exclusions: null,
        },
        tenant,
        authorityID,
        authorityVersion,
      ),
    ],
  };
}

function policyContent(pack: RulePackDetail, knowledgeID: string, title: string): KnowledgeContent {
  let bodyText = "";
  const spans: { rule_id: string; start: number; end: number; quote: string }[] = [];
  for (const statement of POLICY_STATEMENTS) {
    const start = Array.from(bodyText).length;
    bodyText += statement.quote + statement.suffix + "。";
    spans.push({
      rule_id: statement.ruleID,
      start,
      end: start + Array.from(statement.quote).length,
      quote: statement.quote,
    });
  }
  const summary = pack.pack;
  return {
    knowledge_id: knowledgeID,
    version: "1",
    kind: "policy",
    title,
    body: bodyText,
    summary: "核验带宽、可用率和预付款比例",
    source_type: "reference",
    source_reference: "功能验收政策来源",
    scope: ENT,
    valid_from: "2020-01-01T00:00:00Z",
    valid_until: "2100-01-01T00:00:00Z",
    applicability: null,
    exclusions: null,
    binding: {
      pack_id: summary.id,
      pack_version: summary.version,
      pack_content_hash: summary.content_hash,
      pack_snapshot_digest: summary.snapshot_sha256,
      compiler_ref: "governed-rulepack/v1",
      extraction_compiler_ref: "governed-policy-threshold/v1",
      rule_ids: POLICY_STATEMENTS.map((statement) => statement.ruleID),
      source_spans: spans,
      candidate_diff: "规则差异已审阅",
      validation_evidence: "规则包校验通过",
    },
  };
}

export async function publishPack(
  api: APIRequestContext,
  packID: string,
  authorityID: string,
  tenant: string,
  stamp: number,
): Promise<RulePackDetail> {
  const base = `${apiURL}/api/admin/rulepacks/${encodeURIComponent(packID)}/versions/1`;
  const created = parseRulePackDetail(
    await body(
      await api.post(`${apiURL}/api/admin/rulepacks`, {
        headers: await coreCommandHeaders(api, "admin"),
        data: { manifest: manifest(packID, "1", tenant, authorityID, "1") },
      }),
      201,
    ),
  );
  const validated = parseRulePackDetail(
    await body(
      await api.post(`${base}/validate`, {
        headers: await coreCommandHeaders(api, "admin"),
        data: { expected_revision: created.pack.revision },
      }),
      200,
    ),
  );
  const approved = parseRulePackDetail(
    await body(
      await api.post(`${base}/approve`, {
        headers: await coreCommandHeaders(api, "admin"),
        data: {
          expected_revision: validated.pack.revision,
          expected_content_hash: validated.pack.content_hash,
        },
      }),
      200,
    ),
  );
  const published = parseRulePackDetail(
    await body(
      await api.post(`${base}/publish`, {
        data: {
          expected_revision: approved.pack.revision,
          expected_pointer_revision: approved.pack.active_pointer_revision,
        },
        headers: {
          ...(await coreCommandHeaders(api, "admin")),
          "Idempotency-Key": `rulepack-publish-${packID}-${stamp}`,
        },
      }),
      200,
    ),
  );
  expect(validated.pack.status).toBe("validated");
  expect(approved.pack.status).toBe("approved");
  expect(published.pack.status).toBe("published");
  expect(published.pack.is_active).toBe(true);
  return published;
}

export async function createPolicy(
  api: APIRequestContext,
  pack: RulePackDetail,
  knowledgeID: string,
  title: string,
): Promise<KnowledgeVersion> {
  const created = parseKnowledgeVersion(
    await body(
      await api.post(`${apiURL}/api/admin/governed-knowledge`, {
        data: { content: policyContent(pack, knowledgeID, title) },
        headers: {
          ...(await coreCommandHeaders(api, "admin")),
          "Idempotency-Key": `knowledge-create-${knowledgeID}`,
        },
      }),
      201,
    ),
  );
  expect(created.ref.knowledge_id).toBe(knowledgeID);
  expect(created.status).toBe("draft");
  return created;
}

export async function advancePolicy(
  api: APIRequestContext,
  created: KnowledgeVersion,
  actions: readonly string[],
  prefix: string,
): Promise<KnowledgeVersion> {
  const statuses: Record<string, string> = {
    submit: "submitted",
    validate: "validated",
    approve: "approved",
    publish: "published",
  };
  const path = `${apiURL}/api/admin/governed-knowledge/${encodeURIComponent(created.ref.knowledge_id)}/versions/${encodeURIComponent(created.ref.version_id)}/commands`;
  let current = created;
  for (const action of actions) {
    const response = await api.post(path, {
      data: {
        action,
        expected_revision: current.revision,
        expected_content_sha256: created.ref.content_sha256,
        expected_pointer_revision: current.pointer_revision,
        reason: `${prefix} ${action} 依据`,
      },
      headers: {
        ...(await coreCommandHeaders(api, "admin")),
        "Idempotency-Key": `${prefix}-${action}`,
      },
    });
    const raw = await response.text();
    expect(response.status(), `${response.url()}: ${raw}`).toBe(200);
    current = parseKnowledgeVersion(JSON.parse(raw));
    expect(current.status).toBe(statuses[action]);
  }
  return current;
}
