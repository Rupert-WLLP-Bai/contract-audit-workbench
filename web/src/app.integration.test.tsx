// File metadata (manifest mirror):
// Purpose: Checks authorized routes, exact frozen sources, lifecycle and API effects, including review drawer navigation and leave protection for unsaved supplements.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-28
// Revision: r20
// Copyright: See LICENSE
// End file metadata.

import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { chooseOption, renderWithAntd as render } from "./test/antd";
import { onlineManager, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { clearAllDecisionDrafts } from "./hooks/decision-drafts";
import {
  clearAllEvidenceDrafts,
  evidenceDraftScope,
  hasEvidenceDraft,
  readEvidenceDraft,
} from "./features/review/evidence-request-drafts";
import { actorReadContextKey } from "./domain/actor-read-context";
import { captureCommandContext, sessionIdentityFor } from "./api/http";
import { queryKeys } from "./api/queries";
import { workbenchSnapshotKey } from "./api/workbench-queries";
import { revalidateSessionContext } from "./features/session/session-mutations";
import { AdminApp } from "./admin-app";
import { App } from "./app";
import type { WireSchemas } from "./api/wire.generated";
import type {
  Actor,
  CaseDetail,
  ConstraintEvaluation,
  ExecutionAttempt,
  Finding,
  MaterialProjection,
  Remediation,
  ReviewDocument,
  ReviewWorkspace,
  RevisionComparison,
  WorkbenchTask,
} from "./api/types";
// These tests exercise actual routing, fetch adapters, response parsing, query
// invalidation and page interactions. The HTTP service is a stateful fixture;
// database/rule correctness and real browser behavior are separate test layers.
const at = "2026-10-21T06:00:00Z";
const text = "质保期为36个月。";
const singleContractScope = {
  id: "single_contract_precheck",
  rule_set_id: "single-contract-precheck",
  rule_set_version: "1",
  rule_set_hash: "51676a95611b6e1bf4c30fc50be82e1d493528f34b89f3ece9dbb5aa6c291596",
};
function prepareFrozenInputs(review: ReviewWorkspace) {
  for (const document of review.documents) document.parsed_document_id = `parse-${document.id}`;
  review.execution!.attempt.parsed_document_ids = review.documents.map(
    (document) => document.parsed_document_id!,
  );
}
function markModelTimeout(review: ReviewWorkspace) {
  prepareFrozenInputs(review);
  review.execution!.attempt.outcome = {
    reason: "transient_failure",
    agent_stage: "unknown",
    retry_cause: "model_timeout",
  };
}
function markLimitedPrecheck(review: ReviewWorkspace, agentStage = "skipped") {
  const attempt = review.execution!.attempt;
  const primary = review.documents.find((item) => item.role === "draft_contract")!;
  primary.parsed_document_id = "parse-contract";
  attempt.parsed_document_ids = ["parse-contract"];
  attempt.review_scope = singleContractScope;
  attempt.outcome = { reason: "scope_limited", agent_stage: agentStage, retry_cause: "none" };
  review.snapshot!.review_scope = singleContractScope;
  review.evaluations = [
    evaluation({
      domain: "payment_sum",
      relation: "insufficient",
      rule_id: "single-payment-sum-v1",
      rule_version: "single-payment-sum-v1",
      capability_id: "single_contract.payment_sum",
      reason: "需人工核对付款原文",
    }),
  ];
}
type Audience = "client" | "admin";
type Membership = Omit<WireSchemas["MembershipChoice"], "role"> & {
  role: WireSchemas["Actor"]["role"];
};
const defaultMembershipId = "11111111-1111-4111-8111-111111111111";
const otherMembershipId = "22222222-2222-4222-8222-222222222222";
function doc(id: string, role: string, extra: Partial<ReviewDocument> = {}): ReviewDocument {
  return {
    id,
    role,
    filename: `${id}.txt`,
    media_type: "text/plain",
    digest: "abc123456789",
    size: 24,
    parse_status: "ready",
    parse_error: null,
    created_at: at,
    parsed_document: null,
    parsed_document_id: null,
    text,
    clauses: [
      {
        id: `${id}-c`,
        heading: "质保条款",
        text_offset: { start: 0, end: 9 },
        page: null,
      },
    ],
    superseded: false,
    ...extra,
  };
}
function finding(source?: ReviewDocument, comparison?: ReviewDocument): Finding {
  const comparisonStart = comparison?.text
    ? Array.from(comparison.text.slice(0, comparison.text.indexOf("24个月"))).length
    : 0;
  return {
    id: "f1",
    origin: "rule",
    domain: "质保",
    claim: "质保期限不一致",
    relation: "conflict",
    verification_status: "verified",
    confidence: null,
    unverified_reason: null,
    version: 1,
    decisions: [],
    severity: null,
    severity_source: null,
    evidence: [
      {
        id: "a1",
        document_version_id: source?.id ?? "d1",
        parsed_document_id: source?.parsed_document_id ?? null,
        normalized_digest: null,
        quote: "36个月",
        status: "located",
        page: null,
        text_offset: { start: 4, end: 8 },
        bbox: null,
        mismatch_reason: null,
      },
      ...(comparison
        ? [
            {
              id: "a2",
              document_version_id: comparison.id,
              parsed_document_id: comparison.parsed_document_id,
              normalized_digest: null,
              quote: "24个月",
              status: "located" as const,
              page: null,
              text_offset: { start: comparisonStart, end: comparisonStart + 4 },
              bbox: null,
              mismatch_reason: null,
            },
          ]
        : []),
    ],
  };
}

function evaluation(overrides: Partial<ConstraintEvaluation> = {}): ConstraintEvaluation {
  return {
    id: "evaluation-source",
    domain: "technical",
    relation: "conflict",
    rule_version: "1.0.0",
    reason: "带宽低于采购基线",
    rule_id: "ENT-TECH-BW-001",
    capability_id: "dedicated_line.minimum_bandwidth",
    object_refs: ["LINE-001"],
    finding_id: "f1",
    reason_code: "minimum_bandwidth_below_threshold",
    fact_ids: ["fact-source"],
    ...overrides,
  };
}
function caseOf(id = "c1"): CaseDetail {
  return {
    id,
    title: "接入设备采购",
    contract_type: "procurement_ict",
    created_at: at,
    updated_at: at,
    documents: [],
    materials: [],
    material_versions: [],
    material_selection: {
      version: 1,
      status: "not_applicable",
      document_ids: [],
      candidate_document_ids: [],
      primary_material_id: null,
    },
    latest_run: null,
    finding_counts: null,
    activity: [],
    revision_pending: false,
    subject_context_changed_after_latest_run: false,
    members: [
      {
        id: "u1",
        display_name: "周审查",
        role: "reviewer",
        tenant_id: "tenant-test",
        org_id: "org-test",
      },
    ],
    configuration_pending: false,
    business_line: "ENT",
    scenario: "telecom_dedicated_line",
    business_status: "active",
    generations: [],
    remediations: [],
    reports: [],
    archives: [],
    archived_at: null,
  };
}

class Stream {
  static latest: Stream | null = null;
  static instances: Stream[] = [];
  url: string;
  withCredentials: boolean;
  closed = false;
  readyState = 0;
  onopen: (() => void) | null = null;
  onerror: (() => void) | null = null;
  onmessage: ((event: { data: string }) => void) | null = null;
  close = vi.fn(() => {
    this.closed = true;
  });
  constructor(url: string, init?: { withCredentials?: boolean }) {
    this.url = url;
    this.withCredentials = Boolean(init?.withCredentials);
    Stream.latest = this;
    Stream.instances.push(this);
  }
}

class Service {
  signedIn = true;
  adminSignedIn = true;
  identity = "u1";
  holdNextWorkspaceRead = false;
  releaseHeldWorkspace: (() => void) | null = null;
  evidenceWorkbench = false;
  holdNextTaskResponse = false;
  holdNextEvidenceResponse: "success" | "failure" | "denied-401" | "denied-403" | null = null;
  releaseHeldEvidence: (() => void) | null = null;
  releaseHeldTask: (() => void) | null = null;
  role: WireSchemas["Actor"]["role"] = "admin";
  tenant = "tenant-test";
  org = "org-test";
  // Demo sessions have no membership; the switch feature flag is independent.
  hasMembership = false;
  contextSwitchEnabled = false;
  private contextVersions: Record<Audience, number> = { client: 1, admin: 1 };
  private sessionGenerations: Record<Audience, number> = { client: 1, admin: 1 };
  private selectedMemberships: Record<Audience, string | null> = { client: null, admin: null };
  private uploadedTexts = new Map<string, string>();
  cases = new Map<string, CaseDetail>([["c1", caseOf()]]);
  reviews = new Map<string, ReviewWorkspace>();
  evidenceRequests: unknown[] = [];
  evidenceTasks: WorkbenchTask[] = [];
  requests: {
    key: string;
    input: unknown;
    headers: Headers;
    signal: AbortSignal | null;
  }[] = [];
  failures = new Map<string, (number | { status: number; message: string })[]>();
  networkFailures = new Set<string>();
  settings = {
    model: { status: "disabled", label: "规则模式" },
    queue: { depth: null, oldest_wait_ms: null },
    redaction_policy: "",
    users: [{ id: "u1", display_name: "审查员甲", role: "reviewer" }],
  };

  fail(key: string, ...codes: (number | { status: number; message: string })[]) {
    this.failures.set(key, codes);
  }
  memberships(): Membership[] {
    return [
      {
        id: defaultMembershipId,
        tenant_id: this.tenant,
        tenant_name: "测试租户",
        org_id: this.org,
        org_name: "测试组织",
        role: this.role,
      },
      {
        id: otherMembershipId,
        tenant_id: "tenant-other",
        tenant_name: "其他租户",
        org_id: "org-other",
        org_name: "其他组织",
        role: "admin",
      },
    ];
  }
  session(audience: Audience = "client"): WireSchemas["Session"] {
    const member = this.hasMembership
      ? this.memberships().find(
          (choice) => choice.id === (this.selectedMemberships[audience] ?? defaultMembershipId),
        )!
      : null;
    const tenant = member?.tenant_id ?? this.tenant;
    const org = member?.org_id ?? this.org;
    return {
      actor: {
        id: this.identity,
        display_name: this.identity === "u1" ? "测试管理员" : "测试用户乙",
        role: member?.role ?? this.role,
        tenant_id: tenant,
        org_id: org,
      },
      audience,
      principal_id: member ? "33333333-3333-4333-8333-333333333333" : null,
      active_context: {
        membership_id: member?.id ?? null,
        tenant_id: tenant,
        tenant_name: member?.tenant_name ?? "测试租户",
        org_id: org,
        org_name: member?.org_name ?? "测试组织",
        context_version: String(this.contextVersions[audience]),
      },
      csrf_token:
        `test-csrf-${audience}-${this.identity}-${this.sessionGenerations[audience]}`.padEnd(
          32,
          "0",
        ),
      context_switch_enabled: this.contextSwitchEnabled,
    };
  }
  summary(item: CaseDetail) {
    return {
      ...item,
      document_count: item.documents.length,
      pending_decisions: item.finding_counts?.undecided ?? 0,
    };
  }
  ensureMaterialProjection(item: CaseDetail) {
    if (!item.materials || !item.material_versions || !item.material_selection) return;
    if (item.materials.length > 0 || item.documents.length === 0) return;
    const purposeFor = (role: string) =>
      role === "draft_contract"
        ? "primary_contract"
        : role === "procurement"
          ? "procurement"
          : role === "award"
            ? "award"
            : "supplement";
    item.materials = item.documents.map((document) => ({
      material_id: `mat-${document.id}`,
      role: document.role as "procurement" | "award" | "draft_contract" | "attachment",
      purpose: purposeFor(document.role) as
        "primary_contract" | "supplement" | "procurement" | "award",
      legacy_status: "native",
      legacy_selected: false,
      selected: true,
      current_document_id: document.id,
      current_version: 1,
    }));
    item.material_versions = item.documents.map((document) => ({
      material_id: `mat-${document.id}`,
      version: 1,
      document_id: document.id,
      previous_document_id: null,
      created_at: document.created_at,
    }));
    const documentIds = item.documents.map((document) => document.id);
    item.material_selection = {
      version: item.material_selection.version,
      status: "confirmed",
      document_ids: documentIds,
      candidate_document_ids: [],
      primary_material_id:
        item.materials.find((material) => material.purpose === "primary_contract")?.material_id ??
        null,
    };
  }
  addReview(state = "awaiting_human", id = "r1", caseId = "c1") {
    const item = this.cases.get(caseId)!;
    const docs = item.documents.length
      ? (item.documents as ReviewDocument[])
      : [doc("d1", "procurement"), doc("d2", "draft_contract")];
    item.documents = docs;
    // Simulate review preparation parsing uploaded text without changing the
    // uploaded version or any earlier review's frozen document projection.
    const reviewDocs = docs
      .filter((entry) => !entry.superseded)
      .map((entry) => {
        const uploadedText = this.uploadedTexts.get(`${caseId}/${entry.id}`);
        const frozen = structuredClone(entry);
        return uploadedText === undefined
          ? frozen
          : {
              ...frozen,
              parse_status: "ready",
              parsed_document_id: `parsed-${entry.id}`,
              text: uploadedText,
            };
      });
    const evidenceSource = reviewDocs.find((entry) => entry.text?.includes("36个月"));
    item.latest_run = { id, state, updated_at: at };
    item.finding_counts = {
      total: 1,
      conflict: 1,
      insufficient: 0,
      undecided: 1,
    };
    const finished = [
      "awaiting_human",
      "partial",
      "completed",
      "failed",
      "cancelled",
      "interrupted",
    ].includes(state);
    const attempt: ExecutionAttempt = {
      id: `attempt-${id}-1`,
      run_id: id,
      ordinal: 1,
      retry_of_attempt_id: null,
      parsed_document_ids: reviewDocs.flatMap((entry) =>
        entry.parsed_document_id ? [entry.parsed_document_id] : [],
      ),
      state,
      accepted_at: at,
      started_at: at,
      finished_at: finished ? at : null,
      input_hash: null,
      output_hash: null,
      error_code: null,
      history_kind: "frozen",
    };
    const review: ReviewWorkspace = {
      run: {
        ...item.latest_run,
        case_id: caseId,
        started_at: at,
        model_ref: null,
        partial_reason: null,
        failure_message: null,
      },
      documents: reviewDocs,
      findings: [
        finding(
          evidenceSource,
          reviewDocs.find((entry) => entry.text?.includes("24个月")),
        ),
      ],
      review_attempts: { attempt, attempts: [attempt] },
      execution: {
        schema_version: "audit-execution/v1",
        attempt,
        attempts: [attempt],
        events: [],
        agent_review: null,
        usage: null,
        all_attempts_usage: null,
        duration_ms: null,
        first_verified_finding_ms: null,
        queue_wait_ms: null,
      },
      snapshot: {
        document_ids: docs.filter((entry) => !entry.superseded).map((entry) => entry.id),
        rule_set_hash: "rules-sha256",
        playbook_hash: "playbook-sha256",
        model_ref: null,
        comparator_ref: "typed-constraint-v1",
      },
      audit_events: [],
      revisions: [],
      previous_run_id: null,
    };
    this.reviews.set(id, review);
    return review;
  }

  handle = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const url = new URL(String(input), "http://service.test");
    const path = url.pathname;
    const method = init?.method ?? "GET";
    const key = `${method} ${path}${url.search}`;
    const body: unknown = typeof init?.body === "string" ? JSON.parse(init.body) : init?.body;
    const headers = new Headers(init?.headers);
    this.requests.push({
      key,
      input: body,
      headers,
      signal: init?.signal ?? null,
    });
    if (this.networkFailures.delete(key)) throw new TypeError("模拟网络中断");
    const credentials = body as {
      username?: string;
      password?: string;
      audience?: string;
    } | null;
    const audience: Audience =
      path.startsWith("/api/admin/") ||
      url.searchParams.get("audience") === "admin" ||
      (path === "/api/session" && credentials?.audience === "admin")
        ? "admin"
        : "client";
    const signedIn = audience === "admin" ? this.adminSignedIn : this.signedIn;
    const isLogin = path === "/api/session" && method === "POST";
    if (!["GET", "HEAD", "OPTIONS"].includes(method) && !isLogin) {
      if (!signedIn) return this.json({ error: "请登录" }, 401);
      const session = this.session(audience);
      const version = headers.get("X-Context-Version");
      if (!version)
        return this.json(
          { error: { code: "context_required", message: "写入命令需要原始上下文版本" } },
          428,
        );
      if (version !== session.active_context.context_version)
        return this.json(
          { error: { code: "context_stale", message: "上下文已变更，请重新读取会话" } },
          409,
        );
      if (headers.get("X-CSRF-Token") !== session.csrf_token)
        return this.json(
          { error: { code: "csrf_invalid", message: "命令来源或会话校验无效" } },
          403,
        );
    }
    const queued = this.failures.get(key);
    const fail = queued?.shift();
    if (fail) {
      const status = typeof fail === "number" ? fail : fail.status;
      return this.json(
        {
          error: {
            message: typeof fail === "number" ? `受控失败 ${status}` : fail.message,
            code: status === 409 ? "conflict" : "test_failure",
          },
        },
        status,
      );
    }
    if (path === "/api/session") {
      if (method === "DELETE") {
        if (audience === "admin") this.adminSignedIn = false;
        else this.signedIn = false;
        return new Response(null, { status: 204 });
      }
      if (method === "POST") {
        if (credentials?.username !== "demo-admin" || credentials.password !== "admin-demo")
          return this.json({ error: "账号密码不正确" }, 401);
        if (audience === "admin") this.adminSignedIn = true;
        else this.signedIn = true;
        this.sessionGenerations[audience] += 1;
        this.contextVersions[audience] = 1;
        this.selectedMemberships[audience] = null;
      }
      return (audience === "admin" ? this.adminSignedIn : this.signedIn)
        ? this.json(this.session(audience))
        : this.json({ error: "请登录" }, 401);
    }
    if (!signedIn) return this.json({ error: "请登录" }, 401);
    if (path === "/api/auth/contexts" && method === "GET") {
      return this.json({
        memberships: this.hasMembership
          ? this.memberships().filter((member) => audience === "client" || member.role === "admin")
          : [],
        context_switch_enabled: this.contextSwitchEnabled,
      } satisfies WireSchemas["ContextList"]);
    }
    if (path === "/api/auth/contexts/switch" && method === "POST") {
      if (!this.contextSwitchEnabled)
        return this.json(
          { error: { code: "context_switch_disabled", message: "上下文切换尚未开放" } },
          403,
        );
      const command = body as WireSchemas["ContextSwitchRequest"];
      if (command.expected_context_version !== headers.get("X-Context-Version"))
        return this.json({ error: { code: "context_stale", message: "切换命令版本不一致" } }, 409);
      if (
        !this.hasMembership ||
        !this.memberships().some(
          (member) =>
            member.id === command.membership_id &&
            (audience === "client" || member.role === "admin"),
        )
      )
        return this.json(
          { error: { code: "access_denied", message: "当前上下文没有该项授权" } },
          403,
        );
      this.selectedMemberships[audience] = command.membership_id;
      this.contextVersions[audience] += 1;
      return this.json(this.session(audience));
    }
    if (path === "/api/settings" || path === "/api/admin/settings") {
      const attempts = [...this.reviews.values()].flatMap(
        (review) => review.execution?.attempts ?? [],
      );
      const usage = [...this.reviews.values()]
        .map((review) => review.execution?.all_attempts_usage)
        .filter((value) => value !== null && value !== undefined);
      const execution = {
        total_attempts: attempts.length,
        running_attempts: attempts.filter((attempt) =>
          ["accepted", "queued", "started", "running"].includes(attempt.state),
        ).length,
        completed_attempts: attempts.filter(
          (attempt) => attempt.state === "completed" || attempt.state === "awaiting_human",
        ).length,
        partial_attempts: attempts.filter((attempt) => attempt.state === "partial").length,
        failed_attempts: attempts.filter((attempt) => attempt.state === "failed").length,
        cancelled_attempts: attempts.filter((attempt) => attempt.state === "cancelled").length,
        model_calls: usage.reduce((total, item) => total + item.calls, 0),
        unknown_usage_calls: usage.reduce((total, item) => total + item.unknown_calls, 0),
        queue_depth: null,
      };
      return this.json(this.role === "admin" ? { ...this.settings, execution } : this.settings);
    }
    if (path === "/api/templates" && method === "GET") return this.json({ items: [] });
    if (path === "/api/admin/rulepacks" && method === "GET") return this.json({ items: [] });
    if (path === "/api/approval-tasks" && method === "GET")
      return this.json({ items: [], next_cursor: null, has_more: false });
    if (path === "/api/intakes/pending" && method === "GET")
      return this.json({ items: [], next_cursor: null });
    if (path === "/api/workbench" && method === "GET" && this.evidenceWorkbench)
      return this.json({
        schema_version: "workbench/v1",
        generated_at: at,
        period: "week",
        dashboard: {
          visible_cases: 0,
          my_pending_tasks: 0,
          overdue_tasks: 0,
          pending_review_cases: 0,
          remediation_cases: 0,
          completed_reviews: 0,
          average_duration_ms: null,
          progress: [],
          risks: [],
        },
        cases: [],
        profiles: [],
        tasks: this.evidenceTasks,
        relations: [],
        knowledge: [],
        members: [],
        remediations: [],
        reports: [],
        documents: [],
        runs: [],
        audit: [],
        templates: [],
        model: { name: "", ocr_name: "", status: "unconfigured", label: "" },
        tools: [],
      });
    if (path === "/api/cases") {
      if (method === "GET")
        return this.json({
          items: [...this.cases.values()].map((item) => this.summary(item)),
        });
      const submitted = body as { title: string; contract_type: string };
      const id = `c${this.cases.size + 1}`;
      this.cases.set(id, { ...caseOf(id), ...submitted });
      return this.json({ id }, 201);
    }
    const parts = path.split("/");
    const caseId = parts[3]!;
    const item = this.cases.get(caseId);
    if (!item) return this.json({ error: "案件不存在" }, 404);
    if (parts.length === 4) {
      this.ensureMaterialProjection(item);
      return this.json(item);
    }
    if (parts[4] === "experience-usage" && method === "GET")
      return this.json({ items: [], can_record: true });
    if (parts[4] === "review-readiness" && parts.length === 5 && method === "GET") {
      this.ensureMaterialProjection(item);
      const businessAt = url.searchParams.get("business_at");
      const governed =
        item.business_line === "ENT" &&
        (item.scenario === "telecom_dedicated_line" ||
          (item.scenario === "cloud_services" && item.contract_type === "service"));
      const materials = (item.materials ?? []).map((material) => {
        const document = item.documents.find((entry) => entry.id === material.current_document_id)!;
        return {
          identity_kind: "versioned",
          material_id: material.material_id,
          version: material.current_version,
          document_id: document.id,
          filename: document.filename,
          role: document.role,
          purpose: material.purpose,
          selected: material.selected,
          parse: {
            status: document.parse_status,
            parsed_document_id: document.parsed_document?.id ?? null,
            next_action: "查看材料",
          },
        };
      });
      const blockers = [];
      const block = (code: string) => ({
        code,
        status: "blocked",
        message: code,
        missing_dependencies: [],
        next_action: "补齐后重试",
      });
      if (governed && !businessAt) blockers.push(block("business_at_required"));
      if (item.material_selection?.status === "pending_confirmation")
        blockers.push(block("material_selection_pending"));
      if (materials.filter((material) => material.selected).length < 2)
        blockers.push(block("required_materials_missing"));
      if (item.archived_at || this.role === "viewer") blockers.push(block("case_not_writable"));
      const full = {
        id: "full_review",
        status: blockers.length ? "blocked" : "ready",
        can_start: blockers.length === 0,
        checks: [],
        blockers,
      };
      const primary = materials.filter(
        (material) => material.selected && material.role === "draft_contract",
      );
      const singleBlockers = blockers.filter(
        (blocker) => blocker.code !== "required_materials_missing",
      );
      if (primary.length !== 1)
        singleBlockers.push(
          block(primary.length ? "primary_contract_ambiguous" : "primary_contract_required"),
        );
      const single = {
        id: "single_contract_precheck",
        status: singleBlockers.length ? "blocked" : "ready",
        can_start: singleBlockers.length === 0,
        checks: [],
        blockers: singleBlockers,
      };
      return this.json({
        case_id: caseId,
        revision: "a".repeat(64),
        business_at: businessAt,
        can_start: full.can_start,
        material_selection_version: item.material_selection?.version ?? 0,
        materials,
        scopes: [full, single],
      });
    }
    if (parts[4] === "documents" && parts.length === 5 && method === "POST") {
      this.ensureMaterialProjection(item);
      const form = init?.body as FormData;
      const role = String(form.get("role"));
      const intent = String(form.get("intent"));
      const purpose = String(
        form.get("purpose") ??
          (role === "draft_contract"
            ? "primary_contract"
            : role === "procurement"
              ? "procurement"
              : role === "award"
                ? "award"
                : "supplement"),
      );
      const file = form.get("file") as File;
      if (
        role === "draft_contract" &&
        intent === "add" &&
        item.materials!.some((material) => material.purpose === "primary_contract")
      ) {
        return this.json(
          {
            error: {
              message: "此案已有主合同，请明确替换或另建案件",
              code: "primary_contract_exists",
            },
          },
          409,
        );
      }
      const id = `doc-${item.documents.length + 1}`;
      const materialId = String(form.get("material_id") ?? `mat-${id}`);
      const target =
        intent === "replace"
          ? item.materials!.find((material) => material.material_id === materialId)
          : undefined;
      if (
        intent === "replace" &&
        (!target || target.current_document_id !== form.get("replaces_document_id"))
      ) {
        return this.json({ error: { message: "材料版本已变化", code: "conflict" } }, 409);
      }
      const sourceDoc = doc(id, role, {
        filename: file.name,
        media_type: file.type,
        size: file.size,
        parse_status: "pending",
        text: null,
        clauses: [],
      });
      if (file.type === "text/plain") this.uploadedTexts.set(`${caseId}/${id}`, await file.text());
      item.documents.push(sourceDoc);
      let version = 1;
      if (target) {
        const previousId = target.current_document_id;
        version = target.current_version + 1;
        target.current_document_id = id;
        target.current_version = version;
        item.documents.find((document) => document.id === previousId)!.superseded = true;
        item.material_versions!.push({
          material_id: target.material_id,
          version,
          document_id: id,
          previous_document_id: previousId,
          created_at: at,
        });
        if (item.material_selection!.document_ids.includes(previousId)) {
          item.material_selection!.document_ids = item.material_selection!.document_ids.map(
            (documentId) => (documentId === previousId ? id : documentId),
          );
        }
      } else {
        item.materials!.push({
          material_id: materialId,
          role: role as "procurement" | "award" | "draft_contract" | "attachment",
          purpose: purpose as
            | "primary_contract"
            | "supplement"
            | "procurement"
            | "award"
            | "acceptance"
            | "invoice"
            | "correspondence"
            | "other",
          legacy_status: "native",
          legacy_selected: false,
          selected: true,
          current_document_id: id,
          current_version: 1,
        });
        item.material_versions!.push({
          material_id: materialId,
          version: 1,
          document_id: id,
          previous_document_id: null,
          created_at: at,
        });
        item.material_selection!.document_ids.push(id);
        item.material_selection!.status = "confirmed";
        if (purpose === "primary_contract")
          item.material_selection!.primary_material_id = materialId;
      }
      item.revision_pending = item.latest_run !== null;
      return this.json({ id, material_id: materialId, version, replayed: false }, 201);
    }
    if (parts[4] === "materials" && parts[5] === "selection" && method === "POST") {
      this.ensureMaterialProjection(item);
      const submitted = body as { version: number; document_ids: string[] };
      if (submitted.version !== item.material_selection!.version)
        return this.json({ error: { message: "材料选择已变化", code: "conflict" } }, 409);
      const allowed = new Set(item.materials!.map((material) => material.current_document_id));
      if (!submitted.document_ids.every((id) => allowed.has(id)))
        return this.json(
          { error: { message: "材料不属于此案件", code: "invalid_material_selection" } },
          400,
        );
      item.material_selection!.version += 1;
      item.material_selection!.status = "confirmed";
      item.material_selection!.document_ids = [...submitted.document_ids];
      item.material_selection!.candidate_document_ids = [];
      item.materials!.forEach((material) => {
        material.selected = submitted.document_ids.includes(material.current_document_id);
      });
      return this.json(item.material_selection);
    }
    if (parts[4] === "tasks" && parts.length === 5 && method === "POST") {
      const input = body as Pick<
        WorkbenchTask,
        "title" | "kind" | "assignee_id" | "due_at" | "status" | "priority" | "finding_id"
      >;
      const task: WorkbenchTask = {
        ...input,
        id: `task-${this.evidenceTasks.length + 1}`,
        case_id: caseId,
        version: 1,
        created_by: this.identity,
        created_at: at,
        updated_at: at,
      };
      this.evidenceTasks.push(task);
      if (this.holdNextTaskResponse) {
        this.holdNextTaskResponse = false;
        const held = Promise.withResolvers<Response>();
        this.releaseHeldTask = () => held.resolve(this.json(task, 201));
        return held.promise;
      }
      return this.json(task, 201);
    }
    if (parts[4] === "evidence-requests" && parts.length === 5 && method === "POST") {
      const input = body as {
        task_id: string;
        task_version: number;
        source_run_id: string;
        source_attempt_id: string;
        source_evaluation_id: string;
        question: string;
        material_role?: string;
        verification_condition: string;
      };
      const task = this.evidenceTasks.find((entry) => entry.id === input.task_id);
      const evaluation = this.reviews
        .get(input.source_run_id)
        ?.evaluations?.find((entry) => entry.id === input.source_evaluation_id);
      if (!task || !evaluation) return this.json({ error: { message: "来源不可用" } }, 409);
      const request = {
        id: `request-${this.evidenceRequests.length + 1}`,
        case_id: caseId,
        task_id: task.id,
        task_version: task.version,
        assignee_id: task.assignee_id,
        due_at: task.due_at,
        source_run_id: input.source_run_id,
        source_attempt_id: input.source_attempt_id,
        source_evaluation: evaluation,
        question: input.question,
        material_role: input.material_role ?? null,
        verification_condition: input.verification_condition,
        status: "open",
        version: 1,
        created_by: this.identity,
        created_at: at,
        updated_at: at,
      };
      const heldMode = this.holdNextEvidenceResponse;
      this.holdNextEvidenceResponse = null;
      if (heldMode === "failure" || heldMode === "denied-401" || heldMode === "denied-403") {
        const held = Promise.withResolvers<Response>();
        const responseStatus =
          heldMode === "denied-401" ? 401 : heldMode === "denied-403" ? 403 : 503;
        this.releaseHeldEvidence = () =>
          held.resolve(
            this.json({ error: { message: "来源 A 延迟失败", code: "temporary" } }, responseStatus),
          );
        return held.promise;
      }
      this.evidenceRequests.push(request);
      if (heldMode === "success") {
        const held = Promise.withResolvers<Response>();
        this.releaseHeldEvidence = () => held.resolve(this.json(request, 201));
        return held.promise;
      }
      return this.json(request, 201);
    }
    if (parts[4] === "evidence-requests" && method === "GET")
      return this.json({ items: parts[6] === "history" ? [] : this.evidenceRequests });
    if (parts[4] === "remediations" && parts.length === 5 && method === "POST") {
      const submitted = body as Pick<
        Remediation,
        "run_id" | "attempt_id" | "finding_ids" | "assignee_id" | "due_at" | "measure"
      >;
      const remediation: Remediation = {
        ...submitted,
        id: "rem-created",
        case_id: caseId,
        status: "open",
        version: 1,
        document_ids: [],
        reason: "",
        verification_run_id: null,
        verification_attempt_id: null,
        created_at: at,
        updated_at: at,
      };
      item.remediations.push(remediation);
      return this.json(remediation, 201);
    }
    if (parts[4] === "documents") {
      if (parts[6] === "parse") {
        const target = item.documents.find((entry) => entry.id === parts[5])!;
        target.parse_status = "ready";
        target.parse_error = null;
        return new Response(null, { status: 204 });
      }
      const form = body as FormData;
      const role = String(form.get("role"));
      const file = form.get("file") as File;
      for (const previous of item.documents) if (previous.role === role) previous.superseded = true;
      item.documents.push(doc(`d${item.documents.length + 1}`, role, { filename: file.name }));
      item.revision_pending = item.latest_run !== null;
      return this.json({ id: `d${item.documents.length}` }, 201);
    }
    if (parts[4] === "reviews") {
      if (parts.length === 5 && method === "POST") {
        const start = body as { business_at?: string } | null;
        const governed =
          item.business_line === "ENT" &&
          (item.scenario === "telecom_dedicated_line" ||
            (item.scenario === "cloud_services" && item.contract_type === "service"));
        if (governed && !start?.business_at) return this.json({ error: "必须选择业务时间" }, 422);
        const id = `r${this.reviews.size + 1}`;
        const review = this.addReview("awaiting_human", id, caseId);
        item.revision_pending = false;
        item.configuration_pending = false;
        item.subject_context_changed_after_latest_run = false;
        return this.json({ id, attempt_id: review.execution!.attempt.id }, 202);
      }
      const review = this.reviews.get(parts[5]!);
      if (!review) return this.json({ error: "审查不存在" }, 404);
      if (parts[6] === "attempts" && parts[8] === "manual-findings" && method === "GET")
        return this.json({ items: [] });
      if (parts[6] === "retry") {
        const execution = review.execution!;
        const previous = execution.attempt;
        const ordinal =
          execution.attempts.reduce((maximum, attempt) => Math.max(maximum, attempt.ordinal), 0) +
          1;
        const attempt: ExecutionAttempt = {
          ...previous,
          id: `attempt-${review.run.id}-${ordinal}`,
          ordinal,
          retry_of_attempt_id: previous.id,
          state: "awaiting_human",
          accepted_at: at,
          started_at: at,
          finished_at: at,
        };
        review.execution = {
          ...execution,
          attempt,
          attempts: [...execution.attempts, attempt],
        };
        review.run.state = attempt.state;
        item.latest_run = { ...item.latest_run!, state: attempt.state };
        return this.json({ id: review.run.id, attempt_id: attempt.id }, 202);
      }
      if (parts[6] === "cancel") {
        const execution = review.execution!;
        const current = execution.attempt;
        if (["accepted", "queued", "started", "running"].includes(current.state)) {
          const cancelled = {
            ...current,
            state: "cancelled",
            finished_at: at,
            outcome: { reason: "cancelled_by_user", agent_stage: "unknown", retry_cause: "none" },
          };
          review.execution = {
            ...execution,
            attempt: cancelled,
            attempts: execution.attempts.map((attempt) =>
              attempt.id === current.id ? cancelled : attempt,
            ),
          };
          review.run.state = "cancelled";
          if (item.latest_run?.id === review.run.id)
            item.latest_run = { ...item.latest_run, state: "cancelled" };
        }
        return new Response(null, { status: 204 });
      }
      if (parts[6] === "findings") {
        const submitted = body as {
          action: string;
          reason: string;
          expected_version: number;
        };
        const target = review.findings.find((entry) => entry.id === parts[7])!;
        if (submitted.expected_version !== target.version)
          return this.json({ error: "版本冲突" }, 409);
        target.decisions.push({
          id: `decision-${target.decisions.length + 1}`,
          action: submitted.action,
          reason: submitted.reason,
          actor: "测试管理员",
          decided_at: at,
        });
        target.version = (target.version ?? 0) + 1;
        const execution = review.execution!;
        const completed = {
          ...execution.attempt,
          state: "completed",
          finished_at: at,
        };
        review.execution = {
          ...execution,
          attempt: completed,
          attempts: execution.attempts.map((attempt) =>
            attempt.id === completed.id ? completed : attempt,
          ),
        };
        review.run.state = "completed";
        item.latest_run = { ...item.latest_run!, state: "completed" };
        item.finding_counts!.undecided = 0;
        return new Response(null, { status: 204 });
      }
      const requestedAttempt = url.searchParams.get("attempt_id");
      const execution = review.execution;
      const attempts = execution?.attempts ?? [];
      const selectedAttempt = !execution
        ? null
        : requestedAttempt === null
          ? attempts.reduce(
              (latest, attempt) => (attempt.ordinal > latest.ordinal ? attempt : latest),
              execution.attempt,
            )
          : attempts.find((attempt) => attempt.id === requestedAttempt);
      if (execution && !selectedAttempt) return this.json({ error: "审查尝试不存在" }, 404);
      if (parts[6] === "diagnostics") {
        if (this.role !== "admin") return this.json({ error: "需要平台管理权限" }, 403);
        return this.json({
          case_id: caseId,
          run_id: review.run.id,
          execution:
            execution && selectedAttempt ? { ...execution, attempt: selectedAttempt } : null,
          snapshot: review.snapshot ?? null,
          audit_events: review.audit_events,
          documents: [],
          evidence: [],
        });
      }
      const payload = structuredClone(review);
      if (this.identity !== "u1" && payload.findings[0])
        payload.findings[0].claim = "乙账号的专属线索";
      const businessAttempt = (attempt: ExecutionAttempt) => ({
        id: attempt.id,
        run_id: attempt.run_id,
        ordinal: attempt.ordinal,
        retry_of_attempt_id: attempt.retry_of_attempt_id,
        state: attempt.state,
        accepted_at: attempt.accepted_at,
        started_at: attempt.started_at,
        finished_at: attempt.finished_at,
        parsed_document_ids: attempt.parsed_document_ids,
        history_kind: attempt.history_kind,
        frozen_result_available: attempt.frozen_result_available ?? false,
        review_scope: attempt.review_scope,
        outcome: attempt.outcome,
      });
      const publicPayload = {
        ...payload,
        execution: null,
        review_attempts: selectedAttempt
          ? {
              attempt: businessAttempt(selectedAttempt),
              attempts: attempts.map(businessAttempt),
            }
          : null,
        snapshot: payload.snapshot
          ? {
              document_ids: payload.snapshot.document_ids,
              review_scope: payload.snapshot.review_scope,
            }
          : null,
        audit_events: [],
        business_events: payload.business_events ?? [],
      };
      if (this.holdNextWorkspaceRead) {
        this.holdNextWorkspaceRead = false;
        const gate = Promise.withResolvers<Response>();
        this.releaseHeldWorkspace = () => gate.resolve(this.json(publicPayload));
        return gate.promise;
      }
      return this.json(publicPayload);
    }
    if (key === "POST /api/cases/c1/reports") {
      const reportInput = body as { run_id: string; attempt_id: string };
      return this.json(
        {
          ...reportInput,
          id: "report-1",
          version: 1,
          input_hash: "input",
          output_hash: "output",
          decision_snapshot_hash: "decisions",
          digest: "report",
          created_at: at,
        },
        201,
      );
    }
    throw new Error(`Unhandled UI request: ${key}`);
  };
  json(value: unknown, status = 200) {
    return new Response(JSON.stringify(value), {
      status,
      headers: { "Content-Type": "application/json" },
    });
  }
}

function addSubmittedRemediation(
  api: Service,
  candidateEvaluations: ConstraintEvaluation[],
  comparisonReason: string | null = null,
) {
  const item = api.cases.get("c1")!;
  item.documents = [doc("source-doc", "procurement"), doc("draft-doc", "draft_contract")];
  const source = api.addReview("completed", "r1");
  source.evaluations = [evaluation()];
  const candidate = api.addReview("completed", "r2");
  candidate.previous_run_id = "r1";
  candidate.evaluations = candidateEvaluations;
  candidate.revision_comparison_reason = comparisonReason;
  const resolvedPresentation: RevisionComparison = {
    mark: "消除",
    finding_id: null,
    previous_finding_id: "f1",
    domain: "technical",
    relation: "conflict",
    claim: "原始风险未在新稿继续出现。",
    prior_decision: null,
  };
  candidate.revisions = [resolvedPresentation];
  const remediation: Remediation = {
    id: "rem1",
    case_id: "c1",
    run_id: "r1",
    attempt_id: source.execution!.attempt.id,
    finding_ids: ["f1"],
    assignee_id: "u1",
    due_at: "2027-01-01",
    measure: "修订合同带宽",
    status: "submitted",
    version: 2,
    document_ids: ["draft-doc"],
    reason: "已提交修改稿",
    verification_run_id: null,
    verification_attempt_id: null,
    created_at: at,
    updated_at: at,
  };
  item.remediations = [remediation];
}

const clients: QueryClient[] = [];
function open(service: Service, path = "/cases", application: ReactNode = <App />, gcTime = 0) {
  vi.stubGlobal("fetch", service.handle);
  vi.stubGlobal("EventSource", Stream);
  const client = new QueryClient({
    defaultOptions: {
      queries: { retry: false, gcTime },
      mutations: { retry: false },
    },
  });
  clients.push(client);
  const router = createMemoryRouter([{ path: "*", element: application }], {
    initialEntries: [path],
  });
  const view = render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return { ...view, user: userEvent.setup(), client, router };
}
afterEach(() => {
  cleanup();
  for (const client of clients.splice(0)) client.clear();
  onlineManager.setOnline(true);
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
  Stream.latest = null;
  Stream.instances = [];
  clearAllDecisionDrafts();
  clearAllEvidenceDrafts();
  localStorage.clear();
});

async function openClientAccountMenu(user: ReturnType<typeof userEvent.setup>) {
  let opener = screen.queryByRole("button", { name: "头像菜单" });
  if (!opener) {
    await user.click(await screen.findByRole("button", { name: "打开主导航" }));
    opener = await screen.findByRole("button", { name: "头像菜单" });
  }
  if (opener.getAttribute("aria-expanded") !== "true") await user.click(opener);
  return opener;
}

async function enableProfessionalMode(user: ReturnType<typeof userEvent.setup>) {
  const record = screen.queryByRole("dialog", { name: "审查记录" });
  if (record) await user.click(within(record).getByRole("button", { name: "关闭" }));
  const opener = await openClientAccountMenu(user);
  const preference = await screen.findByRole("switch", { name: "专业模式" });
  if (preference.getAttribute("aria-checked") !== "true") await user.click(preference);
  await user.click(opener);
  const nav = screen.queryByRole("dialog", { name: "主导航" });
  if (nav) await user.click(within(nav).getByRole("button", { name: "关闭" }));
}

async function openReviewSection(
  user: ReturnType<typeof userEvent.setup>,
  name: "原文核对" | "人工办理" | "覆盖范围" | "执行轨迹" | "复审对照" | "来源与历史",
) {
  if (name === "原文核对") {
    const drawer = screen.queryByRole("dialog", { name: /审查记录|执行过程/ });
    if (drawer) {
      await user.click(within(drawer).getByRole("button", { name: "关闭" }));
      await waitFor(() =>
        expect(screen.queryByRole("dialog", { name: /审查记录|执行过程/ })).not.toBeInTheDocument(),
      );
    }
    await screen.findByRole("region", { name: "审查工作区" });
    return;
  }
  if (name === "执行轨迹") {
    if (!screen.queryByRole("button", { name: "执行过程" })) await enableProfessionalMode(user);
    const controls = await screen.findByRole("navigation", { name: "审查操作" });
    await user.click(within(controls).getByRole("button", { name: "执行过程" }));
    await screen.findByRole("dialog", { name: "执行过程" });
    return;
  }
  const controls = await screen.findByRole("navigation", { name: "审查操作" });
  if (name === "覆盖范围") {
    await user.click(within(controls).getByRole("button", { name: "补充材料" }));
    return;
  }
  await user.click(within(controls).getByRole("button", { name: "审查记录" }));
  const records = await screen.findByRole("dialog", { name: "审查记录" });
  await user.click(
    within(records).getByRole("tab", { name: name === "复审对照" ? "历次审查" : "本次审查" }),
  );
}

async function navigateFromReviewToCases(user: ReturnType<typeof userEvent.setup>) {
  await openReviewSection(user, "原文核对");
  const navigation = await screen.findByRole("navigation", { name: "主导航" });
  await user.click(within(navigation).getByRole("link", { name: "案件" }));
}

async function openCaseReadiness() {
  const user = userEvent.setup();
  const tab = await screen.findByRole("tab", { name: "审查记录" });
  if (tab.getAttribute("aria-selected") !== "true") await user.click(tab);
  const disclosure = document.querySelector<HTMLDetailsElement>("#case-review-preparation");
  const summary = disclosure?.querySelector("summary");
  if (disclosure && !disclosure.open && summary) await user.click(summary);
}

async function selectBusinessTime() {
  await openCaseReadiness();
  const input = await screen.findByLabelText("审查业务时间（北京时间）");
  fireEvent.change(input, { target: { value: "2026-10-21T08:00" } });
}

async function prepareSupplementDraft(user: ReturnType<typeof userEvent.setup>) {
  await openReviewSection(user, "覆盖范围");
  await chooseOption(
    user,
    await screen.findByRole("combobox", { name: "缺失检查" }),
    /缺少质保期限/,
  );
  await user.type(screen.getByLabelText("任务名称"), "补充质保资料");
  await chooseOption(user, screen.getByRole("combobox", { name: "责任人" }), /周审查/);
  fireEvent.change(screen.getByLabelText("完成期限（本地时间）"), {
    target: { value: "2026-11-06T10:00" },
  });
  await user.type(screen.getByLabelText("需要补充的问题"), "请提供质保期限依据");
}

function prepareSupplementReview(api: Service) {
  api.evidenceWorkbench = true;
  const review = api.addReview("completed");
  review.evaluations = [evaluation({ relation: "insufficient", reason: "缺少质保期限" })];
}

function prepareTwoSupplementSources(api: Service) {
  prepareSupplementReview(api);
  api.reviews.get("r1")!.evaluations = [
    evaluation({ id: "source-a", relation: "insufficient", reason: "来源 A 的质保事项" }),
    evaluation({ id: "source-b", relation: "insufficient", reason: "来源 B 的付款事项" }),
  ];
}

async function selectSupplementSource(user: ReturnType<typeof userEvent.setup>, label: "A" | "B") {
  await openReviewSection(user, "人工办理");
  const queue = await screen.findByRole("region", { name: "人工办理" });
  const filter = await within(queue).findByRole("button", { name: /待补件/ });
  if (filter.getAttribute("aria-pressed") !== "true") await user.click(filter);
  const source = await within(queue).findByText(new RegExp(`来源 ${label} 的`));
  const item = source.closest("li");
  expect(item).not.toBeNull();
  await user.click(within(item!).getByRole("button", { name: "查看补件来源" }));
  await screen.findByRole("heading", { name: "发起补充材料请求" });
}

async function fillSupplementSource(user: ReturnType<typeof userEvent.setup>, label: "A" | "B") {
  await user.type(screen.getByLabelText("任务名称"), `任务 ${label}`);
  await chooseOption(user, screen.getByRole("combobox", { name: "责任人" }), /周审查/);
  fireEvent.change(screen.getByLabelText("完成期限（本地时间）"), {
    target: { value: "2026-11-06T10:00" },
  });
  await user.type(screen.getByLabelText("需要补充的问题"), `问题 ${label}`);
}

describe("personal workbench home", () => {
  it("replaces the legacy home route with the personal inbox and preserves search and hash", async () => {
    const api = new Service();
    api.evidenceWorkbench = true;
    api.role = "admin";
    const { router } = open(api, "/workbench/home?source=legacy#recent-visits-title");
    expect(await screen.findByRole("heading", { name: /^我的待办$/ })).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/");
    expect(router.state.location.search).toBe("?source=legacy");
    expect(router.state.location.hash).toBe("#recent-visits-title");
    expect(router.state.historyAction).toBe("REPLACE");
    for (const label of ["指派给我", "团队待处理", "待我会签", "整改待确认"]) {
      expect(await screen.findByRole("tab", { name: new RegExp(label) })).toBeVisible();
    }
    expect(screen.queryByRole("heading", { name: "上次没传完" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "选择文件" })).not.toBeInTheDocument();
  });
});

describe("application routes and API contract", () => {
  it("replaces legacy navigation, keeps reading mounted, and creates a report for the selected attempt", async () => {
    const api = new Service();
    api.role = "admin";
    api.evidenceWorkbench = true;
    const review = api.addReview("completed");
    review.execution!.attempt.frozen_result_available = true;
    review.findings[0] = {
      ...review.findings[0]!,
      origin: "model",
      decisions: [
        {
          id: "d1",
          action: "false_positive",
          reason: "核对材料后判断",
          actor: "周审查",
          decided_at: at,
        },
        {
          id: "d2",
          action: "insufficient_evidence",
          reason: "追加原文核对",
          actor: "周审查",
          decided_at: at,
        },
      ],
    };
    const { router, user } = open(
      api,
      "/cases/c1/reviews/r1?attempt_id=attempt-r1-1&review_section=history",
    );
    const drawer = await screen.findByRole("dialog", { name: "审查记录" });
    const reading = document.querySelector('[aria-label="审查工作区"]');
    expect(reading).toBeInTheDocument();
    expect(router.state.historyAction).toBe("REPLACE");
    expect(router.state.location.search).toBe("?attempt_id=attempt-r1-1&drawer=record&tab=finding");
    const timeline = within(drawer).getByRole("list");
    expect(within(timeline).getByText("AI 建议").closest("li")?.querySelector("time")).toBeNull();
    expect(
      within(timeline).getByText("核对材料后判断").closest("li")?.querySelector("time"),
    ).toHaveAttribute("datetime", at);
    expect(within(timeline).getByText("追加原文核对")).toBeInTheDocument();
    expect(within(timeline).getByText("周审查 · 不构成风险")).toBeInTheDocument();
    await openReviewSection(user, "原文核对");
    expect(screen.getByRole("region", { name: "审查工作区" })).toBe(reading);
    const reportAction = screen.getByRole("button", { name: "出报告" });
    await waitFor(() => expect(reportAction).toBeEnabled());
    await user.click(reportAction);
    await waitFor(() => {
      const alert = screen.queryByRole("alert");
      expect(alert?.textContent ?? "").toBe("");
      expect(
        api.requests.find((entry) => entry.key === "POST /api/cases/c1/reports"),
      ).toBeDefined();
    });
    expect((await screen.findByText("查看报告")).closest("a")).toHaveAttribute(
      "href",
      "/api/cases/c1/reports/report-1?format=html",
    );
    const request = api.requests.find((entry) => entry.key === "POST /api/cases/c1/reports");
    expect(request?.input).toEqual({ run_id: "r1", attempt_id: "attempt-r1-1" });
    expect(request?.headers.get("Idempotency-Key")).toBeTruthy();
  });

  it("opens a partial review's exact pending judgment from the case primary action", async () => {
    const api = new Service();
    api.role = "reviewer";
    const review = api.addReview("partial");
    markModelTimeout(review);
    const { router, user } = open(api, "/cases/c1");
    const action = await screen.findByRole("link", { name: "去判断 (1)" });
    expect(action).toHaveAttribute("href", "/cases/c1/reviews/r1?attempt_id=attempt-r1-1");
    await user.click(action);
    expect(await screen.findByRole("region", { name: "审查工作区" })).toBeVisible();
    expect(router.state.location.pathname).toBe("/cases/c1/reviews/r1");
    expect(new URLSearchParams(router.state.location.search).get("attempt_id")).toBe(
      "attempt-r1-1",
    );
    expect(new URLSearchParams(router.state.location.search).has("drawer")).toBe(false);
    await user.click(await screen.findByRole("button", { name: "智能审查未完 · 待判断 1" }));
    const record = await screen.findByRole("dialog", { name: "审查记录" });
    expect(
      within(record).queryByRole("button", { name: "重新执行智能审查" }),
    ).not.toBeInTheDocument();
    expect(api.requests.some(({ key }) => key.endsWith("/retry"))).toBe(false);
  });

  it("opens a historical record's exact business progress and keeps the drawer in the URL", async () => {
    const api = new Service();
    const older = api.addReview("partial", "r1");
    markLimitedPrecheck(older);
    const newer = api.addReview("completed", "r2");
    newer.previous_run_id = "r1";
    const { router, user } = open(api, "/cases/c1");
    await user.click(await screen.findByRole("button", { name: "读取更早审查记录" }));
    const link = await screen.findByRole("link", { name: /查看审查进度.*单合同预审/ });
    expect(link).toHaveAttribute(
      "href",
      "/cases/c1/reviews/r1?attempt_id=attempt-r1-1&drawer=record&tab=review",
    );
    await user.click(link);
    const status = await screen.findByRole("region", { name: "本次审查状态" });
    expect(status).toHaveTextContent("跨材料对照、制度核对及范围外风险项未执行");
    expect(router.state.location.pathname).toBe("/cases/c1/reviews/r1");
    expect(router.state.location.search).toBe("?attempt_id=attempt-r1-1&drawer=record&tab=review");
  });

  it("preflights a partial report with zero rule findings and no retry eligibility", async () => {
    const api = new Service();
    api.role = "admin";
    const review = api.addReview("partial");
    review.findings = [];
    review.evaluations = [evaluation({ relation: "compatible" })];
    review.run.partial_reason = "调用审查模型失败，已保留可定位的规则结果；模型审查尚未完成。";
    review.execution!.attempt.frozen_result_available = true;
    review.execution!.attempt.outcome = {
      reason: "execution_failed",
      agent_stage: "unknown",
      retry_cause: "none",
    };
    const { user } = open(api, "/cases/c1/reviews/r1?attempt_id=attempt-r1-1");
    const partialStatus = await screen.findByRole("button", {
      name: "模型审查未完成 · 待判断 0",
    });
    expect(partialStatus).toBeVisible();
    expect(screen.queryByRole("list", { name: "审查进度" })).not.toBeInTheDocument();
    expect(await screen.findByText(/不能据此认定没有风险/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "重新执行智能审查" })).not.toBeInTheDocument();

    await user.click(partialStatus);
    const reasons = await screen.findByRole("region", { name: "本次审查状态" });
    expect(reasons).toHaveTextContent("调用审查模型失败");
    await openReviewSection(user, "原文核对");

    const action = screen.getByRole("button", { name: "出报告" });
    await waitFor(() => expect(action).toBeEnabled());
    await user.click(action);
    const preflight = await screen.findByRole("dialog", { name: "部分报告预检" });
    expect(within(preflight).getByText("已保存规则检查结果")).toBeInTheDocument();
    expect(within(preflight).getByRole("link", { name: "查看重新审查准备" })).toHaveAttribute(
      "href",
      "/cases/c1#review-readiness",
    );
    expect(api.requests.filter((entry) => entry.key === "POST /api/cases/c1/reports")).toHaveLength(
      0,
    );
    await user.click(within(preflight).getByRole("button", { name: "仍出部分报告" }));
    await waitFor(() => {
      expect(
        api.requests.filter((entry) => entry.key === "POST /api/cases/c1/reports"),
      ).toHaveLength(1);
    });
    expect((await screen.findByText("查看报告")).closest("a")).toHaveAttribute(
      "href",
      "/api/cases/c1/reports/report-1?format=html",
    );
    const writes = api.requests.filter((entry) => entry.key === "POST /api/cases/c1/reports");
    expect(writes[0]?.input).toEqual({ run_id: "r1", attempt_id: "attempt-r1-1" });
    expect(writes[0]?.headers.get("Idempotency-Key")).toBeTruthy();
  });

  it("reuses the current retry command from the partial report preflight for a verified timeout", async () => {
    const api = new Service();
    api.role = "admin";
    const review = api.addReview("partial");
    review.findings = [];
    markModelTimeout(review);
    review.execution!.attempt.frozen_result_available = true;
    const { router, user } = open(api, "/cases/c1/reviews/r1?attempt_id=attempt-r1-1");
    const report = await screen.findByRole("button", { name: "出报告" });
    await waitFor(() => expect(report).toBeEnabled());
    await user.click(report);
    const dialog = await screen.findByRole("dialog", { name: "部分报告预检" });
    await user.click(within(dialog).getByRole("button", { name: "重新执行智能审查" }));
    await waitFor(() => expect(router.state.location.search).toContain("attempt_id=attempt-r1-2"));
    expect(
      api.requests.filter((entry) => entry.key === "POST /api/cases/c1/reviews/r1/retry"),
    ).toHaveLength(1);
    expect(api.requests.filter((entry) => entry.key === "POST /api/cases/c1/reports")).toHaveLength(
      0,
    );
  });

  it("dismisses partial report confirmation when navigating to another attempt", async () => {
    const api = new Service();
    api.role = "admin";
    const previous = api.addReview("completed", "r1");
    previous.findings = [];
    previous.execution!.attempt.frozen_result_available = true;
    const partial = api.addReview("partial", "r2");
    partial.findings = [];
    partial.execution!.attempt.frozen_result_available = true;
    const { router, user } = open(api, "/cases/c1/reviews/r2?attempt_id=attempt-r2-1");
    const report = await screen.findByRole("button", { name: "出报告" });
    await waitFor(() => expect(report).toBeEnabled());
    await user.click(report);
    await screen.findByRole("dialog", { name: "部分报告预检" });
    await router.navigate("/cases/c1/reviews/r1?attempt_id=attempt-r1-1");
    await waitFor(() =>
      expect(screen.queryByRole("dialog", { name: "部分报告预检" })).not.toBeInTheDocument(),
    );
    await router.navigate("/cases/c1/reviews/r2?attempt_id=attempt-r2-1");
    await waitFor(() => expect(screen.getByRole("button", { name: "出报告" })).toBeEnabled());
    expect(screen.queryByRole("dialog", { name: "部分报告预检" })).not.toBeInTheDocument();
    expect(api.requests.some((entry) => entry.key === "POST /api/cases/c1/reports")).toBe(false);
  });

  it("advances from the first finding to the next judgment using only the keyboard", async () => {
    const api = new Service();
    const review = api.addReview("completed");
    const first = review.findings[0]!;
    review.findings.push({ ...first, id: "f2", claim: "第二条待判断线索", version: 2 });
    const { user } = open(api, "/cases/c1/reviews/r1?attempt_id=attempt-r1-1");
    const queue = await screen.findByRole("region", { name: "风险线索" });
    const firstRow = within(queue).getByRole("button", { name: "选择线索：质保期限不一致" });
    const secondRow = within(queue).getByRole("button", { name: "选择线索：第二条待判断线索" });
    async function tabTo(target: HTMLElement) {
      for (let count = 0; count < 60 && document.activeElement !== target; count++)
        await user.tab();
      expect(target).toHaveFocus();
    }

    await tabTo(firstRow);
    await user.keyboard("j");
    expect(secondRow).toHaveFocus();
    await user.keyboard("k");
    expect(firstRow).toHaveFocus();
    await user.keyboard("{Enter}");
    const risk = within(queue).getByRole("radio", { name: "确认是风险" });
    await tabTo(risk);
    await user.keyboard("{ArrowRight}");
    expect(within(queue).getByRole("radio", { name: "不构成风险" })).toBeChecked();
    await user.tab();
    const reason = within(queue).getByRole("textbox", { name: "理由" });
    expect(reason).toHaveFocus();
    await user.keyboard("人工核对无误");
    expect(reason).toHaveValue("人工核对无误");
    expect(within(queue).getByRole("button", { name: "保存判断" })).toBeEnabled();
    await user.keyboard("{Control>}{Enter}{/Control}");
    await waitFor(() =>
      expect(api.requests.filter((entry) => entry.key.endsWith("/decisions"))).toHaveLength(1),
    );
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "选择线索：第二条待判断线索" })).toHaveAttribute(
        "aria-expanded",
        "true",
      ),
    );
    const advancedRow = screen.getByRole("button", { name: "选择线索：第二条待判断线索" });
    const nextJudgment = screen.getByRole("radio", { name: "确认是风险" });
    await waitFor(() => expect(nextJudgment).toBeEnabled());
    expect(advancedRow).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(nextJudgment).toHaveFocus();
    const writes = api.requests.filter((entry) => entry.key.endsWith("/decisions"));
    expect(writes).toHaveLength(1);
    expect(writes[0]?.key).toContain("/findings/f1/decisions");
    expect(writes[0]?.headers.get("Idempotency-Key")).toBeTruthy();
    expect(writes[0]?.input).toMatchObject({ action: "false_positive", expected_version: 1 });
  });

  it("submits immersive batch decisions individually for the same verified rule group", async () => {
    const api = new Service();
    const review = api.addReview("completed");
    const first = review.findings[0]!;
    review.findings.push(
      { ...first, id: "f2", claim: "同规则第二条", version: 2 },
      { ...first, id: "f3", claim: "另一条规则", version: 3 },
    );
    review.evaluations = [
      evaluation({ id: "rule-eval-1", domain: first.domain, finding_id: "f1" }),
      evaluation({ id: "rule-eval-2", domain: first.domain, finding_id: "f2" }),
      evaluation({ id: "rule-eval-3", domain: first.domain, finding_id: "f3", rule_id: "OTHER" }),
    ];
    const { user } = open(api, "/cases/c1/reviews/r1?attempt_id=attempt-r1-1");
    const queue = await screen.findByRole("region", { name: "风险线索" });
    const firstChoice = within(queue).getByRole("checkbox", {
      name: "批量选择线索：质保期限不一致",
    });
    await user.click(firstChoice);
    expect(
      within(queue).getByRole("checkbox", { name: "批量选择线索：另一条规则" }),
    ).toBeDisabled();
    await user.click(within(queue).getByRole("checkbox", { name: "批量选择线索：同规则第二条" }));
    const batch = within(queue).getByRole("region", { name: "批量裁决" });
    expect(within(batch).getAllByRole("radio")).toHaveLength(3);
    await user.click(within(batch).getByRole("radio", { name: "不构成风险" }));
    await user.type(within(batch).getByRole("textbox", { name: "批量决定理由" }), "逐条核对后确认");
    await user.click(within(batch).getByRole("button", { name: "逐条提交已选线索" }));
    await waitFor(() =>
      expect(api.requests.filter((entry) => entry.key.endsWith("/decisions"))).toHaveLength(2),
    );
    const writes = api.requests.filter((entry) => entry.key.endsWith("/decisions"));
    expect(writes.map((entry) => entry.key)).toEqual([
      "POST /api/cases/c1/reviews/r1/findings/f1/decisions",
      "POST /api/cases/c1/reviews/r1/findings/f2/decisions",
    ]);
    expect(writes.map((entry) => entry.input)).toEqual([
      { action: "false_positive", expected_version: 1, reason: "逐条核对后确认" },
      { action: "false_positive", expected_version: 2, reason: "逐条核对后确认" },
    ]);
    const keys = writes.map((entry) => entry.headers.get("Idempotency-Key"));
    expect(keys.every(Boolean)).toBe(true);
    expect(new Set(keys).size).toBe(2);
  });

  it("does not offer report creation while the selected sealed review still needs a judgment", async () => {
    const api = new Service();
    const review = api.addReview("completed");
    review.execution!.attempt.frozen_result_available = true;
    open(api, "/cases/c1/reviews/r1");
    expect(await screen.findByRole("button", { name: "判断完再出报告" })).toBeDisabled();
    expect(api.requests.some((entry) => entry.key === "POST /api/cases/c1/reports")).toBe(false);
  });

  it("opens only the requested verified frozen material and explains a missing version", async () => {
    const api = new Service();
    const docs = ["d1", "d2"].map((id, i) => {
      const digest = (i ? "b" : "a").repeat(64);
      return doc(id, i ? "draft_contract" : "procurement", {
        digest,
        parsed_document_id: `parsed-${id}`,
        parsed_document: {
          id: `parsed-${id}`,
          document_id: id,
          original_digest: digest,
          parser_id: "parser",
          parser_version: "1",
          config_hash: "config",
          normalization_version: "1",
          normalized_digest: "normalized",
          ir_digest: "ir",
          artifact_digest: "artifact",
          created_at: at,
          status: "ready",
        },
      });
    });
    api.cases.get("c1")!.documents = docs;
    api.addReview("completed");
    const { container, router, user } = open(
      api,
      "/cases/c1/reviews/r1?attempt_id=attempt-r1-1&review_section=document&source_document=d2",
    );
    await waitFor(() =>
      expect(container.querySelector('.doc-pane[data-document-version-id="d2"]')).toBeVisible(),
    );
    expect(screen.getByRole("heading", { level: 1, name: "接入设备采购" })).toBeVisible();
    await act(async () => {
      await router.navigate(
        "/cases/c1/reviews/r1?attempt_id=attempt-r1-1&review_section=document&source_document=missing",
      );
    });
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "所选材料不属于当前可核验的送审版本",
    );
    expect(container.querySelector(".doc-pane")).toBeNull();
    await user.click(screen.getByRole("button", { name: "查看本次材料" }));
    await waitFor(() => expect(container.querySelector(".doc-pane")).toBeVisible());
    expect(router.state.location.search).not.toContain("source_document");
  });

  it("shows server case identity and removes it when case access is revoked", async () => {
    const api = new Service();
    Object.assign(api.cases.get("c1")!, { case_number: "案-2026-001", owner_name: "经办人员" });
    const { client } = open(api, "/cases/c1#case-materials");
    expect(await screen.findByRole("heading", { name: "接入设备采购" })).toBeVisible();
    const facts = screen.getByLabelText("案件信息");
    expect(facts).toHaveTextContent("案-2026-001");
    expect(facts).toHaveTextContent("经办人员");
    expect(document.querySelectorAll("#case-materials")).toHaveLength(1);
    expect(screen.getByRole("button", { name: "当前材料" })).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    api.fail("GET /api/cases/c1", 403);
    act(() => {
      void client.invalidateQueries({ queryKey: queryKeys.case("c1") });
    });
    expect(await screen.findByRole("heading", { name: "没有权限查看这个案件" })).toBeVisible();
    expect(screen.queryByText("案-2026-001")).not.toBeInTheDocument();
    expect(screen.queryByText("经办人员")).not.toBeInTheDocument();
  });

  it("opens the materials section from a deep link and preserves the upload draft across section changes", async () => {
    const api = new Service();
    const { user } = open(api, "/cases/c1#case-materials");
    await screen.findByRole("heading", { name: "接入设备采购" });
    const materialsTab = await screen.findByRole("tab", { name: "材料" });
    const materialsPanel = await screen.findByRole("tabpanel", { name: "材料" });
    expect(materialsTab).toHaveAttribute("aria-controls", materialsPanel.id);
    expect(materialsPanel).toContainElement(document.getElementById("case-materials"));
    const file = new File(["材料"], "待上传.txt", { type: "text/plain" });
    await user.upload(await screen.findByLabelText("文件"), file);
    await user.click(screen.getByRole("tab", { name: "审查记录" }));
    await user.click(screen.getByRole("tab", { name: "材料" }));
    expect(screen.getByText("待上传.txt")).toBeVisible();
    expect(screen.getByRole("button", { name: "新增材料" })).toBeEnabled();
  });

  it("keeps the chosen materials section after a session refresh", async () => {
    const api = new Service();
    const { user, client } = open(api, "/cases/c1", <App />, 60_000);
    await user.click(await screen.findByRole("tab", { name: "材料" }));
    expect(screen.getByRole("tab", { name: "材料" })).toHaveAttribute("aria-selected", "true");
    const sessionReads = api.requests.filter((entry) => entry.key === "GET /api/session").length;
    await act(async () => {
      await client.invalidateQueries({ queryKey: queryKeys.session, exact: true });
    });
    expect(api.requests.filter((entry) => entry.key === "GET /api/session").length).toBeGreaterThan(
      sessionReads,
    );
    expect(screen.getByRole("tab", { name: "材料" })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByRole("button", { name: "选择文件" })).toBeVisible();
  });

  it.each(["link", "history"] as const)(
    "returns from review to the review section via %s",
    async (returnPath) => {
      const api = new Service();
      api.addReview();
      const { user, router } = open(api, "/cases/c1", <App />, 60_000);
      await user.click(await screen.findByRole("tab", { name: "审查记录" }));
      await user.click(await screen.findByRole("link", { name: "去判断 (1)" }));
      await screen.findByRole("region", { name: "审查工作区" });
      if (returnPath === "link") {
        await openReviewSection(user, "人工办理");
        expect(router.state.location.search).toContain("drawer=record&tab=review");
        await openReviewSection(user, "原文核对");
      }
      expect(router.state.location.state.caseSection).toBe("reviews");
      if (returnPath === "link") await user.click(screen.getByRole("link", { name: /^返回案件$/ }));
      else
        await act(async () => {
          await router.navigate(-1);
        });
      await screen.findByRole("heading", { name: "接入设备采购" });
      await waitFor(() =>
        expect(screen.getByRole("tab", { name: "审查记录" })).toHaveAttribute(
          "aria-selected",
          "true",
        ),
      );
      expect(await screen.findByText("审查准备", { selector: ".caw-section-title" })).toBeVisible();
    },
  );

  it("restores a manually chosen section when returning to a selected remediation URL", async () => {
    const api = new Service();
    addSubmittedRemediation(api, [evaluation()]);
    const { user, router } = open(
      api,
      "/cases/c1?work_kind=remediation&work_item=rem1",
      <App />,
      60_000,
    );
    await screen.findByRole("heading", { name: "接入设备采购" });
    await waitFor(() =>
      expect(screen.getByRole("tab", { name: "整改与报告" })).toHaveAttribute(
        "aria-selected",
        "true",
      ),
    );
    await user.click(screen.getByRole("tab", { name: "材料" }));
    await act(async () => {
      await router.navigate("/cases");
    });
    await screen.findByRole("heading", { name: "案件", level: 1 });
    await act(async () => {
      await router.navigate(-1);
    });
    await screen.findByRole("heading", { name: "接入设备采购" });
    expect(router.state.location.search).toContain("work_item=rem1");
    await waitFor(() =>
      expect(screen.getByRole("tab", { name: "材料" })).toHaveAttribute("aria-selected", "true"),
    );
    expect(screen.getByRole("button", { name: "选择文件" })).toBeVisible();
  });

  it("does not report zero material counts before legacy selection is confirmed", async () => {
    const api = new Service();
    api.cases.get("c1")!.material_selection = {
      version: 1,
      status: "pending_confirmation",
      document_ids: [],
      candidate_document_ids: [],
      primary_material_id: null,
    };
    open(api, "/cases/c1");
    const facts = await screen.findByLabelText("案件信息");
    expect(within(facts).queryByText("材料", { selector: "dt" })).not.toBeInTheDocument();
    expect(facts).not.toHaveTextContent(/0\s*份/);
    expect(await screen.findByRole("link", { name: "确认材料集合" })).toHaveAttribute(
      "href",
      "#case-materials",
    );
  });

  it("opens the returned run's hash when the cached workspace reuses its provider", async () => {
    const api = new Service();
    api.addReview("completed", "r1");
    const current = api.addReview("awaiting_human", "r2");
    current.previous_run_id = "r1";
    current.agent_review = {
      attempt_id: "attempt-r2-1",
      status: "partial",
      rulepack: null,
      scope: null,
      domains: null,
      gaps: [
        {
          gap_id: "gap-1",
          domain: "technical",
          capability_id: "warranty",
          mandatory: true,
          status: "open",
          reason_code: "required_source_or_field_missing",
          evidence_ids: [],
        },
      ],
      evidence: [],
      unresolved_gap_ids: ["gap-1"],
      observations: null,
    };
    const { user, router, client } = open(
      api,
      "/cases/c1/reviews/r2#agent-review-gaps",
      <App />,
      60_000,
    );
    await waitFor(() =>
      expect(document.getElementById("agent-review-gaps")).toHaveAttribute("open"),
    );
    await waitFor(() =>
      expect(document.querySelector("#agent-review-gaps > summary")).toHaveFocus(),
    );
    await openReviewSection(user, "复审对照");
    await user.click(screen.getByText("修改稿对照"));
    await user.click(await screen.findByRole("link", { name: "查看上一轮审查" }));
    await openReviewSection(user, "来源与历史");
    await screen.findByText("本次没有返回五个方面的审查结果，不能因此认为已经全部检查。");
    expect(client.getQueryData(queryKeys.review("c1", "r2", null))).toBeDefined();
    const previousProvider = document.querySelector(".page-review")?.parentElement;
    expect(previousProvider).toBeTruthy();
    await act(async () => {
      await router.navigate(-3);
    });
    await waitFor(() => expect(router.state.location.pathname).toBe("/cases/c1/reviews/r2"));
    await waitFor(() =>
      expect(document.querySelector(".page-review")?.parentElement).toBe(previousProvider),
    );
    expect(await screen.findByRole("tab", { name: "历次审查" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
  });

  it.each(["wheel", "keyboard"] as const)(
    "keeps %s-adjusted reading positions when cached review revalidation finishes",
    async (interaction) => {
      const api = new Service();
      api.addReview();
      const { user, router, client } = open(api, "/cases/c1/reviews/r1", <App />, 60_000);
      await screen.findByRole("region", { name: "审查工作区" });
      const reviewKey = queryKeys.review("c1", "r1", null);
      await waitFor(() => expect(client.getQueryState(reviewKey)?.fetchStatus).toBe("idle"));
      const pane = document.querySelector<HTMLElement>(
        ".page-review [data-review-document-scroll]",
      )!;
      const findings = document.querySelector<HTMLElement>(".page-review .review-finding-queue")!;
      expect(pane && findings).toBeTruthy();
      pane.scrollTop = 600;
      findings.scrollTop = 200;
      await openReviewSection(user, "人工办理");
      const queue = await screen.findByRole("region", { name: "人工办理" });
      await user.click(within(queue).getByRole("button", { name: /待补件/ }));
      await waitFor(() => expect(router.state.location.search).toContain("work_filter=evidence"));
      api.holdNextWorkspaceRead = true;
      const pending = client.invalidateQueries({ queryKey: reviewKey, exact: true });
      await waitFor(() => expect(api.releaseHeldWorkspace).not.toBeNull());
      await act(async () => {
        await router.navigate(-1);
      });
      await waitFor(() => expect(router.state.location.search).toBe("?drawer=record&tab=review"));
      expect(client.getQueryState(reviewKey)?.fetchStatus).toBe("fetching");
      if (interaction === "wheel") fireEvent.wheel(pane, { deltaY: 250 });
      else fireEvent.keyDown(document.body, { key: "PageDown" });
      pane.scrollTop = 175;
      findings.scrollTop = 80;
      await act(async () => {
        api.releaseHeldWorkspace!();
        await pending;
        await new Promise((resolve) => window.setTimeout(resolve, 150));
      });
      expect(pane.scrollTop).toBe(175);
      expect(findings.scrollTop).toBe(80);
    },
  );

  it.each([
    {
      name: "keeps the wheel-adjusted case position when a cached return finishes revalidating",
      mode: "wheel",
      expected: 175,
    },
    {
      name: "keeps the keyboard-adjusted case position when a cached return finishes revalidating",
      mode: "keyboard",
      expected: 175,
    },
    {
      name: "keeps the header wheel-adjusted case position when a cached return finishes revalidating",
      mode: "header-wheel",
      expected: 175,
    },
    {
      name: "keeps the header keyboard-adjusted case position when a cached return finishes revalidating",
      mode: "header-keyboard",
      expected: 175,
    },
    {
      name: "restores the case position after an uninterrupted cached return revalidates",
      mode: "uninterrupted",
      expected: 600,
    },
    {
      name: "does not restore the previous tenant's case position on a cached return",
      mode: "tenant",
      expected: 175,
    },
  ] as const)("case cached return: $name", async ({ mode, expected }) => {
    const api = new Service();
    const initialScrollY = window.scrollY;
    api.addReview();
    const { user, router, client } = open(api, "/cases/c1", <App />, 60_000);
    await screen.findByRole("heading", { name: "接入设备采购" });
    const caseKey = queryKeys.case("c1");
    await waitFor(() => expect(client.getQueryState(caseKey)?.fetchStatus).toBe("idle"));
    window.scrollTo(0, 600);
    await user.click(await screen.findByRole("link", { name: "去判断 (1)" }));
    await screen.findByRole("region", { name: "审查工作区" });
    expect(router.state.location.state.caseReadingPosition.scrollY).toBe(600);
    if (mode === "tenant") {
      api.tenant = "tenant-other";
      await client.invalidateQueries({ queryKey: queryKeys.session });
      await waitFor(() =>
        expect(client.getQueryData<{ tenant_id: string }>(queryKeys.session)?.tenant_id).toBe(
          "tenant-other",
        ),
      );
      await waitFor(() => expect(client.getQueryState(caseKey)?.fetchStatus).toBe("idle"));
    }

    const held = Promise.withResolvers<Response>();
    let requested = false;
    vi.stubGlobal("fetch", (input: RequestInfo | URL, init?: RequestInit) => {
      if (String(input) === "/api/cases/c1" && !requested) {
        requested = true;
        return held.promise;
      }
      return api.handle(input, init);
    });
    const pending = client.invalidateQueries({ queryKey: caseKey, exact: true });
    try {
      await waitFor(() => expect(requested).toBe(true));
      await user.click(screen.getByRole("link", { name: /^返回案件$/ }));
      await screen.findByRole("heading", { name: "接入设备采购" });
      expect(client.getQueryData(caseKey)).toBeDefined();
      expect(client.getQueryState(caseKey)?.fetchStatus).toBe("fetching");
      if (mode === "tenant")
        expect(router.state.location.state.caseReadingPosition).toBeUndefined();
      else expect(router.state.location.state.caseReadingPosition.scrollY).toBe(600);
      if (mode === "wheel") fireEvent.wheel(document, { deltaY: 250 });
      if (mode === "keyboard") fireEvent.keyDown(document.body, { key: "PageDown" });
      if (mode === "header-wheel") {
        const header = screen.getByRole("button", { name: "头像菜单" }).closest("header");
        expect(header).not.toBeNull();
        fireEvent.wheel(header!, { deltaY: 250 });
      }
      if (mode === "header-keyboard") {
        const button = screen.getByRole("button", { name: "头像菜单" });
        act(() => button.focus());
        fireEvent.keyDown(button, { key: "PageDown" });
      }
      window.scrollTo(0, 175);
      await act(async () => {
        held.resolve(api.json(api.cases.get("c1")));
        await pending;
        await new Promise((resolve) => window.setTimeout(resolve, 150));
      });
      expect(window.scrollY).toBe(expected);
    } finally {
      held.resolve(api.json(api.cases.get("c1")));
      await pending;
      window.scrollTo(0, initialScrollY);
    }
  });

  it.each([
    ["list", "same"],
    ["review", "same"],
    ["list", "changed"],
    ["review", "changed"],
  ] as const)("session-pending case navigation %s with %s identity", async (entry, identity) => {
    const api = new Service();
    const initialScrollY = window.scrollY;
    api.addReview();
    const { user, router, client } = open(
      api,
      "/cases?q=%E6%8E%A5%E5%85%A5&page=1&page_size=10",
      <App />,
      60_000,
    );
    await screen.findByRole("link", { name: /.+：接入设备采购/ });
    window.scrollTo(0, 430);
    await user.click(screen.getByRole("link", { name: /.+：接入设备采购/ }));
    await screen.findByRole("heading", { name: "接入设备采购" });
    await waitFor(() => expect(client.getQueryState(queryKeys.session)?.fetchStatus).toBe("idle"));
    window.scrollTo(0, 240);
    const held = Promise.withResolvers<Response>();
    let requested = false;
    vi.stubGlobal("fetch", (input: RequestInfo | URL, init?: RequestInit) => {
      if (String(input) === "/api/session" && !requested) {
        requested = true;
        return held.promise;
      }
      return api.handle(input, init);
    });
    const pending = client.invalidateQueries({ queryKey: queryKeys.session, exact: true });
    try {
      await waitFor(() =>
        expect(
          requested && client.getQueryState(queryKeys.session)?.fetchStatus === "fetching",
        ).toBe(true),
      );
      if (entry === "list") {
        await user.click(
          within(screen.getByRole("navigation", { name: "面包屑导航" })).getByRole("link", {
            name: "案件",
          }),
        );
        expect(
          await screen.findByRole("heading", { name: "正在确认案件列表" }),
        ).toBeInTheDocument();
        if (identity === "same") fireEvent.keyDown(document.body, { key: "PageDown" });
        window.scrollTo(0, 65);
      } else {
        await user.click(screen.getByRole("link", { name: "去判断 (1)" }));
        expect(router.state.location.pathname).toBe("/cases/c1/reviews/r1");
        expect(router.state.location.state.caseReadingPosition.scrollY).toBe(240);
      }
      if (identity === "changed") api.identity = "u2";
      await act(async () => {
        held.resolve(api.json(api.session()));
        await pending;
      });
      if (entry === "review") {
        await screen.findByRole("region", { name: "审查工作区" });
        window.scrollTo(0, 65);
        await user.click(screen.getByRole("link", { name: /^返回案件$/ }));
        await screen.findByRole("heading", { name: "接入设备采购" });
        if (identity === "same") await waitFor(() => expect(window.scrollY).toBe(240));
        else {
          expect(router.state.location.state.caseReadingPosition).toBeUndefined();
          expect(window.scrollY).toBe(65);
        }
        await user.click(
          within(screen.getByRole("navigation", { name: "面包屑导航" })).getByRole("link", {
            name: "案件",
          }),
        );
      }
      await screen.findByRole("heading", { name: "案件", level: 1 });
      const params = new URLSearchParams(router.state.location.search);
      if (identity === "same") {
        expect(params.get("q")).toBe("接入");
        expect(params.get("page")).toBe("1");
        expect(params.get("selected")).toBe("c1");
        await waitFor(() => expect(window.scrollY).toBe(430));
      } else {
        expect(router.state.location.search).toBe("");
        expect(window.scrollY).not.toBe(430);
      }
    } finally {
      held.resolve(api.json(api.session()));
      await pending;
      window.scrollTo(0, initialScrollY);
    }
  });

  it.each([
    ["uncached", "same"],
    ["cached", "same"],
    ["cached", "changed"],
  ] as const)("paused case return %s with %s identity", async (cache, identity) => {
    const api = new Service();
    const initialScrollY = window.scrollY;
    api.addReview();
    const { user, router, client } = open(
      api,
      "/cases?q=%E6%8E%A5%E5%85%A5&page=1&page_size=10",
      <App />,
      cache === "cached" ? 60_000 : 0,
    );
    await screen.findByRole("link", { name: /.+：接入设备采购/ });
    window.scrollTo(0, 430);
    await user.click(screen.getByRole("link", { name: /.+：接入设备采购/ }));
    await screen.findByRole("heading", { name: "接入设备采购" });
    if (cache === "uncached")
      await waitFor(() => expect(client.getQueryData(queryKeys.cases)).toBeUndefined());
    else expect(client.getQueryData(queryKeys.cases)).toBeDefined();
    await waitFor(() => expect(client.getQueryState(queryKeys.session)?.fetchStatus).toBe("idle"));

    const held = Promise.withResolvers<Response>();
    let sessionStarted = false;
    vi.stubGlobal("fetch", (input: RequestInfo | URL, init?: RequestInit) => {
      if (String(input) === "/api/session" && !sessionStarted) {
        sessionStarted = true;
        return held.promise;
      }
      return api.handle(input, init);
    });
    act(() => onlineManager.setOnline(false));
    const pending = client.invalidateQueries({ queryKey: queryKeys.session, exact: true });
    const caseReads = api.requests.filter((entry) => entry.key === "GET /api/cases").length;
    try {
      await waitFor(() =>
        expect(client.getQueryState(queryKeys.session)?.fetchStatus).toBe("paused"),
      );
      await user.click(
        within(screen.getByRole("navigation", { name: "面包屑导航" })).getByRole("link", {
          name: "案件",
        }),
      );
      await waitFor(() =>
        expect(client.getQueryState(queryKeys.cases)?.fetchStatus).toBe("paused"),
      );
      expect(client.getQueryState(queryKeys.cases)?.status).toBe(
        cache === "cached" ? "success" : "pending",
      );
      expect(api.requests.filter((entry) => entry.key === "GET /api/cases")).toHaveLength(
        caseReads,
      );
      expect(new URLSearchParams(router.state.location.search).get("selected")).toBe("c1");
      expect(screen.getByRole("heading", { name: "正在确认案件列表" })).toBeInTheDocument();
      window.scrollTo(0, 65);
      if (identity === "changed") api.identity = "u2";
      act(() => onlineManager.setOnline(true));
      await waitFor(() => expect(sessionStarted).toBe(true));
      await waitFor(() => expect(client.getQueryState(queryKeys.cases)?.fetchStatus).toBe("idle"));
      expect(screen.getByRole("heading", { name: "正在确认案件列表" })).toBeInTheDocument();
      await act(async () => {
        held.resolve(api.json(api.session()));
        await pending;
      });
      await screen.findByRole("heading", { name: "案件", level: 1 });
      const params = new URLSearchParams(router.state.location.search);
      if (identity === "same") {
        expect(params.get("q")).toBe("接入");
        expect(params.get("page")).toBe("1");
        expect(params.get("selected")).toBe("c1");
        await waitFor(() => expect(window.scrollY).toBe(430));
      } else {
        expect(router.state.location.search).toBe("");
        expect(window.scrollY).not.toBe(430);
      }
    } finally {
      held.resolve(api.json(api.session()));
      act(() => onlineManager.setOnline(true));
      await pending;
      window.scrollTo(0, initialScrollY);
    }
  });

  it("preserves a direct case selection while its list query is paused", async () => {
    const api = new Service();
    const { router, client } = open(api, "/cases/c1");
    await screen.findByRole("heading", { name: "接入设备采购" });
    expect(client.getQueryData(queryKeys.cases)).toBeUndefined();
    try {
      act(() => onlineManager.setOnline(false));
      await act(async () => {
        await router.navigate("/cases?q=%E6%8E%A5%E5%85%A5&selected=c1");
      });
      await waitFor(() =>
        expect(client.getQueryState(queryKeys.cases)?.fetchStatus).toBe("paused"),
      );
      await act(async () => {
        await new Promise((resolve) => window.setTimeout(resolve, 100));
      });
      expect(new URLSearchParams(router.state.location.search).get("selected")).toBe("c1");
      act(() => onlineManager.setOnline(true));
      await waitFor(() => expect(client.getQueryState(queryKeys.cases)?.status).toBe("success"));
      expect(new URLSearchParams(router.state.location.search).get("selected")).toBe("c1");
    } finally {
      act(() => onlineManager.setOnline(true));
    }
  });

  it.each([403, 503] as const)(
    "case return error %s remains visible instead of loading",
    async (status) => {
      const api = new Service();
      const { user, client } = open(api, "/cases?q=%E6%8E%A5%E5%85%A5");
      await user.click(await screen.findByRole("link", { name: /.+：接入设备采购/ }));
      await screen.findByRole("heading", { name: "接入设备采购" });
      await waitFor(() => expect(client.getQueryData(queryKeys.cases)).toBeUndefined());
      api.fail("GET /api/cases", status);
      await user.click(
        within(screen.getByRole("navigation", { name: "面包屑导航" })).getByRole("link", {
          name: "案件",
        }),
      );
      const title = status === 403 ? "没有权限查看案件列表" : "案件列表没有加载";
      expect(await screen.findByRole("heading", { name: title })).toBeInTheDocument();
      expect(screen.queryByRole("heading", { name: "正在确认案件列表" })).not.toBeInTheDocument();
    },
  );

  it.each(["cases", "session"] as const)(
    "list position survives a background %s refresh",
    async (refresh) => {
      const api = new Service();
      const initialScrollY = window.scrollY;
      api.addReview();
      const { user, client } = open(api, "/cases?q=%E6%8E%A5%E5%85%A5&page=1", <App />, 60_000);
      await screen.findByRole("link", { name: /.+：接入设备采购/ });
      window.scrollTo(0, 430);
      await user.click(screen.getByRole("link", { name: /.+：接入设备采购/ }));
      await screen.findByRole("heading", { name: "接入设备采购" });
      window.scrollTo(0, 0);
      await user.click(
        within(screen.getByRole("navigation", { name: "面包屑导航" })).getByRole("link", {
          name: "案件",
        }),
      );
      await screen.findByRole("heading", { name: "案件", level: 1 });
      await waitFor(() => expect(window.scrollY).toBe(430));
      window.scrollTo(0, 800);

      const held = Promise.withResolvers<void>();
      const endpoint = refresh === "cases" ? "/api/cases" : "/api/session";
      const key = refresh === "cases" ? queryKeys.cases : queryKeys.session;
      let requested = false;
      vi.stubGlobal("fetch", async (input: RequestInfo | URL, init?: RequestInit) => {
        if (String(input) === endpoint && !requested) {
          requested = true;
          await held.promise;
        }
        return api.handle(input, init);
      });
      const pending = client.invalidateQueries({ queryKey: key, exact: true });
      try {
        await waitFor(() =>
          expect(requested && client.getQueryState(key)?.fetchStatus === "fetching").toBe(true),
        );
        await act(async () => {
          held.resolve();
          await pending;
          await new Promise((resolve) => window.setTimeout(resolve, 150));
        });
        expect(window.scrollY).toBe(800);
      } finally {
        held.resolve();
        await pending;
        window.scrollTo(0, initialScrollY);
      }
    },
  );

  it("uses the latest list position when returning to the same history entry", async () => {
    const api = new Service();
    const initialScrollY = window.scrollY;
    api.addReview();
    const { user, router } = open(api, "/cases?q=%E6%8E%A5%E5%85%A5&page=1", <App />, 60_000);
    try {
      await screen.findByRole("link", { name: /.+：接入设备采购/ });
      window.scrollTo(0, 430);
      await user.click(screen.getByRole("link", { name: /.+：接入设备采购/ }));
      await screen.findByRole("heading", { name: "接入设备采购" });
      window.scrollTo(0, 0);
      await user.click(
        within(screen.getByRole("navigation", { name: "面包屑导航" })).getByRole("link", {
          name: "案件",
        }),
      );
      await screen.findByRole("heading", { name: "案件", level: 1 });
      await waitFor(() => expect(window.scrollY).toBe(430));
      const entry = router.state.location.key;
      window.scrollTo(0, 800);
      await user.click(screen.getByRole("link", { name: /.+：接入设备采购/ }));
      await screen.findByRole("heading", { name: "接入设备采购" });
      window.scrollTo(0, 0);
      await act(async () => {
        await router.navigate(-1);
      });
      await screen.findByRole("heading", { name: "案件", level: 1 });
      expect(router.state.location.key).toBe(entry);
      await waitFor(() => expect(window.scrollY).toBe(800));
    } finally {
      window.scrollTo(0, initialScrollY);
    }
  });

  it.each(["none", "wheel", "keyboard", "queued", "leavePending"] as const)(
    "initial declared list position after %s during refresh",
    async (interaction) => {
      const api = new Service();
      const initialScrollY = window.scrollY;
      api.addReview();
      const { user, client, router } = open(
        api,
        "/cases?q=%E6%8E%A5%E5%85%A5&page=1",
        <App />,
        60_000,
      );
      await screen.findByRole("link", { name: /.+：接入设备采购/ });
      window.scrollTo(0, 430);
      await user.click(screen.getByRole("link", { name: /.+：接入设备采购/ }));
      await screen.findByRole("heading", { name: "接入设备采购" });
      window.scrollTo(0, 0);
      const frames = new Map<number, FrameRequestCallback>();
      let frameId = 1_000_000;
      const cancelFrame = window.cancelAnimationFrame.bind(window);
      const raf = vi.spyOn(window, "requestAnimationFrame").mockImplementation((callback) => {
        frameId += 1;
        frames.set(frameId, callback);
        return frameId;
      });
      const cancel = vi.spyOn(window, "cancelAnimationFrame").mockImplementation((id) => {
        if (frames.has(id)) frames.delete(id);
        else cancelFrame(id);
      });
      const held = Promise.withResolvers<void>();
      let requested = false;
      try {
        await user.click(
          within(screen.getByRole("navigation", { name: "面包屑导航" })).getByRole("link", {
            name: "案件",
          }),
        );
        await screen.findByRole("heading", { name: "案件", level: 1 });
        expect(window.scrollY).toBe(0);
        expect(frames.size).toBeGreaterThan(0);
        vi.stubGlobal("fetch", async (input: RequestInfo | URL, init?: RequestInit) => {
          if (String(input) === "/api/cases" && !requested) {
            requested = true;
            await held.promise;
          }
          return api.handle(input, init);
        });
        const pending = client.invalidateQueries({ queryKey: queryKeys.cases, exact: true });
        await waitFor(() =>
          expect(
            requested && client.getQueryState(queryKeys.cases)?.fetchStatus === "fetching",
          ).toBe(true),
        );
        await act(async () => {
          await new Promise((resolve) => window.setTimeout(resolve, 50));
        });
        if (
          interaction === "wheel" ||
          interaction === "keyboard" ||
          interaction === "leavePending"
        ) {
          if (interaction === "keyboard") {
            const search = screen.getByRole("searchbox", { name: "搜索案件" });
            act(() => search.focus());
            fireEvent.keyDown(search, { key: "PageDown" });
          } else fireEvent.wheel(document, { deltaY: 400 });
          window.scrollTo(0, 800);
        }
        if (interaction === "leavePending") {
          raf.mockRestore();
          cancel.mockRestore();
          frames.clear();
          const entry = router.state.location.key;
          await user.click(screen.getByRole("link", { name: /.+：接入设备采购/ }));
          await screen.findByRole("heading", { name: "接入设备采购" });
          window.scrollTo(0, 0);
          await act(async () => {
            held.resolve();
            await pending;
          });
          await act(async () => {
            await router.navigate(-1);
          });
          await screen.findByRole("heading", { name: "案件", level: 1 });
          expect(router.state.location.key).toBe(entry);
          await waitFor(() => expect(window.scrollY).toBe(800));
          return;
        }
        await act(async () => {
          held.resolve();
          await pending;
        });
        if (interaction !== "wheel" && interaction !== "keyboard")
          await waitFor(() => expect(frames.size).toBeGreaterThan(0));
        else
          await act(async () => {
            await new Promise((resolve) => window.setTimeout(resolve, 50));
          });
        if (interaction === "queued") {
          fireEvent.wheel(document, { deltaY: 400 });
          window.scrollTo(0, 800);
        }
        await act(async () => {
          for (let pass = 0; pass < 10 && frames.size; pass += 1) {
            const callbacks = [...frames.values()];
            frames.clear();
            for (const callback of callbacks) callback(performance.now());
          }
        });
        expect(window.scrollY).toBe(interaction === "none" ? 430 : 800);
        if (interaction !== "none") {
          raf.mockRestore();
          cancel.mockRestore();
          frames.clear();
          const entry = router.state.location.key;
          await user.click(screen.getByRole("link", { name: /.+：接入设备采购/ }));
          await screen.findByRole("heading", { name: "接入设备采购" });
          window.scrollTo(0, 0);
          await act(async () => {
            await router.navigate(-1);
          });
          await screen.findByRole("heading", { name: "案件", level: 1 });
          expect(router.state.location.key).toBe(entry);
          await waitFor(() => expect(window.scrollY).toBe(800));
        }
      } finally {
        held.resolve();
        raf.mockRestore();
        cancel.mockRestore();
        frames.clear();
        window.scrollTo(0, initialScrollY);
      }
    },
  );

  it.each(["pointer", "keyboard"] as const)(
    "retry preserves the list return position after a 503 with %s",
    async (input) => {
      const api = new Service();
      const initialScrollY = window.scrollY;
      const { user, client } = open(api, "/cases?q=%E6%8E%A5%E5%85%A5&page=1");
      try {
        await screen.findByRole("link", { name: /.+：接入设备采购/ });
        window.scrollTo(0, 430);
        await user.click(screen.getByRole("link", { name: /.+：接入设备采购/ }));
        await screen.findByRole("heading", { name: "接入设备采购" });
        await waitFor(() => expect(client.getQueryData(queryKeys.cases)).toBeUndefined());
        api.fail("GET /api/cases", 503);
        window.scrollTo(0, 0);
        await user.click(
          within(screen.getByRole("navigation", { name: "面包屑导航" })).getByRole("link", {
            name: "案件",
          }),
        );
        await screen.findByRole("heading", { name: "案件列表没有加载" });
        const retry = screen.getByRole("button", { name: "重试" });
        if (input === "keyboard") {
          act(() => retry.focus());
          await user.keyboard("{Enter}");
        } else await user.click(retry);
        await screen.findByRole("heading", { name: "案件", level: 1 });
        await waitFor(() => expect(window.scrollY).toBe(430));
      } finally {
        window.scrollTo(0, initialScrollY);
      }
    },
  );

  it("retry preserves the case return position after a 503", async () => {
    const api = new Service();
    const initialScrollY = window.scrollY;
    api.addReview();
    const { user, client } = open(api, "/cases/c1", <App />, 60_000);
    try {
      await screen.findByRole("heading", { name: "接入设备采购" });
      window.scrollTo(0, 600);
      await user.click(await screen.findByRole("link", { name: "去判断 (1)" }));
      await screen.findByRole("region", { name: "审查工作区" });
      await waitFor(() =>
        expect(client.getQueryState(queryKeys.case("c1"))?.fetchStatus).toBe("idle"),
      );
      api.fail("GET /api/cases/c1", 503);
      window.scrollTo(0, 0);
      await user.click(screen.getByRole("link", { name: /^返回案件$/ }));
      await screen.findByRole("heading", { name: "案件没有加载" });
      await user.click(screen.getByRole("button", { name: "重试" }));
      await screen.findByRole("heading", { name: "接入设备采购" });
      await waitFor(() => expect(window.scrollY).toBe(600));
    } finally {
      window.scrollTo(0, initialScrollY);
    }
  });

  it("retry preserves the review pane positions after a 503", async () => {
    const api = new Service();
    api.addReview();
    const { user, router, client } = open(api, "/cases/c1/reviews/r1", <App />, 60_000);
    await screen.findByRole("region", { name: "审查工作区" });
    const key = queryKeys.review("c1", "r1", null);
    await waitFor(() => expect(client.getQueryState(key)?.fetchStatus).toBe("idle"));
    const pane = document.querySelector<HTMLElement>(".page-review [data-review-document-scroll]")!;
    const findings = document.querySelector<HTMLElement>(".page-review .review-finding-queue")!;
    expect(pane && findings).toBeTruthy();
    pane.scrollTop = 600;
    findings.scrollTop = 200;
    await user.click(screen.getByRole("link", { name: /^返回案件$/ }));
    await screen.findByRole("heading", { name: "接入设备采购" });
    api.fail("GET /api/cases/c1/reviews/r1", 503);
    await act(async () => {
      await router.navigate(-1);
    });
    await screen.findByRole("heading", { name: "审查工作区没有加载" });
    await user.click(screen.getByRole("button", { name: "重试" }));
    await screen.findByRole("region", { name: "审查工作区" });
    const restoredPane = document.querySelector<HTMLElement>(
      ".page-review [data-review-document-scroll]",
    )!;
    const restoredFindings = document.querySelector<HTMLElement>(
      ".page-review .review-finding-queue",
    )!;
    await waitFor(() => expect(restoredPane.scrollTop).toBe(600));
    expect(restoredFindings.scrollTop).toBe(200);
  });

  it("retry preserves the remediation return review position after a 503", async () => {
    const api = new Service();
    addSubmittedRemediation(api, [evaluation()]);
    const { user, router } = open(api, "/cases/c1/reviews/r2", <App />, 60_000);
    await openReviewSection(user, "人工办理");
    const queue = await screen.findByRole("region", { name: "人工办理" });
    await user.click(await within(queue).findByRole("button", { name: "待整改：1" }));
    const pane = document.querySelector<HTMLElement>(".page-review [data-review-document-scroll]")!;
    const findings = document.querySelector<HTMLElement>(".page-review .review-finding-queue")!;
    expect(pane && findings).toBeTruthy();
    pane.scrollTop = 600;
    findings.scrollTop = 200;
    await user.click(within(queue).getByRole("button", { name: "查看整改记录" }));
    const back = await screen.findByRole("link", { name: "返回人工办理" });
    expect(back.getAttribute("href")).toContain("attempt_id=attempt-r2-1");
    expect(router.state.location.state.reviewReadingPosition).toMatchObject({
      caseId: "c1",
      runId: "r2",
      attemptId: "attempt-r2-1",
      documentScroll: 600,
      findingScroll: 200,
    });
    api.fail("GET /api/cases/c1/reviews/r2?attempt_id=attempt-r2-1", 503);
    await user.click(back);
    await screen.findByRole("heading", { name: "审查工作区没有加载" });
    await user.click(screen.getByRole("button", { name: "重试" }));
    await screen.findByRole("region", { name: "审查工作区" });
    const restoredPane = document.querySelector<HTMLElement>(
      ".page-review [data-review-document-scroll]",
    )!;
    const restoredFindings = document.querySelector<HTMLElement>(
      ".page-review .review-finding-queue",
    )!;
    await waitFor(() => expect(restoredPane.scrollTop).toBe(600));
    expect(restoredFindings.scrollTop).toBe(200);
  });

  it("preserves the authorized case list route through the review and back", async () => {
    const api = new Service();
    api.addReview();
    const { user, router } = open(api, "/cases?q=%E6%8E%A5%E5%85%A5&page=1&page_size=10");
    await user.click(await screen.findByRole("link", { name: /.+：接入设备采购/ }));
    await user.click(await screen.findByRole("link", { name: "去判断 (1)" }));
    expect(await screen.findByRole("region", { name: "审查工作区" })).toBeInTheDocument();
    await user.click(screen.getByRole("link", { name: /^返回案件$/ }));
    await user.click(
      await within(screen.getByRole("navigation", { name: "面包屑导航" })).findByRole("link", {
        name: "案件",
      }),
    );
    await screen.findByRole("heading", { name: "案件", level: 1 });
    const params = new URLSearchParams(router.state.location.search);
    expect(params.get("q")).toBe("接入");
    expect(params.get("page")).toBe("1");
    expect(params.get("selected")).toBe("c1");
  });

  it("preserves the case list return through the workspace case-details link", async () => {
    const api = new Service();
    api.evidenceWorkbench = true;
    api.addReview();
    const { user, router } = open(api, "/cases?q=%E6%8E%A5%E5%85%A5&page=1&page_size=10");
    await user.click(await screen.findByRole("link", { name: /.+：接入设备采购/ }));
    await user.click(await screen.findByRole("link", { name: "去判断 (1)" }));
    await openReviewSection(user, "来源与历史");
    await user.click(await screen.findByRole("link", { name: "案件详情" }));
    await user.click(
      await within(screen.getByRole("navigation", { name: "面包屑导航" })).findByRole("link", {
        name: "案件",
      }),
    );
    await screen.findByRole("heading", { name: "案件", level: 1 });
    const params = new URLSearchParams(router.state.location.search);
    expect(params.get("q")).toBe("接入");
    expect(params.get("page")).toBe("1");
    expect(params.get("selected")).toBe("c1");
  });

  it("does not return to a former tenant's list state after the session changes", async () => {
    const api = new Service();
    api.addReview();
    const { user, router, client } = open(api, "/cases?q=%E6%8E%A5%E5%85%A5&page=1");
    await user.click(await screen.findByRole("link", { name: /.+：接入设备采购/ }));
    await user.click(await screen.findByRole("link", { name: "去判断 (1)" }));
    await screen.findByRole("region", { name: "审查工作区" });
    api.tenant = "tenant-other";
    await client.invalidateQueries({ queryKey: ["session"] });
    await waitFor(() =>
      expect(client.getQueryData<{ tenant_id: string }>(queryKeys.session)?.tenant_id).toBe(
        "tenant-other",
      ),
    );
    await user.click(await screen.findByRole("link", { name: /^返回案件$/ }));
    await user.click(
      await within(screen.getByRole("navigation", { name: "面包屑导航" })).findByRole("link", {
        name: "案件",
      }),
    );
    await screen.findByRole("heading", { name: "案件", level: 1 });
    expect(router.state.location.search).toBe("");
  });

  it("keeps both source drafts and the linked task when the form selector changes sources", async () => {
    const api = new Service();
    prepareTwoSupplementSources(api);
    const { user } = open(api, "/cases/c1/reviews/r1");
    await selectSupplementSource(user, "A");
    await user.type(screen.getByLabelText("任务名称"), "任务 A");
    await user.type(screen.getByLabelText("需要补充的问题"), "问题 A");
    await selectSupplementSource(user, "B");
    await fillSupplementSource(user, "B");
    api.fail("POST /api/cases/c1/evidence-requests", 503);
    await user.click(screen.getByRole("button", { name: "创建任务并发起请求" }));
    expect(await screen.findByText(/已关联任务“任务 B”/)).toBeVisible();
    await selectSupplementSource(user, "A");
    expect(screen.getByLabelText("任务名称")).toHaveValue("任务 A");
    expect(screen.getByLabelText("需要补充的问题")).toHaveValue("问题 A");
    await chooseOption(
      user,
      screen.getByRole("combobox", { name: "缺失检查" }),
      /来源 B 的付款事项/,
    );
    expect(screen.getByLabelText("任务名称")).toHaveValue("任务 B");
    expect(screen.getByLabelText("需要补充的问题")).toHaveValue("问题 B");
    expect(await screen.findByText(/已关联任务“任务 B”/)).toBeVisible();
    expect(api.evidenceTasks).toHaveLength(1);
    await selectSupplementSource(user, "A");
    expect(screen.getByLabelText("任务名称")).toHaveValue("任务 A");
    expect(screen.getByLabelText("需要补充的问题")).toHaveValue("问题 A");
  });

  it("does not display source A success after switching to source B", async () => {
    const api = new Service();
    prepareTwoSupplementSources(api);
    const { user } = open(api, "/cases/c1/reviews/r1");
    await selectSupplementSource(user, "A");
    await fillSupplementSource(user, "A");
    await user.click(screen.getByRole("button", { name: "创建任务并发起请求" }));
    expect(await screen.findByText("补充材料请求已创建。")).toBeVisible();
    await selectSupplementSource(user, "B");
    expect(screen.queryByText("补充材料请求已创建。")).not.toBeInTheDocument();
    expect(screen.getByLabelText("任务名称")).toHaveValue("");
  });

  it.each(["success", "failure"] as const)(
    "does not publish late source A %s into source B",
    async (outcome) => {
      const api = new Service();
      prepareTwoSupplementSources(api);
      const { user } = open(api, "/cases/c1/reviews/r1");
      await selectSupplementSource(user, "B");
      await fillSupplementSource(user, "B");
      api.fail("POST /api/cases/c1/evidence-requests", 503);
      await user.click(screen.getByRole("button", { name: "创建任务并发起请求" }));
      expect(await screen.findByText(/已关联任务“任务 B”/)).toBeVisible();
      await selectSupplementSource(user, "A");
      await fillSupplementSource(user, "A");
      api.holdNextEvidenceResponse = outcome;
      await user.click(screen.getByRole("button", { name: "创建任务并发起请求" }));
      await waitFor(() => expect(api.releaseHeldEvidence).toBeTypeOf("function"));
      try {
        await selectSupplementSource(user, "B");
        expect(screen.getByLabelText("需要补充的问题")).toHaveValue("问题 B");
        act(() => api.releaseHeldEvidence?.());
        const retry = await screen.findByRole("button", { name: "重试创建补充请求" });
        await waitFor(() => expect(retry).toBeEnabled());
        expect(screen.getByLabelText("需要补充的问题")).toHaveValue("问题 B");
        expect(await screen.findByText(/已关联任务“任务 B”/)).toBeVisible();
        expect(screen.queryByText("补充材料请求已创建。")).not.toBeInTheDocument();
        expect(screen.queryByText("来源 A 延迟失败")).not.toBeInTheDocument();
        expect(api.evidenceTasks).toHaveLength(2);
        await user.click(retry);
        expect(await screen.findByText("补充材料请求已创建。")).toBeVisible();
        expect(api.evidenceTasks).toHaveLength(2);
        const requests = api.requests.filter(
          (entry) => entry.key === "POST /api/cases/c1/evidence-requests",
        );
        expect(requests).toHaveLength(3);
        expect(requests[2]?.input).toMatchObject({
          task_id: api.evidenceTasks[0]?.id,
          source_evaluation_id: "source-b",
        });
        expect(api.evidenceRequests).toHaveLength(outcome === "success" ? 2 : 1);
      } finally {
        api.releaseHeldEvidence?.();
      }
    },
  );

  it.each([401, 403] as const)(
    "clears only source A after a delayed %s rejection while editing source B",
    async (status) => {
      const api = new Service();
      prepareTwoSupplementSources(api);
      const { user, client } = open(api, "/cases/c1/reviews/r1");
      const actor = await waitFor(() => {
        const value = client.getQueryData<import("./api/types").Actor>(queryKeys.session);
        expect(value).toBeDefined();
        return value!;
      });
      const scope = evidenceDraftScope(actorReadContextKey(actor), "c1", "r1", "attempt-r1-1")!;
      await selectSupplementSource(user, "A");
      await fillSupplementSource(user, "A");
      api.holdNextEvidenceResponse = status === 401 ? "denied-401" : "denied-403";
      await user.click(screen.getByRole("button", { name: "创建任务并发起请求" }));
      await waitFor(() => expect(api.releaseHeldEvidence).toBeTypeOf("function"));
      try {
        const deniedKey = readEvidenceDraft(scope, "evaluation:source-a").requestKey;
        expect(deniedKey).toBeTruthy();
        await selectSupplementSource(user, "B");
        await fillSupplementSource(user, "B");
        api.fail("POST /api/cases/c1/evidence-requests", 503);
        await user.click(screen.getByRole("button", { name: "创建任务并发起请求" }));
        expect(await screen.findByText(/已关联任务“任务 B”/)).toBeVisible();
        const otherKey = readEvidenceDraft(scope, "evaluation:source-b").requestKey;
        expect(otherKey).toBeTruthy();
        act(() => api.releaseHeldEvidence?.());
        await waitFor(() =>
          expect(readEvidenceDraft(scope, "evaluation:source-a").question).toBe(""),
        );
        expect(readEvidenceDraft(scope, "evaluation:source-a")).toMatchObject({
          requestKey: null,
          task: null,
          operation: 0,
        });
        expect(screen.getByLabelText("任务名称")).toHaveValue("任务 B");
        expect(screen.getByLabelText("需要补充的问题")).toHaveValue("问题 B");
        expect(readEvidenceDraft(scope, "evaluation:source-b")).toMatchObject({
          question: "问题 B",
          requestKey: otherKey,
        });
        await selectSupplementSource(user, "A");
        expect(screen.getByLabelText("任务名称")).toHaveValue("");
        expect(screen.getByLabelText("需要补充的问题")).toHaveValue("");
        expect(screen.queryByText(/已关联任务“任务 A”/)).not.toBeInTheDocument();
        await selectSupplementSource(user, "B");
        const retry = await screen.findByRole("button", { name: "重试创建补充请求" });
        await waitFor(() => expect(retry).toBeEnabled());
        await user.click(retry);
        expect(await screen.findByText("补充材料请求已创建。")).toBeVisible();
        expect(api.evidenceTasks).toHaveLength(2);
        const posts = api.requests.filter(
          (entry) => entry.key === "POST /api/cases/c1/evidence-requests",
        );
        expect(posts).toHaveLength(3);
        expect(posts[1]?.headers.get("Idempotency-Key")).toBe(otherKey);
        expect(posts[2]?.headers.get("Idempotency-Key")).toBe(otherKey);
        expect(posts[2]?.input).toMatchObject({
          task_id: api.evidenceTasks[1]?.id,
          source_evaluation_id: "source-b",
        });
      } finally {
        api.releaseHeldEvidence?.();
      }
    },
  );

  it("keeps source B when the active source A request is forbidden", async () => {
    const api = new Service();
    prepareTwoSupplementSources(api);
    const { user } = open(api, "/cases/c1/reviews/r1");
    await selectSupplementSource(user, "B");
    await fillSupplementSource(user, "B");
    await selectSupplementSource(user, "A");
    await fillSupplementSource(user, "A");
    api.fail("POST /api/cases/c1/evidence-requests", 403);
    await user.click(screen.getByRole("button", { name: "创建任务并发起请求" }));
    expect(await screen.findByText(/补件办理访问受限/)).toBeVisible();
    await selectSupplementSource(user, "B");
    expect(screen.getByLabelText("任务名称")).toHaveValue("任务 B");
    expect(screen.getByLabelText("需要补充的问题")).toHaveValue("问题 B");
    expect(api.evidenceTasks).toHaveLength(1);
    expect(
      api.requests.filter((entry) => entry.key === "POST /api/cases/c1/evidence-requests"),
    ).toHaveLength(1);
  });

  it.each(["503", "network"] as const)(
    "retains the supplement draft after task failure and temporary session %s",
    async (failure) => {
      const api = new Service();
      prepareSupplementReview(api);
      const { user } = open(api, "/cases/c1/reviews/r1");
      await prepareSupplementDraft(user);
      const originalForm = screen.getByLabelText("任务名称").closest("form")!;
      api.fail("POST /api/cases/c1/tasks", 503);
      if (failure === "503") api.fail("GET /api/session", 503);
      else api.networkFailures.add("GET /api/session");
      await user.click(screen.getByRole("button", { name: "创建任务并发起请求" }));
      expect(await screen.findByRole("heading", { name: "无法连接审查服务" })).toBeVisible();
      expect(originalForm.isConnected).toBe(false);
      expect(api.requests.filter((entry) => entry.key === "POST /api/cases/c1/tasks")).toHaveLength(
        1,
      );
      expect(
        api.requests.filter((entry) => entry.key === "POST /api/cases/c1/evidence-requests"),
      ).toHaveLength(0);
      await user.click(screen.getByRole("button", { name: "重试" }));
      await screen.findByRole("region", { name: "审查工作区" });
      await openReviewSection(user, "覆盖范围");
      expect.soft(await screen.findByLabelText("任务名称")).toHaveValue("补充质保资料");
      expect.soft(screen.getByLabelText("需要补充的问题")).toHaveValue("请提供质保期限依据");
      expect(api.requests.filter((entry) => entry.key === "POST /api/cases/c1/tasks")).toHaveLength(
        1,
      );
    },
  );

  it("retains the created task and retries only the request after temporary session 503", async () => {
    const api = new Service();
    prepareSupplementReview(api);
    api.fail("POST /api/cases/c1/evidence-requests", 503);
    const { user, client } = open(api, "/cases/c1/reviews/r1");
    await prepareSupplementDraft(user);
    const caseReads = api.requests.filter((entry) => entry.key === "GET /api/cases/c1").length;
    await user.click(screen.getByRole("button", { name: "创建任务并发起请求" }));
    expect(await screen.findByText(/已关联任务/)).toBeVisible();
    expect(
      api.requests.filter((entry) => entry.key === "GET /api/cases/c1").length,
    ).toBeGreaterThan(caseReads);
    const originalForm = screen.getByLabelText("任务名称").closest("form")!;
    expect(api.evidenceTasks).toHaveLength(1);
    expect(
      api.requests.filter((entry) => entry.key === "POST /api/cases/c1/evidence-requests"),
    ).toHaveLength(1);
    api.fail("GET /api/session", 503);
    act(() => {
      void client.invalidateQueries({ queryKey: queryKeys.session });
    });
    expect(await screen.findByRole("heading", { name: "无法连接审查服务" })).toBeVisible();
    expect(originalForm.isConnected).toBe(false);
    expect(api.requests.filter((entry) => entry.key === "POST /api/cases/c1/tasks")).toHaveLength(
      1,
    );
    await user.click(screen.getByRole("button", { name: "重试" }));
    await screen.findByRole("region", { name: "审查工作区" });
    await openReviewSection(user, "覆盖范围");
    await screen.findByRole("heading", { name: "发起补充材料请求" });
    const restoredTask = screen.queryByText(/已关联任务/);
    expect.soft(restoredTask).toBeInTheDocument();
    expect.soft(screen.getByLabelText("需要补充的问题")).toHaveValue("请提供质保期限依据");
    expect(api.requests.filter((entry) => entry.key === "POST /api/cases/c1/tasks")).toHaveLength(
      1,
    );
    expect(
      api.requests.filter((entry) => entry.key === "POST /api/cases/c1/evidence-requests"),
    ).toHaveLength(1);
    if (restoredTask) {
      await user.click(screen.getByRole("button", { name: "重试创建补充请求" }));
      expect(await screen.findByText("补充材料请求已创建。")).toBeVisible();
      expect(api.requests.filter((entry) => entry.key === "POST /api/cases/c1/tasks")).toHaveLength(
        1,
      );
      const requestCalls = api.requests.filter(
        (entry) => entry.key === "POST /api/cases/c1/evidence-requests",
      );
      expect(requestCalls).toHaveLength(2);
      expect(requestCalls[1]?.input).toEqual(requestCalls[0]?.input);
      expect(requestCalls[1]?.headers.get("Idempotency-Key")).toBe(
        requestCalls[0]?.headers.get("Idempotency-Key"),
      );
    }
  });

  it("does not continue an old task-to-request command after a session failure and recovery", async () => {
    const api = new Service();
    prepareSupplementReview(api);
    api.holdNextTaskResponse = true;
    const { user, client } = open(api, "/cases/c1/reviews/r1");
    await prepareSupplementDraft(user);
    await user.click(screen.getByRole("button", { name: "创建任务并发起请求" }));
    await waitFor(() => expect(api.evidenceTasks).toHaveLength(1));
    try {
      api.fail("GET /api/session", 503);
      act(() => {
        void client.invalidateQueries({ queryKey: queryKeys.session });
      });
      expect(await screen.findByRole("heading", { name: "无法连接审查服务" })).toBeVisible();
      expect(
        api.requests.filter((entry) => entry.key === "POST /api/cases/c1/evidence-requests"),
      ).toHaveLength(0);
      await user.click(screen.getByRole("button", { name: "重试" }));
      await screen.findByRole("region", { name: "审查工作区" });
      act(() => api.releaseHeldTask?.());
      await waitFor(() => expect(client.isMutating()).toBe(0));
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 50));
      });
      expect(
        api.requests.filter((entry) => entry.key === "POST /api/cases/c1/evidence-requests"),
      ).toHaveLength(0);
      await openReviewSection(user, "覆盖范围");
      const retry = await screen.findByRole("button", { name: "重试创建补充请求" });
      await waitFor(() => expect(retry).toBeEnabled());
      await user.click(retry);
      expect(await screen.findByText("补充材料请求已创建。")).toBeVisible();
      expect(api.requests.filter((entry) => entry.key === "POST /api/cases/c1/tasks")).toHaveLength(
        1,
      );
      const requests = api.requests.filter(
        (entry) => entry.key === "POST /api/cases/c1/evidence-requests",
      );
      expect(requests).toHaveLength(1);
      expect(requests[0]?.input).toMatchObject({
        task_id: api.evidenceTasks[0]?.id,
        task_version: api.evidenceTasks[0]?.version,
      });
    } finally {
      api.releaseHeldTask?.();
    }
  });

  it("finishes the same-context task and request without an interruption", async () => {
    const api = new Service();
    prepareSupplementReview(api);
    const { user } = open(api, "/cases/c1/reviews/r1");
    await prepareSupplementDraft(user);
    await user.click(screen.getByRole("button", { name: "创建任务并发起请求" }));
    expect(await screen.findByText("补充材料请求已创建。", {}, { timeout: 5000 })).toBeVisible();
    expect(api.requests.filter((entry) => entry.key === "POST /api/cases/c1/tasks")).toHaveLength(
      1,
    );
    const requests = api.requests.filter(
      (entry) => entry.key === "POST /api/cases/c1/evidence-requests",
    );
    expect(requests).toHaveLength(1);
    expect(requests[0]?.input).toMatchObject({
      task_id: api.evidenceTasks[0]?.id,
      task_version: api.evidenceTasks[0]?.version,
    });
  });

  it("leaves normally after opening a preselected source without editing", async () => {
    const api = new Service();
    prepareSupplementReview(api);
    const { user } = open(api, "/cases/c1/reviews/r1");
    await openReviewSection(user, "人工办理");
    const queue = await screen.findByRole("region", { name: "人工办理" });
    await user.click(await within(queue).findByRole("button", { name: /待补件/ }));
    await user.click(await within(queue).findByRole("button", { name: "查看补件来源" }));
    expect(await screen.findByRole("heading", { name: "发起补充材料请求" })).toBeVisible();
    await navigateFromReviewToCases(user);
    expect(await screen.findByRole("heading", { name: "案件" })).toBeVisible();
    expect(screen.queryByText("有未提交的草稿")).not.toBeInTheDocument();
  });

  it("protects an edited supplement draft when leaving the review", async () => {
    const api = new Service();
    prepareSupplementReview(api);
    const { user, client, router } = open(api, "/cases/c1/reviews/r1");
    await prepareSupplementDraft(user);
    const actor = client.getQueryData<import("./api/types").Actor>(queryKeys.session)!;
    expect(
      hasEvidenceDraft(evidenceDraftScope(actorReadContextKey(actor), "c1", "r1", "attempt-r1-1")),
    ).toBe(true);
    const beforeUnload = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(beforeUnload);
    expect(beforeUnload.defaultPrevented).toBe(true);
    await navigateFromReviewToCases(user);
    expect([...router.state.blockers.values()].some((blocker) => blocker.state === "blocked")).toBe(
      true,
    );
    const title = await screen.findByText("有未提交的草稿");
    expect(title).toBeVisible();
    const guard = screen.getAllByRole("dialog").find((dialog) => dialog.contains(title));
    expect(guard).toBeVisible();
    await user.click(screen.getByRole("button", { name: "留在本页" }));
    await openReviewSection(user, "覆盖范围");
    expect(await screen.findByLabelText("需要补充的问题")).toHaveValue("请提供质保期限依据");
  });

  it("leaves normally after a successful request while retained defaults remain", async () => {
    const api = new Service();
    prepareSupplementReview(api);
    const { user } = open(api, "/cases/c1/reviews/r1");
    await prepareSupplementDraft(user);
    await user.click(screen.getByRole("button", { name: "创建任务并发起请求" }));
    expect(await screen.findByText("补充材料请求已创建。")).toBeVisible();
    expect(screen.getByLabelText("完成期限（本地时间）")).toHaveValue("2026-11-06T10:00");
    await navigateFromReviewToCases(user);
    expect(await screen.findByRole("heading", { name: "案件" })).toBeVisible();
    expect(screen.queryByText("有未提交的草稿")).not.toBeInTheDocument();
  });

  it("does not continue when the selected source disappears while task creation is pending", async () => {
    const api = new Service();
    prepareSupplementReview(api);
    api.holdNextTaskResponse = true;
    const { user, client } = open(api, "/cases/c1/reviews/r1");
    await prepareSupplementDraft(user);
    await user.click(screen.getByRole("button", { name: "创建任务并发起请求" }));
    await waitFor(() => expect(api.evidenceTasks).toHaveLength(1));
    try {
      api.reviews.get("r1")!.evaluations = [];
      await act(async () => {
        await client.invalidateQueries({ queryKey: queryKeys.review("c1", "r1", null) });
      });
      await waitFor(() =>
        expect(
          client.getQueryData<ReviewWorkspace>(queryKeys.review("c1", "r1", null))?.evaluations,
        ).toEqual([]),
      );
      act(() => api.releaseHeldTask?.());
      await waitFor(() => expect(client.isMutating()).toBe(0));
      expect(api.evidenceTasks).toHaveLength(1);
      expect(
        api.requests.filter((entry) => entry.key === "POST /api/cases/c1/evidence-requests"),
      ).toHaveLength(0);
    } finally {
      api.releaseHeldTask?.();
    }
  });

  it("does not continue with a task whose server version changed during recovery", async () => {
    const api = new Service();
    prepareSupplementReview(api);
    api.fail("POST /api/cases/c1/evidence-requests", 503);
    const { user, client } = open(api, "/cases/c1/reviews/r1");
    await prepareSupplementDraft(user);
    await user.click(screen.getByRole("button", { name: "创建任务并发起请求" }));
    expect(await screen.findByText(/已关联任务/)).toBeVisible();
    api.fail("GET /api/session", 503);
    act(() => {
      void client.invalidateQueries({ queryKey: queryKeys.session });
    });
    expect(await screen.findByRole("heading", { name: "无法连接审查服务" })).toBeVisible();
    api.evidenceTasks[0]!.version += 1;
    await user.click(screen.getByRole("button", { name: "重试" }));
    await screen.findByRole("region", { name: "审查工作区" });
    await openReviewSection(user, "覆盖范围");
    expect(await screen.findByText(/已关联任务待核对/)).toBeVisible();
    expect(screen.getByRole("button", { name: "重试创建补充请求" })).toBeDisabled();
    expect(api.requests.filter((entry) => entry.key === "POST /api/cases/c1/tasks")).toHaveLength(
      1,
    );
    expect(
      api.requests.filter((entry) => entry.key === "POST /api/cases/c1/evidence-requests"),
    ).toHaveLength(1);
  });

  it("does not revive a late task result after session access is denied", async () => {
    const api = new Service();
    prepareSupplementReview(api);
    api.holdNextTaskResponse = true;
    const { user, client } = open(api, "/cases/c1/reviews/r1");
    await prepareSupplementDraft(user);
    await user.click(screen.getByRole("button", { name: "创建任务并发起请求" }));
    await waitFor(() => expect(api.evidenceTasks).toHaveLength(1));
    try {
      api.fail("GET /api/session", 403);
      act(() => {
        void client.invalidateQueries({ queryKey: queryKeys.session });
      });
      expect(await screen.findByRole("heading", { name: "无法连接审查服务" })).toBeVisible();
      act(() => api.releaseHeldTask?.());
      await waitFor(() => expect(client.isMutating()).toBe(0));
      await user.click(screen.getByRole("button", { name: "重试" }));
      await screen.findByRole("region", { name: "审查工作区" });
      await openReviewSection(user, "覆盖范围");
      expect(await screen.findByLabelText("任务名称")).toHaveValue("");
      expect(screen.getByLabelText("需要补充的问题")).toHaveValue("");
      expect(screen.queryByText(/已关联任务/)).not.toBeInTheDocument();
      expect(
        api.requests.filter((entry) => entry.key === "POST /api/cases/c1/evidence-requests"),
      ).toHaveLength(0);
    } finally {
      api.releaseHeldTask?.();
    }
  });

  it.each(["task", "request"] as const)(
    "clears the draft when the %s POST itself is forbidden",
    async (target) => {
      const api = new Service();
      prepareSupplementReview(api);
      const endpoint =
        target === "task" ? "POST /api/cases/c1/tasks" : "POST /api/cases/c1/evidence-requests";
      api.fail(endpoint, 403);
      const { user, client } = open(api, "/cases/c1/reviews/r1");
      await prepareSupplementDraft(user);
      const actor = client.getQueryData<import("./api/types").Actor>(queryKeys.session)!;
      const scope = evidenceDraftScope(actorReadContextKey(actor), "c1", "r1", "attempt-r1-1");
      await user.click(screen.getByRole("button", { name: "创建任务并发起请求" }));
      expect(await screen.findByText(/补件办理访问受限/)).toBeVisible();
      expect(hasEvidenceDraft(scope)).toBe(false);
      expect(screen.queryByLabelText("需要补充的问题")).not.toBeInTheDocument();
      expect(api.requests.filter((entry) => entry.key === "POST /api/cases/c1/tasks")).toHaveLength(
        1,
      );
      expect(
        api.requests.filter((entry) => entry.key === "POST /api/cases/c1/evidence-requests"),
      ).toHaveLength(target === "task" ? 0 : 1);
    },
  );

  it("clears a pending checkpoint when task-list access is forbidden", async () => {
    const api = new Service();
    prepareSupplementReview(api);
    api.holdNextTaskResponse = true;
    const { user, client } = open(api, "/cases/c1/reviews/r1");
    await prepareSupplementDraft(user);
    const actor = client.getQueryData<import("./api/types").Actor>(queryKeys.session)!;
    const scope = evidenceDraftScope(actorReadContextKey(actor), "c1", "r1", "attempt-r1-1");
    await user.click(screen.getByRole("button", { name: "创建任务并发起请求" }));
    await waitFor(() => expect(api.evidenceTasks).toHaveLength(1));
    try {
      api.fail("GET /api/workbench?period=week&task_capabilities=1", 403);
      act(() => {
        void client.invalidateQueries({
          queryKey: workbenchSnapshotKey("week", actorReadContextKey(actor)),
        });
      });
      expect(
        await screen.findByText("无法确认案件任务的访问权限，暂不恢复补件创建草稿。"),
      ).toBeVisible();
      expect(hasEvidenceDraft(scope)).toBe(false);
      act(() => api.releaseHeldTask?.());
      await waitFor(() => expect(client.isMutating()).toBe(0));
      expect(hasEvidenceDraft(scope)).toBe(false);
      expect(
        api.requests.filter((entry) => entry.key === "POST /api/cases/c1/evidence-requests"),
      ).toHaveLength(0);
    } finally {
      api.releaseHeldTask?.();
    }
  });

  it.each(["case", "review"] as const)(
    "clears the checkpoint and ignores late task responses after %s access is denied",
    async (target) => {
      const api = new Service();
      prepareSupplementReview(api);
      api.holdNextTaskResponse = true;
      const { user, client } = open(api, "/cases/c1/reviews/r1");
      await prepareSupplementDraft(user);
      await user.click(screen.getByRole("button", { name: "创建任务并发起请求" }));
      await waitFor(() => expect(api.evidenceTasks).toHaveLength(1));
      try {
        const request = target === "case" ? "GET /api/cases/c1" : "GET /api/cases/c1/reviews/r1";
        const query = target === "case" ? queryKeys.case("c1") : queryKeys.review("c1", "r1", null);
        api.fail(request, 403);
        act(() => {
          void client.invalidateQueries({ queryKey: query });
        });
        const heading = target === "case" ? "没有权限查看这个案件" : "没有权限查看这次审查";
        expect(await screen.findByRole("heading", { name: heading })).toBeVisible();
        act(() => api.releaseHeldTask?.());
        await waitFor(() => expect(client.isMutating()).toBe(0));
        act(() => {
          void client.invalidateQueries({ queryKey: query });
        });
        await screen.findByRole("region", { name: "审查工作区" });
        await openReviewSection(user, "覆盖范围");
        expect(await screen.findByLabelText("任务名称")).toHaveValue("");
        expect(screen.getByLabelText("需要补充的问题")).toHaveValue("");
        expect(screen.queryByText(/已关联任务/)).not.toBeInTheDocument();
        expect(api.evidenceTasks).toHaveLength(1);
        expect(
          api.requests.filter((entry) => entry.key === "POST /api/cases/c1/evidence-requests"),
        ).toHaveLength(0);
      } finally {
        api.releaseHeldTask?.();
      }
    },
  );

  it.each([401, 403] as const)(
    "hides the supplement draft and writes when session revalidation returns %s",
    async (status) => {
      const api = new Service();
      prepareSupplementReview(api);
      const { user, client } = open(api, "/cases/c1/reviews/r1");
      await prepareSupplementDraft(user);
      if (status === 401) api.signedIn = false;
      else api.fail("GET /api/session", 403);
      act(() => {
        void client.invalidateQueries({ queryKey: queryKeys.session });
      });
      if (status === 401)
        expect(await screen.findByRole("heading", { name: "登录" })).toBeVisible();
      else expect(await screen.findByRole("heading", { name: "无法连接审查服务" })).toBeVisible();
      expect(screen.queryByLabelText("需要补充的问题")).not.toBeInTheDocument();
      expect(api.requests.filter((entry) => entry.key === "POST /api/cases/c1/tasks")).toHaveLength(
        0,
      );
      expect(
        api.requests.filter((entry) => entry.key === "POST /api/cases/c1/evidence-requests"),
      ).toHaveLength(0);
    },
  );

  it("does not restore the former actor's supplement draft after the session identity changes", async () => {
    const api = new Service();
    prepareSupplementReview(api);
    const { user, client } = open(api, "/cases/c1/reviews/r1");
    await prepareSupplementDraft(user);
    api.identity = "u2";
    act(() => {
      void client.invalidateQueries({ queryKey: queryKeys.session });
    });
    expect((await screen.findAllByText("乙账号的专属线索")).length).toBeGreaterThan(0);
    await openReviewSection(user, "覆盖范围");
    expect(await screen.findByLabelText("任务名称")).toHaveValue("");
    expect(screen.getByLabelText("需要补充的问题")).toHaveValue("");
    expect(api.requests.filter((entry) => entry.key === "POST /api/cases/c1/tasks")).toHaveLength(
      0,
    );
    expect(
      api.requests.filter((entry) => entry.key === "POST /api/cases/c1/evidence-requests"),
    ).toHaveLength(0);
  });

  it("keeps a failed decision in the work queue until the server refresh confirms a decision", async () => {
    const api = new Service();
    api.addReview("awaiting_human");
    api.fail("POST /api/cases/c1/reviews/r1/findings/f1/decisions", 503);
    const { user } = open(api, "/cases/c1/reviews/r1");
    await openReviewSection(user, "人工办理");
    const queue = await screen.findByRole("region", { name: "人工办理" });
    await within(queue).findByRole("button", { name: "待判断：1" });
    await user.click(within(queue).getByRole("button", { name: "查看判断与原文" }));
    await user.click(screen.getByRole("radio", { name: "不构成风险" }));
    await user.type(screen.getByLabelText("理由"), "核对原文后判断误报");
    await user.click(screen.getByRole("button", { name: "保存判断" }));
    await screen.findByText("受控失败 503");
    expect(screen.getByLabelText("理由")).toHaveValue("核对原文后判断误报");
    await openReviewSection(user, "人工办理");
    expect(await screen.findByRole("button", { name: "待判断：1" })).toBeVisible();
    await openReviewSection(user, "原文核对");
    await user.click(screen.getByRole("button", { name: "保存判断" }));
    await openReviewSection(user, "人工办理");
    expect(await screen.findByRole("button", { name: "待判断：0" })).toBeVisible();
  });

  it("opens the exact old-source remediation and returns to the same work filter", async () => {
    const api = new Service();
    addSubmittedRemediation(api, [evaluation()]);
    const { user } = open(api, "/cases/c1/reviews/r2");
    await openReviewSection(user, "人工办理");
    const queue = await screen.findByRole("region", { name: "人工办理" });
    await user.click(await within(queue).findByRole("button", { name: "待整改：1" }));
    expect(within(queue).getByText("其他来源执行", { exact: false })).toBeVisible();
    await user.click(within(queue).getByRole("button", { name: "查看整改记录" }));
    expect(await screen.findByRole("link", { name: "返回人工办理" })).toBeVisible();
    expect(document.getElementById("case-remediation")).toHaveAttribute("open");
    expect(await screen.findByText("修订合同带宽")).toBeVisible();
    await user.click(screen.getByRole("link", { name: "返回人工办理" }));
    const restored = await screen.findByRole("region", { name: "人工办理" });
    expect(await within(restored).findByRole("button", { name: "待整改：1" })).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    expect(within(restored).getByText("修订合同带宽")).toBeVisible();
    expect(within(restored).getByText("修订合同带宽").closest("li")).toHaveAttribute(
      "aria-current",
      "true",
    );
  });

  it("opens the second selected evidence request in the existing panel", async () => {
    const api = new Service();
    api.addReview("awaiting_human");
    api.evidenceRequests = ["first", "second"].map((id) => ({
      id: `request-${id}`,
      case_id: "c1",
      task_id: `task-${id}`,
      task_version: 1,
      assignee_id: "u1",
      due_at: at,
      source_run_id: "r1",
      source_attempt_id: "attempt-r1-1",
      question: `补件${id}`,
      material_role: null,
      source_gap: {
        gap_id: `gap-${id}`,
        domain: "commercial",
        capability_id: "payment",
        status: "insufficient",
        reason_code: "required_source_or_field_missing",
      },
      verification_condition: "resolved",
      status: "open",
      version: 1,
      created_by: "u1",
      created_at: at,
      updated_at: at,
    }));
    const { user } = open(api, "/cases/c1/reviews/r1");
    await openReviewSection(user, "人工办理");
    const queue = await screen.findByRole("region", { name: "人工办理" });
    await user.click(await within(queue).findByRole("button", { name: /待补件/ }));
    const item = within(queue).getByText("补件second").closest("li");
    expect(item).not.toBeNull();
    await user.click(within(item!).getByRole("button", { name: "查看补件请求" }));
    const requestHeading = await screen.findByRole("heading", { name: "补件second" });
    const requestCard = requestHeading.closest("li");
    expect(requestCard).not.toBeNull();
    expect(screen.getByRole("tab", { name: "补充材料" })).toHaveAttribute("aria-selected", "true");
    await waitFor(() => expect(document.activeElement).toBe(requestCard));
  });

  it("opens preparation by deep link or repeated action while keeping history collapsed by default", async () => {
    const api = new Service();
    api.addReview();
    const { user, router } = open(api, "/cases/c1");
    await screen.findByRole("table", { name: "历次审查" });
    const card = document.querySelector<HTMLDetailsElement>("#case-review-preparation")!;
    expect(card.open).toBe(false);
    const entry = screen.getByRole("link", { name: "发起新审查" });
    await user.click(entry);
    await waitFor(() => expect(card.open).toBe(true));
    expect(router.state.location.hash).toBe("#review-readiness");
    await user.click(card.querySelector("summary")!);
    await waitFor(() => expect(card.open).toBe(false));
    await user.click(entry);
    await waitFor(() => expect(card.open).toBe(true));
  });

  it("uses one primary action as the ready partial preparation opens and closes", async () => {
    const api = new Service();
    const item = api.cases.get("c1")!;
    item.scenario = "general";
    const review = api.addReview("partial");
    review.findings = [];
    review.execution!.attempt.frozen_result_available = true;
    review.execution!.attempt.outcome = {
      reason: "execution_failed",
      agent_stage: "unknown",
      retry_cause: "none",
    };
    item.finding_counts = { total: 0, conflict: 0, insufficient: 0, undecided: 0 };
    const { user } = open(api, "/cases/c1");
    await screen.findByRole("table", { name: "历次审查" });
    const next = await screen.findByRole("link", { name: "重新审查" });
    expect(next).toHaveClass("ant-btn-primary");
    const disclosure = document.querySelector<HTMLDetailsElement>("#case-review-preparation")!;
    expect(disclosure.open).toBe(false);
    await user.click(next);
    const footerAction = await screen.findByRole("button", { name: "发起新审查" });
    await waitFor(() => expect(next).not.toHaveClass("ant-btn-primary"));
    expect(footerAction).toBeEnabled();
    expect(footerAction).toHaveClass("ant-btn-primary");
    expect(disclosure.open).toBe(true);
    await user.click(disclosure.querySelector("summary")!);
    await waitFor(() => expect(next).toHaveClass("ant-btn-primary"));
    expect(api.requests.some(({ key }) => key === "POST /api/cases/c1/reviews")).toBe(false);
  });

  it("shows a limited precheck in the case and starts a full review only after readiness", async () => {
    const api = new Service();
    const prior = api.addReview("partial");
    markLimitedPrecheck(prior);
    prior.findings = [];
    api.cases.get("c1")!.finding_counts = { total: 0, conflict: 0, insufficient: 0, undecided: 0 };
    const { user } = open(api, "/cases/c1");
    expect(
      await screen.findByRole("heading", { name: "单合同预审已结束，仅覆盖所选范围。" }),
    ).toBeVisible();
    expect(screen.queryByRole("button", { name: "开始完整审查" })).not.toBeInTheDocument();
    await selectBusinessTime();
    await user.click(await screen.findByRole("button", { name: "开始完整审查" }));
    await screen.findByRole("region", { name: "审查工作区" });
    expect(api.requests.find((entry) => entry.key === "POST /api/cases/c1/reviews")?.input).toEqual(
      { business_at: "2026-10-21T00:00:00.000Z" },
    );
    expect(api.reviews.get("r1")!.execution!.attempt.outcome?.reason).toBe("scope_limited");
  });

  it("preserves a limited precheck's agent failure without offering a generic retry", async () => {
    const api = new Service();
    markLimitedPrecheck(api.addReview("partial"), "failed");
    const { user } = open(api, "/cases/c1/reviews/r1");
    await openReviewSection(user, "来源与历史");
    const summary = await screen.findByRole("region", { name: "审查结果、范围与人工进度" });
    expect(summary).toHaveTextContent("单合同预审未完成");
    expect(summary).toHaveTextContent("智能审查执行失败");
    expect(summary).toHaveTextContent("其他风险不在本次单合同预审范围，未执行");
    expect(screen.queryByRole("button", { name: "重新执行未完成的审查" })).not.toBeInTheDocument();
    expect(within(summary).getByRole("link", { name: "查看完整审查准备" })).toHaveAttribute(
      "href",
      "/cases/c1#review-readiness",
    );
  });

  it("confirms the server-provided legacy material candidates before opening a new review", async () => {
    const api = new Service();
    const item = api.cases.get("c1")!;
    item.documents = [
      doc("legacy-a", "procurement", { filename: "旧采购材料.txt" }),
      doc("native-b", "attachment", { filename: "新增补充材料.txt" }),
    ];
    item.materials = [
      {
        material_id: "mat-legacy",
        role: "procurement",
        purpose: "procurement",
        legacy_status: "pending_confirmation",
        legacy_selected: true,
        selected: false,
        current_document_id: "legacy-a",
        current_version: 1,
      },
      {
        material_id: "mat-native",
        role: "attachment",
        purpose: "supplement",
        legacy_status: "native",
        legacy_selected: false,
        selected: false,
        current_document_id: "native-b",
        current_version: 1,
      },
    ] satisfies MaterialProjection[];
    item.material_versions = [
      {
        material_id: "mat-legacy",
        version: 1,
        document_id: "legacy-a",
        previous_document_id: null,
        created_at: at,
      },
      {
        material_id: "mat-native",
        version: 1,
        document_id: "native-b",
        previous_document_id: null,
        created_at: at,
      },
    ];
    item.material_selection = {
      version: 8,
      status: "pending_confirmation",
      document_ids: [],
      candidate_document_ids: ["legacy-a", "native-b"],
      primary_material_id: null,
    };
    const { user } = open(api, "/cases/c1");
    await screen.findByText("新增补充材料.txt");
    await selectBusinessTime();
    expect(screen.queryByRole("button", { name: "开始审查" })).not.toBeInTheDocument();
    expect(
      within(screen.getByRole("region", { name: "审查准备清单" })).getByRole("button", {
        name: "发起新审查",
      }),
    ).toBeDisabled();
    expect(
      await screen.findByRole("heading", { name: "先确认后续审查使用的材料" }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("link", { name: "确认材料集合" }));
    expect(await screen.findByRole("checkbox", { name: /旧采购材料/ })).toBeChecked();
    expect(screen.getByRole("checkbox", { name: /新增补充材料/ })).toBeChecked();
    await user.click(screen.getByRole("button", { name: "确认本次材料集合" }));
    await waitFor(() => expect(item.material_selection?.status).toBe("confirmed"));
    const confirmation = api.requests.find(
      (entry) => entry.key === "POST /api/cases/c1/materials/selection",
    );
    expect(confirmation?.input).toEqual({ version: 8, document_ids: ["legacy-a", "native-b"] });
    expect(confirmation?.headers.has("If-Match")).toBe(false);
    expect(confirmation?.headers.has("Idempotency-Key")).toBe(false);
    await openCaseReadiness();
    await waitFor(() => expect(screen.getByRole("button", { name: "开始审查" })).toBeEnabled());
  });

  it("logs in, creates a case, uploads source versions, reviews, decides, and logs out", async () => {
    const api = new Service();
    api.signedIn = false;
    api.cases.clear();
    const { user } = open(api, "/cases");
    expect(await screen.findByRole("heading", { name: "登录" })).toBeInTheDocument();
    await user.type(screen.getByLabelText("账号"), "demo-admin");
    await user.type(screen.getByLabelText("密码"), "wrong");
    await user.click(screen.getByRole("button", { name: "登录" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("账号密码不正确");
    await user.clear(screen.getByLabelText("密码"));
    await user.type(screen.getByLabelText("密码"), "admin-demo");
    await user.click(screen.getByRole("button", { name: "登录" }));
    expect(await screen.findByRole("heading", { name: "案件", level: 1 })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "新建空白案件" }));
    await user.type(screen.getByLabelText("案件名称"), " 新设备采购 ");
    await chooseOption(user, screen.getByLabelText("合同类型"), "服务合同");
    await user.click(screen.getByRole("button", { name: "创建" }));
    expect(await screen.findByRole("heading", { name: "新设备采购" })).toBeInTheDocument();
    expect(api.requests.find((entry) => entry.key === "POST /api/cases")?.input).toEqual({
      title: "新设备采购",
      contract_type: "service",
      business_line: "ENT",
      scenario: "telecom_dedicated_line",
    });
    expect(screen.queryByRole("button", { name: "开始审查" })).not.toBeInTheDocument();
    expect(
      await screen.findByRole("heading", { name: "先处理服务端列出的缺项" }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("tab", { name: "审查记录" }));
    await selectBusinessTime();
    await user.click(screen.getByRole("tab", { name: "材料" }));
    await user.upload(
      screen.getByLabelText("文件"),
      new File([text], "采购.txt", { type: "text/plain" }),
    );
    await user.click(screen.getByRole("button", { name: "新增材料" }));
    expect(await screen.findAllByText("采购.txt")).not.toHaveLength(0);
    expect(await screen.findByText(/材料已登记/)).toBeInTheDocument();
    await chooseOption(user, screen.getByLabelText("材料角色"), "拟签合同");
    await user.upload(
      screen.getByLabelText("文件"),
      new File(["质保24个月"], "合同.txt", { type: "text/plain" }),
    );
    await user.click(screen.getByRole("button", { name: "新增材料" }));
    await waitFor(() => expect(api.cases.get("c1")!.materials).toHaveLength(2));
    await user.click(screen.getByRole("tab", { name: "审查记录" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "开始审查" })).toBeEnabled());
    await user.click(screen.getByRole("button", { name: "开始审查" }));
    await waitFor(() =>
      expect(
        api.requests.find((entry) => entry.key === "POST /api/cases/c1/reviews")?.input,
      ).toEqual({ business_at: "2026-10-21T00:00:00.000Z" }),
    );
    expect(await screen.findByRole("region", { name: "审查工作区" })).toBeInTheDocument();
    expect(
      api.requests.some(
        (entry) => entry.key === "GET /api/cases/c1/reviews/r1?attempt_id=attempt-r1-1",
      ),
    ).toBe(true);
    expect(screen.getByRole("button", { name: /选择线索：质保期限不一致/ })).toBeVisible();
    const frozen = api.reviews.get("r1")!;
    const anchors = frozen.findings[0]!.evidence;
    expect(anchors).toHaveLength(2);
    expect(
      anchors.map(
        (anchor) =>
          frozen.documents.find((document) => document.id === anchor.document_version_id)?.filename,
      ),
    ).toEqual(["采购.txt", "合同.txt"]);
    for (const anchor of anchors) {
      const document = frozen.documents.find((entry) => entry.id === anchor.document_version_id)!;
      expect(api.cases.get("c1")!.documents.some((entry) => entry.id === document.id)).toBe(true);
      expect(frozen.snapshot?.document_ids).toContain(document.id);
      expect(anchor.parsed_document_id).toBe(document.parsed_document_id);
      expect(anchor.parsed_document_id).not.toBeNull();
      expect(frozen.review_attempts?.attempt.parsed_document_ids).toContain(
        anchor.parsed_document_id,
      );
      expect(
        Array.from(document.text!)
          .slice(anchor.text_offset!.start, anchor.text_offset!.end)
          .join(""),
      ).toBe(anchor.quote);
    }
    await openReviewSection(user, "执行轨迹");
    await user.click(screen.getByRole("button", { name: "加载运行轨迹与诊断" }));
    await screen.findByRole("link", { name: "查看运行轨迹" });
    await openReviewSection(user, "来源与历史");
    await user.click(screen.getByRole("button", { name: "运行依据与规则评估" }));
    expect(await screen.findByText("rules-sha256")).toBeVisible();
    await openReviewSection(user, "原文核对");
    await user.click(screen.getByRole("radio", { name: "确认是风险" }));
    await user.type(screen.getByLabelText("理由"), "逐项核对两份原文，期限确有差异");
    await user.click(screen.getByRole("button", { name: "保存判断" }));
    await user.click(screen.getByRole("button", { name: "审查记录" }));
    expect(await screen.findByText("逐项核对两份原文，期限确有差异")).toBeInTheDocument();
    const submitted = api.requests.find((entry) => entry.key.endsWith("/findings/f1/decisions"))!;
    expect(submitted.input).toEqual({
      action: "confirm_risk",
      reason: "逐项核对两份原文，期限确有差异",
      expected_version: 1,
    });
    expect(submitted.headers.get("Idempotency-Key")).toMatch(/^[\w-]{20,}$/);
    expect(api.reviews.get("r1")?.findings[0]?.decisions).toMatchObject([
      { action: "confirm_risk", reason: "逐项核对两份原文，期限确有差异" },
    ]);
    await openReviewSection(user, "原文核对");
    await openClientAccountMenu(user);
    await user.click(screen.getByRole("button", { name: "退出" }));
    expect(await screen.findByRole("heading", { name: "登录" })).toBeInTheDocument();
    expect(api.signedIn).toBe(false);
    const session = api.session();
    const writes = api.requests.filter(
      (entry) => /^(POST|PUT|PATCH|DELETE) /.test(entry.key) && entry.key !== "POST /api/session",
    );
    expect(writes.length).toBeGreaterThan(0);
    for (const request of writes) {
      expect(request.headers.get("X-Context-Version")).toBe(session.active_context.context_version);
      expect(request.headers.get("X-CSRF-Token")).toBe(session.csrf_token);
    }
    const logins = api.requests.filter((entry) => entry.key === "POST /api/session");
    expect(logins).toHaveLength(2);
    for (const login of logins) {
      expect(login.headers.has("X-Context-Version")).toBe(false);
      expect(login.headers.has("X-CSRF-Token")).toBe(false);
    }
  }, 30_000);

  it.each([
    ["/cases", "GET /api/session", "无法连接审查服务", "案件"],
    ["/cases", "GET /api/cases", "案件列表没有加载", "案件"],
    ["/cases/c1", "GET /api/cases/c1", "案件没有加载", "接入设备采购"],
    ["/cases/c1/reviews/r1", "GET /api/cases/c1/reviews/r1", "审查工作区没有加载", "接入设备采购"],
  ])(
    "recovers %s after a failed request without hiding the failure",
    async (path, request, title, recovered) => {
      const api = new Service();
      api.addReview();
      api.fail(request, 503);
      const { user } = open(api, path);
      expect(await screen.findByRole("heading", { name: title })).toBeInTheDocument();
      expect(screen.getByText("受控失败 503")).toBeInTheDocument();
      await user.click(screen.getByRole("button", { name: "重试" }));
      expect(await screen.findByRole("heading", { name: recovered, level: 1 })).toBeInTheDocument();
    },
  );
  it.each([
    ["/cases", "GET /api/cases", "没有权限查看案件列表"],
    ["/cases/c1", "GET /api/cases/c1", "没有权限查看这个案件"],
    ["/cases/c1/reviews/r1", "GET /api/cases/c1/reviews/r1", "没有权限查看这次审查"],
  ])(
    "shows %s as an authorisation outcome instead of a retryable failure",
    async (path, request, title) => {
      const api = new Service();
      api.addReview();
      api.fail(request, 403);
      open(api, path);
      const alert = await screen.findByRole("alert");
      expect(alert).toHaveTextContent(title);
      expect(within(alert).queryByRole("button", { name: "重试" })).not.toBeInTheDocument();
    },
  );
  it("recovers admin settings through its isolated audience and API", async () => {
    const api = new Service();
    api.fail("GET /api/admin/settings", 503);
    const { user } = open(api, "/admin/settings", <AdminApp />);
    expect(await screen.findByRole("heading", { name: "设置没有加载" })).toBeInTheDocument();
    expect(screen.getByText("受控失败 503")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "重试" }));
    expect(await screen.findByRole("heading", { name: "设置", level: 1 })).toBeInTheDocument();
    expect(api.requests.some((entry) => entry.key === "GET /api/session?audience=admin")).toBe(
      true,
    );
    expect(api.requests.some((entry) => entry.key === "GET /api/admin/settings")).toBe(true);
  });

  it("permits another version after four historical files and starts an explicit re-review", async () => {
    const api = new Service();
    const item = api.cases.get("c1")!;
    item.documents = [
      doc("old1", "procurement", { superseded: true, parse_status: "failed" }),
      doc("d1", "procurement"),
      doc("d2", "draft_contract"),
      doc("d3", "award"),
      doc("d4", "attachment"),
    ];
    const previousReview = api.addReview();
    const previousDocuments = structuredClone(previousReview.documents);
    const { user } = open(api, "/cases/c1");
    await user.click(await screen.findByRole("tab", { name: "材料" }));
    await user.click(screen.getByRole("button", { name: "版本历史" }));
    expect(await screen.findByRole("heading", { name: "材料版本历史" })).toBeInTheDocument();
    const history = screen.getByLabelText("材料历史版本");
    expect(within(history).getByText(/old1\.txt ·/, { selector: "span" })).toBeVisible();
    expect(screen.getByLabelText("文件")).toBeEnabled();
    await chooseOption(user, screen.getByLabelText("材料角色"), "拟签合同");
    await chooseOption(user, screen.getByLabelText("材料操作"), "替换选中的材料");
    await user.upload(
      screen.getByLabelText("文件"),
      new File([text], "修改稿.txt", { type: "text/plain" }),
    );
    await user.click(screen.getByRole("button", { name: "替换材料" }));
    expect(await screen.findAllByText("修改稿.txt")).not.toHaveLength(0);
    expect(
      api.cases.get("c1")!.materials?.find((material) => material.purpose === "primary_contract"),
    ).toMatchObject({
      material_id: "mat-d2",
      current_document_id: "doc-6",
      current_version: 2,
    });
    expect(
      api.cases.get("c1")!.documents.find((document) => document.id === "d2")?.superseded,
    ).toBe(true);
    expect(previousReview.documents).toEqual(previousDocuments);
    expect(api.cases.get("c1")!.revision_pending).toBe(true);
    await user.click(screen.getByRole("tab", { name: "审查记录" }));
    await screen.findByLabelText("审查业务时间（北京时间）");
    await selectBusinessTime();
    await user.click(screen.getByRole("tab", { name: "审查记录" }));
    const reReview = await screen.findByRole("button", { name: "开始复审" });
    await waitFor(() => expect(reReview).toBeEnabled());
    await user.click(reReview);
    expect(await screen.findByRole("region", { name: "审查工作区" })).toBeInTheDocument();
    expect(api.reviews.size).toBe(2);
    expect(previousReview.documents).toEqual(previousDocuments);
    expect(api.cases.get("c1")!.revision_pending).toBe(false);
  });

  it("starts review with pending image input without requiring a prior OCR read", async () => {
    const api = new Service();
    const item = api.cases.get("c1")!;
    item.documents = [
      doc("d1", "procurement"),
      doc("image", "draft_contract", {
        filename: "待转写.png",
        media_type: "image/png",
        parse_status: "pending",
        text: null,
        clauses: [],
      }),
    ];
    const { user } = open(api, "/cases/c1");
    expect(await screen.findByText("待转写.png")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "开始审查" })).not.toBeInTheDocument();
    expect(
      await screen.findByRole("heading", { name: "先处理服务端列出的缺项" }),
    ).toBeInTheDocument();
    await selectBusinessTime();
    const startReview = await screen.findByRole("button", { name: "开始审查" });
    await waitFor(() => expect(startReview).toBeEnabled());
    await user.click(startReview);
    expect(await screen.findByRole("region", { name: "审查工作区" })).toBeInTheDocument();
    expect(api.reviews.size).toBe(1);
  });

  it("keeps failed parsing visible, handles upload/reparse/start errors and only then enables review", async () => {
    const api = new Service();
    const item = api.cases.get("c1")!;
    item.documents = [
      doc("d1", "procurement"),
      doc("d2", "draft_contract", {
        parse_status: "failed",
        parse_error: "无法解码",
        text: null,
      }),
    ];
    api.fail("POST /api/cases/c1/documents/d2/parse", 503);
    api.fail("POST /api/cases/c1/reviews", 503);
    api.fail("POST /api/cases/c1/documents", 413);
    const { user } = open(api, "/cases/c1");
    await user.click(await screen.findByRole("tab", { name: "材料" }));
    expect(await screen.findByText("无法解码")).toBeVisible();
    await user.click(screen.getByRole("tab", { name: "审查记录" }));
    expect(screen.queryByRole("button", { name: "开始审查" })).not.toBeInTheDocument();
    expect(
      await screen.findByRole("heading", { name: "先处理服务端列出的缺项" }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("tab", { name: "审查记录" }));
    await selectBusinessTime();
    await user.click(screen.getByRole("tab", { name: "材料" }));
    await user.click(screen.getByRole("button", { name: "重新解析 d2.txt" }));
    expect(await screen.findByText("受控失败 503")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "重新解析 d2.txt" }));
    await waitFor(() =>
      expect(item.documents.find((document) => document.id === "d2")?.parse_status).toBe("ready"),
    );
    expect(item.material_selection).toMatchObject({
      status: "confirmed",
      document_ids: ["d1", "d2"],
    });
    await user.click(screen.getByRole("tab", { name: "审查记录" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "开始审查" })).toBeEnabled());
    await user.click(screen.getByRole("button", { name: "开始审查" }));
    const readiness = screen.getByRole("region", { name: "审查准备清单" });
    expect(await within(readiness).findByText("受控失败 503", { exact: true })).toBeVisible();
    await user.click(screen.getByRole("tab", { name: "材料" }));
    await user.upload(
      screen.getByLabelText("文件"),
      new File([text], "超限.txt", { type: "text/plain" }),
    );
    await user.click(screen.getByRole("button", { name: "新增材料" }));
    expect(await screen.findByText("受控失败 413")).toBeInTheDocument();
    expect(item.documents).toHaveLength(2);
  });

  it("starts a new review after a configuration change without requiring another upload", async () => {
    const api = new Service();
    api.addReview();
    const item = api.cases.get("c1")!;
    item.configuration_pending = true;
    const originalIds = item.documents.map((entry) => entry.id);
    const { user } = open(api, "/cases/c1");
    await selectBusinessTime();
    await user.click(await screen.findByText("查看原因", { selector: "summary" }));
    expect(screen.getByText(/审查配置与最近一次审查不同/)).toBeVisible();
    await waitFor(() => expect(screen.getByRole("button", { name: "开始复审" })).toBeEnabled());
    await user.click(screen.getByRole("button", { name: "开始复审" }));
    expect(await screen.findByRole("region", { name: "审查工作区" })).toBeInTheDocument();
    expect(api.reviews.size).toBe(2);
    expect(item.documents.map((entry) => entry.id)).toEqual(originalIds);
    expect(item.configuration_pending).toBe(false);
    expect(
      api.requests.filter((entry) => entry.key === "POST /api/cases/c1/documents"),
    ).toHaveLength(0);
  });

  it("starts a new review when the server reports changed subject context and clears the notice after freezing it", async () => {
    const api = new Service();
    api.addReview();
    const item = api.cases.get("c1")!;
    item.subject_context_changed_after_latest_run = true;
    const originalIds = item.documents.map((entry) => entry.id);
    const { user } = open(api, "/cases/c1");

    await selectBusinessTime();
    await user.click(await screen.findByText("查看原因", { selector: "summary" }));
    expect(screen.getByText(/主体信息与最近一次审查不同/)).toBeVisible();
    await waitFor(() => expect(screen.getByRole("button", { name: "开始复审" })).toBeEnabled());
    await user.click(screen.getByRole("button", { name: "开始复审" }));
    expect(await screen.findByRole("region", { name: "审查工作区" })).toBeInTheDocument();
    expect(api.reviews.size).toBe(2);
    expect(item.subject_context_changed_after_latest_run).toBe(false);
    expect(item.documents.map((entry) => entry.id)).toEqual(originalIds);
  });

  it("does not interpret a missing subject-context status as no change", async () => {
    const api = new Service();
    api.addReview();
    const item = api.cases.get("c1")!;
    delete item.subject_context_changed_after_latest_run;
    item.configuration_pending = true;
    const { user } = open(api, "/cases/c1");
    expect(
      await screen.findByRole("heading", { name: "服务端没有返回主体变化状态" }),
    ).toBeVisible();
    await user.click(screen.getByText("查看原因", { selector: "summary" }));
    expect(screen.getByText(/无法确认当前主体信息是否与最近一次审查一致/)).toBeVisible();
    expect(screen.queryByRole("button", { name: "主体状态暂不可用" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "开始审查" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "开始复审" })).not.toBeInTheDocument();
  });

  it("refreshes a stale decision, retains the entered reason, and submits the refreshed version", async () => {
    const api = new Service();
    const review = api.addReview();
    const { user } = open(api, "/cases/c1/reviews/r1");
    await screen.findByRole("region", { name: "审查工作区" });
    await user.click(screen.getByRole("radio", { name: "不构成风险" }));
    await user.type(screen.getByLabelText("理由"), "重新核查引用的对象范围");
    review.findings[0]!.version = 2;
    await user.click(screen.getByRole("button", { name: "保存判断" }));
    const decisionForm = screen.getByLabelText("理由").closest("form");
    expect(decisionForm).not.toBeNull();
    expect(await within(decisionForm!).findByRole("alert")).toBeInTheDocument();
    expect(screen.getByLabelText("理由")).toHaveValue("重新核查引用的对象范围");
    await user.click(screen.getByRole("button", { name: "保存判断" }));
    await user.click(screen.getByRole("button", { name: "审查记录" }));
    expect(await screen.findByText("重新核查引用的对象范围")).toBeInTheDocument();
    const posts = api.requests.filter((entry) => entry.key.endsWith("/decisions"));
    expect(
      posts.map((entry) => (entry.input as { expected_version: number }).expected_version),
    ).toEqual([1, 2]);
    expect(review.findings[0]!.decisions).toHaveLength(1);
  });

  it("shows the server's citation rejection and retains the model decision draft", async () => {
    const api = new Service();
    const review = api.addReview();
    const attempt = review.execution!.attempt;
    const target = review.findings[0]!;
    target.origin = "model";
    for (const anchor of target.evidence) {
      const source = review.documents.find((item) => item.id === anchor.document_version_id)!;
      source.parsed_document_id ??= `parse-${source.id}`;
      anchor.parsed_document_id = source.parsed_document_id;
      if (!attempt.parsed_document_ids.includes(source.parsed_document_id))
        attempt.parsed_document_ids.push(source.parsed_document_id);
    }
    const message = "模型建议的引用未全部对上本次审查留档原文，不能确认是风险";
    const decisionRoute = "POST /api/cases/c1/reviews/r1/findings/f1/decisions";
    api.fail(decisionRoute, { status: 409, message });
    const { user } = open(api, "/cases/c1/reviews/r1");
    const confirm = await screen.findByRole("radio", { name: "确认是风险" });
    expect(confirm).toBeEnabled();
    await user.click(confirm);
    await user.type(screen.getByLabelText("理由"), "人工已查阅当前引用");
    await user.click(screen.getByRole("button", { name: "保存判断" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(message);
    expect(screen.getByLabelText("理由")).toHaveValue("人工已查阅当前引用");
    expect(api.requests.filter((entry) => entry.key === decisionRoute)).toHaveLength(1);
    expect(target.decisions).toEqual([]);
  });

  it("shows model failure, retries, and displays ordinary decision errors separately from conflict", async () => {
    const api = new Service();
    const review = api.addReview("failed");
    markModelTimeout(review);
    review.run.failure_message = "模型调用超时";
    const firstAttempt = review.execution!.attempt;
    review.execution!.events = [
      {
        seq: 1,
        attempt_id: firstAttempt.id,
        span_id: "rules",
        parent_span_id: null,
        node_kind: "rules",
        phase: "rules",
        event_type: "failed",
        at: null,
        duration_ms: null,
        status: "failed",
        error_code: "model_timeout",
        model_ref: null,
        usage: null,
      },
    ];
    api.fail("POST /api/cases/c1/reviews/r1/retry", 503);
    api.fail("POST /api/cases/c1/reviews/r1/findings/f1/decisions", 503);
    const { user } = open(api, "/cases/c1/reviews/r1");
    expect(await screen.findByText("模型调用超时")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "重新执行未完成的审查" }));
    expect(await screen.findByText("受控失败 503")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "重新执行未完成的审查" }));
    await waitFor(() =>
      expect(
        screen.queryByRole("button", { name: "重新执行未完成的审查" }),
      ).not.toBeInTheDocument(),
    );
    await waitFor(() => expect(review.execution!.attempts).toHaveLength(2));
    expect(review.execution!.attempts.map((attempt) => attempt.id)).toEqual([
      firstAttempt.id,
      "attempt-r1-2",
    ]);
    expect(review.execution!.attempts[0]).toEqual(firstAttempt);
    expect(review.execution!.attempts[1]?.retry_of_attempt_id).toBe(firstAttempt.id);
    expect(review.execution!.events[0]?.attempt_id).toBe(firstAttempt.id);
    await waitFor(() =>
      expect(
        api.requests.some(
          (entry) => entry.key === "GET /api/cases/c1/reviews/r1?attempt_id=attempt-r1-2",
        ),
      ).toBe(true),
    );
    await openReviewSection(user, "执行轨迹");
    const execution = within(screen.getByRole("dialog", { name: "执行过程" }));
    await user.click(execution.getByText(/^执行记录 · 第 /));
    await chooseOption(
      user,
      execution.getByLabelText("查看执行记录"),
      /第 2 次，\s*待人工，\s*最新/,
    );
    await openReviewSection(user, "原文核对");
    await user.click(await screen.findByRole("radio", { name: "依据不够" }));
    expect(screen.getByRole("radio", { name: "依据不够" })).toBeEnabled();
    await user.type(screen.getByLabelText("理由"), "仍需补充附件");
    const saveDecision = screen.getByRole("button", { name: "保存判断" });
    expect(saveDecision).toBeEnabled();
    await user.click(saveDecision);
    expect(await screen.findByText("受控失败 503")).toBeInTheDocument();
    expect(screen.queryByText(/该事项已被他人更新/)).not.toBeInTheDocument();
    expect(review.findings[0]!.decisions).toHaveLength(0);
  });

  it("shows unknown aggregate and per-call usage in both event views", async () => {
    const api = new Service();
    const review = api.addReview("partial");
    const usage = {
      input_tokens: null,
      output_tokens: null,
      total_tokens: null,
      calls: 3,
      unknown_calls: 3,
      sources: ["model_http"],
      known_subtotals: {
        input_tokens: null,
        output_tokens: null,
        total_tokens: null,
      },
      cost: null,
    };
    review.execution!.usage = usage;
    review.execution!.all_attempts_usage = usage;
    review.execution!.events = [
      {
        seq: 1,
        attempt_id: review.execution!.attempt.id,
        span_id: "model-span",
        parent_span_id: null,
        node_kind: "model",
        phase: "model",
        event_type: "failed",
        at: null,
        duration_ms: null,
        status: "failed",
        error_code: "provider_unavailable",
        model_ref: null,
        usage: {
          source: "model_http",
          input_tokens: null,
          output_tokens: null,
          total_tokens: null,
        },
      },
    ];
    const { user } = open(api, "/cases/c1/reviews/r1");
    await openReviewSection(user, "执行轨迹");
    expect(await screen.findByRole("heading", { name: "执行检查器" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "加载运行轨迹与诊断" }));
    expect(await screen.findByRole("heading", { name: "引用已定位的线索" })).toBeInTheDocument();
    const attemptUsage = screen.getByRole("region", { name: "本次执行用量" });
    expect(within(attemptUsage).getAllByText("未知").length).toBeGreaterThan(0);
    expect(within(attemptUsage).getByText("物理调用").parentElement).toHaveTextContent("3");
    const eventDetails = screen.getByRole("region", { name: "事件详情" });
    expect(within(eventDetails).getByText("provider_unavailable")).toBeVisible();
    expect(within(eventDetails).getByText("model_http")).toBeVisible();
    expect(within(eventDetails).getAllByText("未知")).toHaveLength(3);
    await user.click(screen.getByRole("button", { name: "时间线" }));
    expect(screen.getAllByRole("button", { name: /#1/ }).length).toBeGreaterThan(0);
    expect(within(eventDetails).getByText("时间").parentElement).toHaveTextContent("未记录");
    expect(screen.getAllByText("未报告").length).toBeGreaterThan(0);
    await user.click(screen.getByRole("button", { name: /序号 1/ }));
    expect(within(eventDetails).getByText("model_http")).toBeVisible();
    expect(within(eventDetails).getAllByText("未知")).toHaveLength(3);
  });

  it("renders the captured B2 per-call usage without rejecting the workspace", async () => {
    const api = new Service();
    const review = api.addReview("awaiting_human");
    const usage = {
      input_tokens: 183,
      output_tokens: 144,
      total_tokens: 327,
      calls: 1,
      unknown_calls: 0,
      sources: ["openai_response.usage"],
      known_subtotals: {
        input_tokens: 183,
        output_tokens: 144,
        total_tokens: 327,
      },
      cost: null,
    };
    review.execution!.usage = usage;
    review.execution!.all_attempts_usage = usage;
    review.execution!.events = [
      {
        seq: 12,
        attempt_id: review.execution!.attempt.id,
        span_id: "model-call",
        parent_span_id: "model-review",
        node_kind: "model_call",
        phase: "model_request",
        event_type: "model_completed",
        at: "2026-10-21T18:26:11.3417828Z",
        duration_ms: 3358,
        status: "completed",
        error_code: null,
        model_ref: "group/auto-deepseek-v4-flash",
        usage: {
          source: "openai_response.usage",
          input_tokens: 183,
          output_tokens: 144,
          total_tokens: 327,
        },
      },
    ];
    const { user } = open(api, "/cases/c1/reviews/r1");
    await openReviewSection(user, "执行轨迹");
    expect(await screen.findByRole("heading", { name: "执行检查器" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "加载运行轨迹与诊断" }));
    const eventDetails = await screen.findByRole("region", { name: "事件详情" });
    expect(within(eventDetails).getByText("openai_response.usage")).toBeVisible();
    expect(within(eventDetails).getByText("183")).toBeVisible();
    expect(within(eventDetails).getByText("144")).toBeVisible();
    expect(within(eventDetails).getByText("327")).toBeVisible();
    await user.click(screen.getByRole("button", { name: "时间线" }));
    expect(screen.getAllByRole("button", { name: /#12/ }).length).toBeGreaterThan(0);
  });

  it.each(["queued", "running"])(
    "lets an authorized user restart a cancelled %s attempt with frozen inputs and no frozen result",
    async (state) => {
      const api = new Service();
      const review = api.addReview(state);
      prepareFrozenInputs(review);
      const { user } = open(api, "/cases/c1/reviews/r1");
      expect(
        await screen.findByText("本次审查仍在执行，完成后才能提交审查判断。"),
      ).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "保存判断" })).toBeDisabled();
      expect(screen.queryByRole("button", { name: "执行过程" })).not.toBeInTheDocument();
      await user.click(screen.getByRole("button", { name: "取消本次执行" }));
      await waitFor(() => expect(review.execution!.attempt.state).toBe("cancelled"));
      expect(review.run.state).toBe("cancelled");
      expect(
        api.requests.some((entry) => entry.key === "POST /api/cases/c1/reviews/r1/cancel"),
      ).toBe(true);
      expect(screen.queryByRole("button", { name: "取消本次执行" })).not.toBeInTheDocument();
      expect(
        screen.queryByRole("button", { name: "重新执行未完成的审查" }),
      ).not.toBeInTheDocument();
      await user.click(await screen.findByRole("button", { name: "重新发起已取消审查" }));
      await waitFor(() => expect(review.execution!.attempts).toHaveLength(2));
      expect(review.execution!.attempts[0]!.state).toBe("cancelled");
      expect(review.execution!.attempts[0]!.output_hash).toBeNull();
      expect(review.execution!.attempt.retry_of_attempt_id).toBe(review.execution!.attempts[0]!.id);
    },
  );

  it("does not restart a cancellation when frozen input identity is unavailable", async () => {
    const api = new Service();
    api.addReview("running");
    const { user } = open(api, "/cases/c1/reviews/r1");
    await openReviewSection(user, "执行轨迹");
    const execution = within(screen.getByRole("dialog", { name: "执行过程" }));
    await user.click(await execution.findByRole("button", { name: "取消本次执行" }));
    expect(await execution.findByText(/当次审查依据尚不能核对/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "重新发起已取消审查" })).not.toBeInTheDocument();
  });

  it("binds a fresh command to the selected cancelled preparation and retains a new idempotency key", async () => {
    const api = new Service();
    const review = api.addReview("cancelled");
    review.execution!.attempt.history_kind = "preparing";
    review.execution!.attempt.outcome = {
      reason: "cancelled_by_user",
      agent_stage: "unknown",
      retry_cause: "none",
    };
    const { user } = open(api, "/cases/c1");
    await selectBusinessTime();
    const start = await screen.findByRole("button", { name: "重新发起新审查" });
    await waitFor(() => expect(start).toBeEnabled());
    await user.click(start);
    await waitFor(() =>
      expect(
        api.requests.find((entry) => entry.key === "POST /api/cases/c1/reviews")?.input,
      ).toEqual({
        business_at: "2026-10-21T00:00:00.000Z",
        readmit_cancelled: { run_id: "r1", attempt_id: "attempt-r1-1" },
      }),
    );
    const command = api.requests.find((entry) => entry.key === "POST /api/cases/c1/reviews")!;
    expect(command.headers.get("Idempotency-Key")).toBeTruthy();
    expect(api.requests.some((entry) => entry.key.endsWith("/retry"))).toBe(false);
    await waitFor(
      () =>
        expect(
          api.requests.some((entry) => entry.key.startsWith("GET /api/cases/c1/reviews/r2")),
        ).toBe(true),
      { timeout: 5000 },
    );
    expect(await screen.findByRole("region", { name: "审查工作区" })).toBeInTheDocument();
  });

  it("shows a preparing cancellation without claiming frozen results or offering retry", async () => {
    const api = new Service();
    const review = api.addReview("cancelled");
    review.execution!.attempt.history_kind = "preparing";
    review.execution!.attempt.outcome = {
      reason: "cancelled_by_user",
      agent_stage: "unknown",
      retry_cause: "none",
    };
    const { user } = open(api, "/cases/c1/reviews/r1");
    await openReviewSection(user, "执行轨迹");
    expect(await screen.findByText(/本次送审内容尚未确定/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "返回审查准备清单" })).toHaveAttribute(
      "href",
      "/cases/c1#review-readiness",
    );
    expect(screen.queryByRole("button", { name: "重新发起已取消审查" })).not.toBeInTheDocument();
  });

  it("refreshes the case, history and readiness after a readmission conflict", async () => {
    const api = new Service();
    const review = api.addReview("cancelled");
    review.execution!.attempt.history_kind = "preparing";
    review.execution!.attempt.outcome = {
      reason: "cancelled_by_user",
      agent_stage: "unknown",
      retry_cause: "none",
    };
    api.fail("POST /api/cases/c1/reviews", 409);
    const { user } = open(api, "/cases/c1");
    await selectBusinessTime();
    const start = await screen.findByRole("button", { name: "重新发起新审查" });
    await waitFor(() => expect(start).toBeEnabled());
    await user.click(start);
    expect(
      await screen.findByRole("heading", { name: "需要重新核对审查准备状态" }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /^刷新准备清单$/ }));
    expect(await screen.findByRole("button", { name: "重新发起新审查" })).toBeEnabled();
    expect(
      api.requests.filter((entry) => entry.key === "GET /api/cases/c1").length,
    ).toBeGreaterThan(1);
    expect(
      api.requests.filter((entry) => entry.key.startsWith("GET /api/cases/c1/reviews/r1")).length,
    ).toBeGreaterThan(1);
  });

  it("does not offer a user restart for a cancellation caused by revoked authorization", async () => {
    const api = new Service();
    const review = api.addReview("cancelled");
    prepareFrozenInputs(review);
    review.execution!.attempt.outcome = {
      reason: "authorization_revoked",
      agent_stage: "unknown",
      retry_cause: "none",
    };
    const { user } = open(api, "/cases/c1/reviews/r1");
    await openReviewSection(user, "执行轨迹");
    expect(await screen.findByText(/审查已取消。取消前保存的规则发现/)).toBeInTheDocument();
    expect(
      screen.getByText("本次执行因授权变化而取消，请联系案件管理员核对权限。"),
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "重新发起已取消审查" })).not.toBeInTheDocument();
  });

  it.each(["viewer", "archived"])(
    "keeps user cancellation restart disabled for %s",
    async (availability) => {
      const api = new Service();
      const review = api.addReview("cancelled");
      prepareFrozenInputs(review);
      review.execution!.attempt.outcome = {
        reason: "cancelled_by_user",
        agent_stage: "unknown",
        retry_cause: "none",
      };
      if (availability === "viewer") api.role = "viewer";
      else api.cases.get("c1")!.archived_at = at;
      open(api, "/cases/c1/reviews/r1");
      expect(await screen.findByRole("button", { name: "重新发起已取消审查" })).toBeDisabled();
      expect(api.requests.filter((entry) => entry.key.endsWith("/retry"))).toHaveLength(0);
    },
  );
  it.each([
    { availability: "archived", state: "awaiting_human", action: "decision" },
    { availability: "archived", state: "partial", action: "retry" },
    { availability: "archived", state: "running", action: "cancel" },
    {
      availability: "unavailable",
      state: "awaiting_human",
      action: "decision",
    },
    { availability: "unavailable", state: "partial", action: "retry" },
    { availability: "unavailable", state: "running", action: "cancel" },
  ])(
    "keeps direct review history readable and disables $action when case state is $availability",
    async ({ availability, state, action }) => {
      const api = new Service();
      const review = api.addReview(state);
      if (action === "retry") markModelTimeout(review);
      if (availability === "archived") api.cases.get("c1")!.archived_at = at;
      else api.fail("GET /api/cases/c1", 503);

      const { user } = open(api, "/cases/c1/reviews/r1?attempt_id=attempt-r1-1");
      expect(await screen.findByRole("region", { name: "审查工作区" })).toBeInTheDocument();
      expect(await screen.findByRole("button", { name: /选择线索：质保期限不一致/ })).toBeVisible();
      expect(
        await screen.findByText(
          availability === "archived"
            ? "案件已归档，历史审查仅供查看。"
            : "无法确认案件状态，当前仅可查看。",
        ),
      ).toBeInTheDocument();
      expect(screen.getByRole("radio", { name: "确认是风险" })).toBeDisabled();
      expect(screen.getByRole("button", { name: "保存判断" })).toBeDisabled();
      if (action === "retry") {
        await user.click(screen.getByRole("button", { name: "智能审查未完 · 待判断 1" }));
        const record = await screen.findByRole("dialog", { name: "审查记录" });
        expect(
          within(record).queryByRole("button", { name: "重新执行智能审查" }),
        ).not.toBeInTheDocument();
        await openReviewSection(user, "原文核对");
      }
      for (const button of screen.queryAllByRole("button", {
        name: /^(保存判断|重新执行智能审查|取消本次执行)$/,
      })) {
        await user.click(button);
      }
      expect(api.requests.some((entry) => entry.key === "GET /api/cases/c1")).toBe(true);
      expect(
        api.requests.filter(
          (entry) =>
            entry.key.includes("/decisions") ||
            entry.key.endsWith("/retry") ||
            entry.key.endsWith("/cancel"),
        ),
      ).toHaveLength(0);
    },
  );

  it("keeps earlier attempts and decisions visible while making a selected history read-only", async () => {
    const api = new Service();
    const review = api.addReview("awaiting_human");
    const execution = review.execution!;
    const prior = {
      ...execution.attempt,
      state: "failed",
      history_kind: "legacy_unfrozen",
    };
    const latest = {
      ...execution.attempt,
      id: "attempt-r1-2",
      ordinal: 2,
      retry_of_attempt_id: prior.id,
    };
    execution.attempt = latest;
    execution.attempts = [prior, latest];
    review.findings[0]!.decisions = [
      {
        id: "old-decision",
        action: "false_positive",
        reason: "此前留存的理由",
        actor: "原审查员",
        decided_at: at,
      },
    ];
    const { user } = open(api, "/cases/c1/reviews/r1");
    await screen.findByRole("region", { name: "审查工作区" });
    await openReviewSection(user, "复审对照");
    const drawer = within(screen.getByRole("dialog", { name: "审查记录" }));
    await user.selectOptions(drawer.getByLabelText("查看审查尝试"), prior.id);
    expect(
      await screen.findByText("当前选择的是之前的执行记录，只能查看，不能提交审查判断。"),
    ).toBeInTheDocument();
    expect(
      screen.getByText("较早的审查没有保存当时使用的材料版本，无法核对当时的来源。"),
    ).toBeInTheDocument();
    await openReviewSection(user, "原文核对");
    await user.click(screen.getByRole("button", { name: "审查记录" }));
    expect(await screen.findByText("此前留存的理由")).toBeInTheDocument();
    await openReviewSection(user, "原文核对");
    expect(screen.getByRole("radio", { name: "确认是风险" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "保存判断" })).toBeDisabled();
    expect(api.requests.filter((entry) => entry.key.startsWith("POST "))).toHaveLength(0);
  });

  it("presents prior-run decisions and recorded input identities without implying they were applied", async () => {
    const api = new Service();
    const review = api.addReview("partial");
    review.run.partial_reason = "图片转写未完成";
    review.evaluations = [evaluation()];
    review.previous_run_id = "r0";
    review.revisions = [
      {
        mark: "持续",
        finding_id: "f1",
        previous_finding_id: "old-f1",
        domain: "质保",
        relation: "conflict",
        claim: "期限仍不一致",
        prior_decision: {
          id: "p1",
          actor: "原审查员",
          action: "accept_residual",
          reason: "待复核",
          decided_at: at,
        },
      },
    ];
    const { user } = open(api, "/cases/c1/reviews/r1");
    await openReviewSection(user, "原文核对");
    await user.click(await screen.findByRole("button", { name: "智能审查未完 · 待判断 1" }));
    expect(await screen.findByText(/图片转写未完成/)).toBeInTheDocument();
    await openReviewSection(user, "原文核对");
    await user.click(screen.getByRole("button", { name: "审查记录" }));
    expect(await screen.findByText("还没有人工判断。")).toBeInTheDocument();
    await openReviewSection(user, "复审对照");
    await user.click(screen.getByRole("button", { name: "修改稿对照" }));
    expect(screen.getByText(/先前决定：接受残余风险，\s*原审查员，\s*待复核/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "查看上一轮审查" })).toHaveAttribute(
      "href",
      "/cases/c1/reviews/r0",
    );
    await openReviewSection(user, "执行轨迹");
    await user.click(screen.getByRole("button", { name: "加载运行轨迹与诊断" }));
    await screen.findByRole("link", { name: "查看运行轨迹" });
    await openReviewSection(user, "来源与历史");
    await user.click(screen.getByRole("button", { name: "运行依据与规则评估" }));
    expect(await screen.findByText("typed-constraint-v1")).toBeVisible();
    expect(
      screen.getByText(/ENT-TECH-BW-001，\s*1\.0\.0，\s*dedicated_line\.minimum_bandwidth/),
    ).toBeVisible();
    expect(screen.getByText(/业务对象：LINE-001/)).toBeVisible();
    const before = api.requests.filter(
      (entry) => entry.key === "GET /api/cases/c1/reviews/r1",
    ).length;
    act(() =>
      Stream.latest?.onmessage?.({
        data: JSON.stringify({ seq: 2, type: "decision", state: "partial" }),
      }),
    );
    await waitFor(() =>
      expect(
        api.requests.filter((entry) => entry.key === "GET /api/cases/c1/reviews/r1").length,
      ).toBeGreaterThan(before),
    );
  });

  it("shows why a cross-version comparison is unavailable instead of inventing resolved risks", async () => {
    const api = new Service();
    const review = api.addReview();
    review.previous_run_id = "r0";
    review.revision_comparison_reason = "两次运行使用不同规则版本，不能直接对照。";
    review.revisions = [];
    review.snapshot = null;
    review.evaluations = [];
    const { user } = open(api, "/cases/c1/reviews/r1");
    await openReviewSection(user, "复审对照");
    await user.click(screen.getByRole("button", { name: "修改稿对照" }));
    expect(await screen.findByText("两次运行使用不同规则版本，不能直接对照。")).toBeInTheDocument();
    expect(screen.queryByText(/^消除/)).not.toBeInTheDocument();
    await openReviewSection(user, "来源与历史");
    await user.click(screen.getByRole("button", { name: "运行依据与规则评估" }));
    expect(screen.getByText("未获取到本次审查的材料和规则记录。")).toBeVisible();
    expect(screen.getByText("没有返回规则评估记录。")).toBeVisible();
  });

  it("keeps navigation identities out of the business review while preserving links", async () => {
    const api = new Service();
    const review = api.addReview();
    review.documents[0]!.parsed_document_id = "parsed_private_source";
    review.findings[0]!.evidence[0]!.parsed_document_id = "parsed_private_source";
    const { container } = open(api, "/cases/c1/reviews/r1");
    await screen.findByRole("region", { name: "审查工作区" });
    const breadcrumbs = container.querySelector<HTMLElement>(".review-topbar-identity")!;
    expect(breadcrumbs).toHaveTextContent("接入设备采购");
    expect(breadcrumbs).not.toHaveTextContent(/c1|r1/);
    expect(await within(breadcrumbs).findByRole("link", { name: "返回案件" })).toHaveAttribute(
      "href",
      "/cases/c1",
    );
    expect(container.querySelector(".review-finding-panel")!).not.toHaveTextContent(
      /parsed_private_source|SHA-256|已核验/,
    );
    expect(screen.getByText(/引用没对上原文/)).toBeInTheDocument();
  });

  it("creates remediation from a terminal public attempt without diagnostics", async () => {
    const api = new Service();
    api.role = "reviewer";
    api.addReview("completed");
    const { user } = open(api, "/cases/c1");
    await user.click(await screen.findByRole("tab", { name: "整改与报告" }));
    await user.click(screen.getByText("整改与复核"));
    const finding = await screen.findByRole("checkbox", { name: /质保期限不一致/ });
    expect(screen.getByRole("button", { name: "创建整改" })).toBeDisabled();
    await user.click(finding);
    await waitFor(() => expect(screen.getByRole("button", { name: "创建整改" })).toBeEnabled());
    fireEvent.change(screen.getByLabelText("负责人 ID"), { target: { value: "u1" } });
    fireEvent.change(screen.getByLabelText("截止时间"), { target: { value: "2026-11-01T09:00" } });
    fireEvent.change(screen.getByLabelText("整改措施"), { target: { value: "补充合同条款" } });
    await user.click(screen.getByRole("button", { name: "创建整改" }));
    await waitFor(() =>
      expect(
        api.requests.find((entry) => entry.key === "POST /api/cases/c1/remediations")?.input,
      ).toEqual({
        run_id: "r1",
        attempt_id: "attempt-r1-1",
        finding_ids: ["f1"],
        assignee_id: "u1",
        due_at: new Date(2026, 10, 1, 9, 0).toISOString(),
        measure: "补充合同条款",
      }),
    );
    expect(api.requests.some((entry) => entry.key.includes("/diagnostics"))).toBe(false);
  });

  it("keeps business decisions available when explicitly requested diagnostics are forbidden", async () => {
    const api = new Service();
    const review = api.addReview("awaiting_human");
    review.business_events = [
      {
        event_id: "event-1",
        run_id: "r1",
        actor: "u1",
        seq: 1,
        event_type: "review_started",
        correlation_ids: [],
      },
    ];
    api.fail("GET /api/cases/c1/reviews/r1/diagnostics", 403);
    const { user } = open(api, "/cases/c1/reviews/r1");
    await screen.findByRole("region", { name: "审查工作区" });
    expect(api.requests.some((entry) => entry.key.includes("/diagnostics"))).toBe(false);
    await openReviewSection(user, "执行轨迹");
    await user.click(screen.getByRole("button", { name: "加载运行轨迹与诊断" }));
    expect(await screen.findByText(/审查诊断不可用/)).toHaveTextContent("受控失败 403");
    await openReviewSection(user, "来源与历史");
    await user.click(screen.getByRole("button", { name: "查看审计记录（1）" }));
    expect(screen.getByText(/审查已发起/)).toBeInTheDocument();
    await openReviewSection(user, "原文核对");
    const decision = screen.getByRole("radio", { name: "确认是风险" });
    await waitFor(() => expect(decision).toBeEnabled());
    await user.click(decision);
    fireEvent.change(screen.getByLabelText("理由"), { target: { value: "依据业务证据确认" } });
    await user.click(screen.getByRole("button", { name: "保存判断" }));
    await user.click(screen.getByRole("button", { name: "审查记录" }));
    expect(await screen.findByText("依据业务证据确认")).toBeInTheDocument();
  });

  it("starts an ungoverned case without inventing a business time", async () => {
    const api = new Service();
    const item = api.cases.get("c1")!;
    item.scenario = "general";
    item.documents = [doc("d1", "procurement"), doc("d2", "draft_contract")];
    const { user } = open(api, "/cases/c1");
    await openCaseReadiness();
    const start = await screen.findByRole("button", { name: "开始审查" });
    expect(screen.queryByLabelText("审查业务时间（北京时间）")).not.toBeInTheDocument();
    await waitFor(() => expect(start).toBeEnabled());
    await user.click(start);
    await waitFor(() =>
      expect(
        api.requests.find((entry) => entry.key === "POST /api/cases/c1/reviews")?.input,
      ).toEqual({}),
    );
    expect(await screen.findByRole("region", { name: "审查工作区" })).toBeInTheDocument();
  });

  it("uses exact rule evaluations instead of a resolved presentation mark for remediation eligibility", async () => {
    const api = new Service();
    addSubmittedRemediation(api, [
      evaluation({
        id: "evaluation-candidate",
        relation: "compatible",
        finding_id: null,
      }),
    ]);
    const { user } = open(api, "/cases/c1");
    await user.click(await screen.findByRole("tab", { name: "整改与报告" }));
    await user.click(screen.getByText("整改与复核"));
    await screen.findByText(/复核状态/);
    const reason = screen.getByLabelText("复核理由");
    await waitFor(() => expect(reason).toBeEnabled());
    expect(screen.getByRole("button", { name: "提交复核" })).toBeEnabled();
  });

  it("keeps verification blocked when the selected runs are not comparable", async () => {
    const api = new Service();
    addSubmittedRemediation(
      api,
      [
        evaluation({
          id: "evaluation-candidate",
          relation: "compatible",
          finding_id: null,
        }),
      ],
      "两次运行的规则或模型配置与当前版本不一致，无法自动比较。",
    );
    open(api, "/cases/c1");
    await screen.findByText(/复核状态/);
    expect(screen.getAllByText(/规则或模型配置与当前版本不一致/).length).toBeGreaterThan(0);
    expect(screen.getByLabelText("复核理由")).toBeDisabled();
  });

  it.each<[string, ConstraintEvaluation[]]>([
    ["missing rule evidence", []],
    [
      "insufficient evidence",
      [
        evaluation({
          id: "evaluation-candidate",
          relation: "insufficient",
          finding_id: null,
        }),
      ],
    ],
    [
      "wrong business object",
      [
        evaluation({
          id: "evaluation-candidate",
          relation: "compatible",
          object_refs: ["LINE-002"],
          finding_id: null,
        }),
      ],
    ],
  ])(
    "keeps remediation verification disabled for %s even when the revision mark says resolved",
    async (_scenario, candidateEvaluations) => {
      const api = new Service();
      addSubmittedRemediation(api, candidateEvaluations);
      const { user } = open(api, "/cases/c1");
      await user.click(await screen.findByRole("tab", { name: "整改与报告" }));
      await user.click(screen.getByText("整改与复核"));
      await screen.findByText(/复核状态/);
      expect(screen.getByLabelText("复核理由")).toBeDisabled();
      expect(screen.getByRole("button", { name: "提交复核" })).toBeDisabled();
    },
  );

  it("searches and filters cases, validates create input and permits cancel without writes", async () => {
    const api = new Service();
    api.addReview("failed");
    const { user } = open(api);
    await screen.findByRole("heading", { name: "案件", level: 1 });
    await user.type(screen.getByRole("searchbox", { name: "搜索案件" }), "不存在");
    expect(screen.queryByRole("link", { name: /.+：接入设备采购/ })).not.toBeInTheDocument();
    await user.clear(screen.getByRole("searchbox", { name: "搜索案件" }));
    await user.click(screen.getByRole("button", { name: "状态与类型" }));
    await chooseOption(user, screen.getByRole("combobox", { name: "运行状态" }), "失败");
    expect(screen.getByRole("link", { name: /.+：接入设备采购/ })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "新建空白案件" }));
    fireEvent.change(screen.getByLabelText("案件名称"), {
      target: { value: "x".repeat(121) },
    });
    fireEvent.submit(screen.getByRole("button", { name: "创建" }).closest("form")!);
    expect(await screen.findByRole("alert")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "取消" }));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(api.requests.filter((entry) => entry.key === "POST /api/cases")).toHaveLength(0);
    await user.click(screen.getByRole("button", { name: "新建空白案件" }));
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("shows create failures without discarding input", async () => {
    const api = new Service();
    api.fail("POST /api/cases", 503);
    const { user } = open(api);
    await screen.findByRole("heading", { name: "案件", level: 1 });
    await user.click(screen.getByRole("button", { name: "新建空白案件" }));
    await user.type(screen.getByLabelText("案件名称"), "不能丢失的名称");
    await user.click(screen.getByRole("button", { name: "创建" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("受控失败 503");
    expect(screen.getByLabelText("案件名称")).toHaveValue("不能丢失的名称");
  });

  it("disables mutation affordances for a read-only user and keeps navigation working", async () => {
    const api = new Service();
    api.role = "viewer";
    const { user } = open(api);
    await screen.findByRole("heading", { name: "案件", level: 1 });
    expect(screen.getByRole("button", { name: "新建空白案件" })).toBeDisabled();
    await user.click(screen.getByRole("link", { name: /.+：接入设备采购/ }));
    await screen.findByRole("heading", { name: "接入设备采购" });
    expect(screen.queryByRole("button", { name: "开始审查" })).not.toBeInTheDocument();
    expect(
      await screen.findByRole("heading", { name: "先处理服务端列出的缺项" }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("tab", { name: "材料" }));
    expect(screen.getByRole("button", { name: "选择文件" })).toBeDisabled();
    expect(screen.getByText(/当前角色只能查看材料/)).toBeInTheDocument();
  });

  it("disables retry and decisions for a read-only reviewer without hiding evidence", async () => {
    const api = new Service();
    api.role = "viewer";
    markModelTimeout(api.addReview("partial"));
    const { user } = open(api, "/cases/c1/reviews/r1");
    expect(await screen.findByText("当前角色不能提交审查判断。")).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "确认是风险" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "保存判断" })).toBeDisabled();
    expect(screen.getAllByText("36个月").length).toBeGreaterThan(0);
    await user.click(screen.getByRole("button", { name: "智能审查未完 · 待判断 1" }));
    const record = await screen.findByRole("dialog", { name: "审查记录" });
    expect(within(record).getByRole("region", { name: "本次审查状态" })).toBeVisible();
    expect(
      within(record).queryByRole("button", { name: "重新执行智能审查" }),
    ).not.toBeInTheDocument();
    expect(api.requests.filter((entry) => entry.key.startsWith("POST "))).toHaveLength(0);
  });

  it("allows a clerk to recover execution while keeping human decisions unavailable", async () => {
    const api = new Service();
    api.role = "clerk";
    const review = api.addReview("partial");
    markModelTimeout(review);
    review.findings[0]!.decisions = [
      {
        id: "decision-clerk-read",
        action: "false_positive",
        reason: "审查员已核对",
        actor: "周审查",
        decided_at: at,
      },
    ];
    api.cases.get("c1")!.finding_counts!.undecided = 0;
    const { user } = open(api, "/cases/c1/reviews/r1?finding=f1");
    await screen.findByRole("region", { name: "审查工作区" });
    expect(screen.getByRole("radio", { name: "确认是风险" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "保存判断" })).toBeDisabled();
    await user.click(screen.getByRole("button", { name: "智能审查未完 · 待判断 0" }));
    const record = await screen.findByRole("dialog", { name: "审查记录" });
    expect(within(record).getByRole("button", { name: "重新执行智能审查" })).toBeEnabled();
    expect(api.requests.filter((entry) => entry.key.includes("/decisions"))).toHaveLength(0);
  });

  it("offers a manual new attempt after a recorded timeout without replacing the original attempt", async () => {
    const api = new Service();
    markModelTimeout(api.addReview("interrupted"));
    const { user } = open(api, "/cases/c1/reviews/r1");
    await user.click(await screen.findByRole("button", { name: "重新执行未完成的审查" }));
    await waitFor(() => expect(api.reviews.get("r1")!.execution!.attempts).toHaveLength(2));
    expect(api.reviews.get("r1")!.execution!.attempts[0]!.state).toBe("interrupted");
    expect(api.reviews.get("r1")!.execution!.attempt.id).toBe("attempt-r1-2");
  });

  it("keeps a legacy execution URL in the business review record with professional mode off", async () => {
    const api = new Service();
    api.addReview("partial");
    const { router } = open(api, "/cases/c1/reviews/r1?review_section=trace#execution-inspector");
    const record = await screen.findByRole("dialog", { name: "审查记录" });
    expect(within(record).getByRole("tab", { name: "本次审查" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    expect(screen.queryByRole("dialog", { name: "执行过程" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "查看执行过程" })).not.toBeInTheDocument();
    expect(api.requests.some((entry) => entry.key.includes("/diagnostics"))).toBe(false);
    expect(router.state.location.search).toBe("?drawer=record&tab=review");
    expect(router.state.location.hash).toBe("");
  });

  it("keeps absent execution history and measurements unreported", async () => {
    const api = new Service();
    api.addReview().execution = null;
    const { user } = open(api, "/cases/c1/reviews/r1");
    await openReviewSection(user, "执行轨迹");
    const inspector = within(await screen.findByRole("region", { name: "执行检查器" }));
    expect(await inspector.findByText(/没有获取到本次审查的执行记录/)).toBeInTheDocument();
    expect(inspector.queryByText(/legacy_unfrozen/)).not.toBeInTheDocument();
    expect(inspector.queryByLabelText("查看执行记录")).not.toBeInTheDocument();
    expect(inspector.queryByRole("button", { name: "取消本次执行" })).not.toBeInTheDocument();
  });

  it("links governance to the separately served Admin app and keeps the same-origin fallback", async () => {
    const fallback = new Service();
    vi.stubEnv("VITE_ADMIN_URL", "");
    open(fallback, "/workbench/knowledge");
    await screen.findByRole("heading", { name: /知识库/ });
    expect(await screen.findByRole("link", { name: "规则包治理" })).toHaveAttribute(
      "href",
      "/admin/rulepacks",
    );
    expect(fallback.requests.some((entry) => entry.key === "GET /api/session?audience=admin")).toBe(
      false,
    );

    cleanup();
    vi.stubEnv("VITE_ADMIN_URL", "http://127.0.0.1:5175/");
    const api = new Service();
    open(api, "/workbench/knowledge");
    await screen.findByRole("heading", { name: /知识库/ });
    expect(await screen.findByRole("link", { name: "规则包治理" })).toHaveAttribute(
      "href",
      "http://127.0.0.1:5175/admin/rulepacks",
    );
    expect(api.requests.some((entry) => entry.key === "GET /api/session?audience=admin")).toBe(
      false,
    );
  });

  it("keeps the Admin login reachable without treating a client session as an admin session", async () => {
    const api = new Service();
    api.adminSignedIn = false;
    const { user } = open(api, "/admin/rulepacks");
    expect(await screen.findByRole("heading", { name: "登录管理后台" })).toBeInTheDocument();
    expect(
      api.requests.filter((entry) => entry.key === "GET /api/session?audience=admin").length,
    ).toBeLessThanOrEqual(2);
    expect(api.signedIn).toBe(true);
    expect(api.adminSignedIn).toBe(false);
    await user.type(screen.getByLabelText("账号"), "demo-admin");
    await user.type(screen.getByLabelText("密码"), "admin-demo");
    await user.click(screen.getByRole("button", { name: "登录" }));
    expect(
      await screen.findByRole("heading", { name: "规则库 / RulePack 治理", level: 1 }),
    ).toBeInTheDocument();
    expect(
      api.requests.some(
        (entry) =>
          entry.key === "POST /api/session" &&
          entry.input !== null &&
          typeof entry.input === "object" &&
          "audience" in entry.input &&
          entry.input.audience === "admin",
      ),
    ).toBe(true);
    expect(api.signedIn).toBe(true);
    expect(api.adminSignedIn).toBe(true);
    const adminSession = api.session("admin");
    expect(adminSession.csrf_token).not.toBe(api.session("client").csrf_token);
    await user.click(screen.getByRole("button", { name: "管理个人菜单" }));
    await user.click(screen.getByRole("button", { name: "退出" }));
    expect(await screen.findByRole("heading", { name: "登录管理后台" })).toBeInTheDocument();
    expect(api.requests.some((entry) => entry.key === "DELETE /api/session?audience=admin")).toBe(
      true,
    );
    const adminLogout = api.requests.find(
      (entry) => entry.key === "DELETE /api/session?audience=admin",
    )!;
    expect(adminLogout.headers.get("X-Context-Version")).toBe(
      adminSession.active_context.context_version,
    );
    expect(adminLogout.headers.get("X-CSRF-Token")).toBe(adminSession.csrf_token);
    expect(api.signedIn).toBe(true);
    expect(api.adminSignedIn).toBe(false);

    cleanup();
    open(api, "/cases");
    expect(await screen.findByRole("heading", { name: "案件", level: 1 })).toBeInTheDocument();
    expect(api.requests.some((entry) => entry.key === "GET /api/session")).toBe(true);
  });

  it.each([
    ["client", "/cases", "案件", "登录"],
    ["admin", "/admin/rulepacks", "规则库 / RulePack 治理", "登录管理后台"],
  ] as const)(
    "switches the %s context with its own version and CSRF token",
    async (audience, path, heading, loginHeading) => {
      const api = new Service();
      api.hasMembership = true;
      api.contextSwitchEnabled = true;
      const before = api.session(audience);
      const otherAudience = audience === "client" ? "admin" : "client";
      const otherBefore = api.session(otherAudience);
      const { user, client } = open(api, path);
      await screen.findByRole("heading", { name: heading, level: 1 });
      if (audience === "client") await openClientAccountMenu(user);
      else await user.click(screen.getByRole("button", { name: "管理个人菜单" }));
      const switcher = await screen.findByRole("combobox", { name: "切换工作上下文" });
      await chooseOption(user, switcher, "其他租户 · 其他组织");

      const switchKey = `POST /api/auth/contexts/switch?audience=${audience}`;
      await waitFor(() => expect(api.session(audience).active_context.context_version).toBe("2"));
      const request = api.requests.find((entry) => entry.key === switchKey)!;
      expect(request.input).toEqual({
        membership_id: otherMembershipId,
        expected_context_version: "1",
      });
      expect(request.headers.get("X-Context-Version")).toBe("1");
      expect(request.headers.get("X-CSRF-Token")).toBe(before.csrf_token);
      expect(api.session(audience)).toMatchObject({
        principal_id: before.principal_id,
        csrf_token: before.csrf_token,
        actor: { tenant_id: "tenant-other", org_id: "org-other" },
        active_context: {
          membership_id: otherMembershipId,
          tenant_id: "tenant-other",
          org_id: "org-other",
          context_version: "2",
        },
      });
      await waitFor(() =>
        expect(client.getQueryData(["session", audience])).toMatchObject({
          tenant_id: "tenant-other",
          org_id: "org-other",
          active_context: { context_version: "2" },
        }),
      );
      expect(api.session(otherAudience)).toEqual(otherBefore);

      const sendSwitch = (version: string, csrf: string) =>
        api.handle(`/api/auth/contexts/switch?audience=${audience}`, {
          method: "POST",
          headers: { "X-Context-Version": version, "X-CSRF-Token": csrf },
          body: JSON.stringify({
            membership_id: defaultMembershipId,
            expected_context_version: version,
          }),
        });
      expect((await sendSwitch("1", before.csrf_token)).status).toBe(409);
      expect((await sendSwitch("2", otherBefore.csrf_token)).status).toBe(403);
      api.contextSwitchEnabled = false;
      expect((await sendSwitch("2", before.csrf_token)).status).toBe(403);
      expect(api.session(audience).active_context.context_version).toBe("2");

      if (audience === "client") await openClientAccountMenu(user);
      else await user.click(screen.getByRole("button", { name: "管理个人菜单" }));
      await user.click(screen.getByRole("button", { name: "退出" }));
      expect(await screen.findByRole("heading", { name: loginHeading })).toBeInTheDocument();
      const logout = api.requests.find(
        (entry) =>
          entry.key ===
          (audience === "admin" ? "DELETE /api/session?audience=admin" : "DELETE /api/session"),
      )!;
      expect(logout.headers.get("X-Context-Version")).toBe("2");
      expect(logout.headers.get("X-CSRF-Token")).toBe(before.csrf_token);
      expect(api.session(otherAudience)).toEqual({ ...otherBefore, context_switch_enabled: false });
    },
  );

  it("discards a pending former session read when a context switch succeeds", async () => {
    const api = new Service();
    api.hasMembership = true;
    api.contextSwitchEnabled = true;
    const releaseSwitch = Promise.withResolvers<void>();
    const switchStarted = Promise.withResolvers<void>();
    const releaseSession = Promise.withResolvers<void>();
    const sessionReadStarted = Promise.withResolvers<AbortSignal | null>();
    const handle = api.handle;
    api.handle = async (input, init) => {
      if (input === "/api/auth/contexts/switch?audience=client") {
        switchStarted.resolve();
        await releaseSwitch.promise;
      }
      const response = await handle(input, init);
      if (input === "/api/session" && holdSessionRead) {
        sessionReadStarted.resolve(init?.signal ?? null);
        await releaseSession.promise;
      }
      return response;
    };
    let holdSessionRead = false;

    const { user, client } = open(api, "/cases");
    await screen.findByRole("heading", { name: "案件", level: 1 });
    await openClientAccountMenu(user);
    await chooseOption(
      user,
      await screen.findByRole("combobox", { name: "切换工作上下文" }),
      "其他租户 · 其他组织",
    );
    await switchStarted.promise;
    holdSessionRead = true;
    const formerSessionRead = client.invalidateQueries({ queryKey: ["session", "client"] });
    const signal = await sessionReadStarted.promise;
    holdSessionRead = false;

    releaseSwitch.resolve();
    await waitFor(() =>
      expect(client.getQueryData(["session", "client"])).toMatchObject({
        tenant_id: "tenant-other",
        active_context: { context_version: "2" },
      }),
    );
    await act(async () => {
      releaseSession.resolve();
      await formerSessionRead;
    });
    expect(client.getQueryData(["session", "client"])).toMatchObject({
      tenant_id: "tenant-other",
      active_context: { context_version: "2" },
    });
    expect(signal?.aborted).toBe(true);
  });

  it.each([200, 403])(
    "discards a manual session revalidation returning %s after a new context is published",
    async (status) => {
      const api = new Service();
      const formerRead = Promise.withResolvers<Response>();
      const releaseFormerRead = Promise.withResolvers<Response>();
      const handle = api.handle;
      let deferNextSessionRead = false;
      api.handle = async (input, init) => {
        if (input === "/api/session" && deferNextSessionRead) {
          deferNextSessionRead = false;
          formerRead.resolve(await handle(input, init));
          return releaseFormerRead.promise;
        }
        return handle(input, init);
      };
      const { client } = open(api, "/cases", <App />, 60_000);
      await screen.findByRole("heading", { name: "案件", level: 1 });

      if (status === 403) api.fail("GET /api/session", 403);
      deferNextSessionRead = true;
      const revalidation = revalidateSessionContext(client, "client");
      const formerResponse = await formerRead.promise;
      expect(formerResponse.status).toBe(status);

      api.tenant = "tenant-other";
      await act(async () => {
        await client.invalidateQueries({ queryKey: queryKeys.session });
      });
      const currentSession = await waitFor(() => {
        const actor = client.getQueryData<Actor>(queryKeys.session);
        expect(actor?.tenant_id).toBe("tenant-other");
        expect(captureCommandContext().identity).toBe(sessionIdentityFor(actor!));
        return actor!;
      });
      const newRecords = ["新租户记录"];
      const recordsKey = ["workbench", "records"];
      client.setQueryData(recordsKey, newRecords);

      let result: Actor | undefined;
      await act(async () => {
        releaseFormerRead.resolve(formerResponse);
        result = await revalidation;
      });
      expect(client.getQueryData(queryKeys.session)).toEqual(currentSession);
      expect(captureCommandContext().identity).toBe(sessionIdentityFor(currentSession));
      expect(client.getQueryData(recordsKey)).toEqual(newRecords);
      expect(result).toBeUndefined();
    },
  );

  it("publishes updated session data from a late manual revalidation of the same context", async () => {
    const api = new Service();
    const formerRead = Promise.withResolvers<Response>();
    const releaseFormerRead = Promise.withResolvers<Response>();
    const handle = api.handle;
    let deferNextSessionRead = false;
    api.handle = async (input, init) => {
      if (input === "/api/session" && deferNextSessionRead) {
        deferNextSessionRead = false;
        formerRead.resolve(await handle(input, init));
        return releaseFormerRead.promise;
      }
      return handle(input, init);
    };
    const { client } = open(api, "/cases", <App />, 60_000);
    await screen.findByRole("heading", { name: "案件", level: 1 });
    deferNextSessionRead = true;
    const revalidation = revalidateSessionContext(client, "client");
    const response = await formerRead.promise;
    const payload = await response.json();
    payload.actor.display_name = "更新后的审查员";
    await act(async () => {
      await client.invalidateQueries({ queryKey: queryKeys.session });
    });
    let result: Actor | undefined;
    await act(async () => {
      releaseFormerRead.resolve(api.json(payload));
      result = await revalidation;
    });
    expect(result?.display_name).toBe("更新后的审查员");
    expect(client.getQueryData<Actor>(queryKeys.session)?.display_name).toBe("更新后的审查员");
    expect(captureCommandContext().identity).toBe(sessionIdentityFor(result!));
  });

  it("propagates a manual session refusal for the current context", async () => {
    const api = new Service();
    const { client } = open(api, "/cases");
    await screen.findByRole("heading", { name: "案件", level: 1 });
    const formerRecords = ["workbench", "former-context"];
    client.setQueryData(formerRecords, ["旧租户记录"]);
    api.fail("GET /api/session", 403);

    await expect(revalidateSessionContext(client, "client")).rejects.toMatchObject({
      status: 403,
    });
    expect(client.getQueryData(formerRecords)).toBeUndefined();
  });

  it("searches from the shared header with the keyboard", async () => {
    const { user, router } = open(new Service(), "/");
    const search = await screen.findByRole("searchbox", { name: "全局搜索" });
    await user.keyboard("{Control>}k{/Control}");
    expect(search).toHaveFocus();
    await user.type(search, "接入{Enter}");
    await waitFor(() => expect(router.state.location.pathname).toBe("/cases"));
    expect(new URLSearchParams(router.state.location.search).get("q")).toBe("接入");
  });

  it("preserves sidebar collapse and expansion across case and contract routes", async () => {
    const { user } = open(new Service(), "/cases");
    await screen.findByRole("heading", { name: "案件", level: 1 });
    await user.click(screen.getByRole("button", { name: "收合侧栏" }));
    expect(screen.getByRole("button", { name: "展开侧栏" })).toHaveAttribute(
      "aria-expanded",
      "false",
    );
    const nav = within(screen.getByRole("navigation", { name: "主导航" }));
    await user.click(nav.getByRole("link", { name: "合同台账" }));
    await screen.findByRole("heading", { name: "合同台账", level: 1 });
    expect(screen.getByRole("button", { name: "展开侧栏" })).toHaveAttribute(
      "aria-expanded",
      "false",
    );
    await user.click(screen.getByRole("button", { name: "展开侧栏" }));
    await user.click(nav.getByRole("link", { name: "案件" }));
    await screen.findByRole("heading", { name: "案件", level: 1 });
    expect(screen.getByRole("button", { name: "收合侧栏" })).toHaveAttribute(
      "aria-expanded",
      "true",
    );
  });

  it("keeps the legacy review and contract material routes without duplicate case lists", async () => {
    const api = new Service();
    api.role = "admin";
    const { router } = open(api, "/review");
    expect(await screen.findByRole("heading", { name: "审一份合同", level: 1 })).toBeVisible();
    expect(screen.queryByRole("heading", { name: "案件列表" })).not.toBeInTheDocument();
    await act(async () => {
      await router.navigate("/contract-desk");
    });
    await waitFor(() => expect(router.state.location.pathname).toBe("/cases"));
    await act(async () => {
      await router.navigate("/contract-desk?open_material=doc-missing");
    });
    await waitFor(() => expect(router.state.location.pathname).toBe("/contract-desk"));
    expect(router.state.location.search).toContain("open_material=doc-missing");
  });

  it("preserves the active session observer through the login transition", async () => {
    const api = new Service();
    api.signedIn = false;
    api.cases.clear();
    const { user } = open(api, "/cases");
    await screen.findByRole("heading", { name: "登录" });
    await user.type(screen.getByLabelText("账号"), "demo-admin");
    await user.type(screen.getByLabelText("密码"), "admin-demo");
    await user.click(screen.getByRole("button", { name: "登录" }));
    expect(await screen.findByRole("heading", { name: "案件", level: 1 })).toBeInTheDocument();
    expect(api.requests.some((entry) => entry.key === "POST /api/session")).toBe(true);
    expect(api.requests.some((entry) => entry.key === "GET /api/cases")).toBe(true);
  });

  it("clears prior identity data and discards a delayed response from the former identity", async () => {
    const api = new Service();
    api.addReview();
    const { client } = open(api, "/cases/c1/reviews/r1");
    expect((await screen.findAllByText("质保期限不一致")).length).toBeGreaterThan(0);
    api.holdNextWorkspaceRead = true;
    const formerIdentityRead = client.invalidateQueries({
      queryKey: ["cases", "c1", "reviews", "r1"],
    });
    await waitFor(() => expect(api.releaseHeldWorkspace).not.toBeNull());
    const heldRequest = api.requests
      .filter((entry) => entry.key === "GET /api/cases/c1/reviews/r1")
      .at(-1)!;
    expect(heldRequest.signal?.aborted).toBe(false);
    api.identity = "u2";
    await client.invalidateQueries({ queryKey: ["session"] });
    // Cancel before clear: the outstanding read of the former identity is aborted,
    // not merely ignored after it lands.
    await waitFor(() => expect(heldRequest.signal?.aborted).toBe(true));
    expect((await screen.findAllByText("乙账号的专属线索")).length).toBeGreaterThan(0);
    const release = api.releaseHeldWorkspace!;
    api.releaseHeldWorkspace = null;
    release();
    await formerIdentityRead;
    expect((await screen.findAllByText("乙账号的专属线索")).length).toBeGreaterThan(0);
    expect(screen.queryByText("质保期限不一致")).not.toBeInTheDocument();
  });

  it("resubscribes the run stream when the session identity changes and ignores the superseded stream", async () => {
    const api = new Service();
    api.addReview();
    const { client } = open(api, "/cases/c1/reviews/r1");
    expect((await screen.findAllByText("质保期限不一致")).length).toBeGreaterThan(0);
    const first = Stream.latest!;
    expect(first.url).toBe("/api/cases/c1/reviews/r1/events");
    expect(first.withCredentials).toBe(true);
    const reviewReads = () =>
      api.requests.filter((entry) => entry.key === "GET /api/cases/c1/reviews/r1").length;
    // Same account id and role, different tenant: this is a session identity
    // change, so the stream must not survive as "the same session".
    api.tenant = "tenant-other";
    await client.invalidateQueries({ queryKey: ["session"] });
    await waitFor(() => expect(first.closed).toBe(true));
    const second = await waitFor(() => {
      const latest = Stream.latest!;
      expect(latest).not.toBe(first);
      return latest;
    });
    expect(second.url).toBe("/api/cases/c1/reviews/r1/events");
    // A delivery queued on the superseded stream cannot trigger the current session's refresh:
    // the hook detaches the handlers, so no refetch is recorded for it.
    const beforeSuperseded = reviewReads();
    act(() => {
      first.onmessage?.({
        data: JSON.stringify({
          seq: 21,
          type: "run_state",
          state: "awaiting_human",
        }),
      });
    });
    expect(first.onmessage).toBeNull();
    expect(reviewReads()).toBe(beforeSuperseded);
    // The active stream drives the refresh exactly once per event.
    act(() => {
      second.onmessage?.({
        data: JSON.stringify({
          seq: 22,
          type: "run_state",
          state: "awaiting_human",
        }),
      });
    });
    await waitFor(() => expect(reviewReads()).toBe(beforeSuperseded + 1));
  });

  it("refreshes a terminal business attempt promptly on a live event", async () => {
    const api = new Service();
    const review = api.addReview("running");
    const { user } = open(api, "/cases/c1/reviews/r1");
    const decision = await screen.findByRole("radio", { name: "确认是风险" });
    expect(decision).toBeDisabled();
    const source = Stream.latest!;
    act(() => source.onopen?.());
    await openReviewSection(user, "执行轨迹");
    expect(await screen.findByText("运行状态已连接")).toBeInTheDocument();
    await openReviewSection(user, "原文核对");
    const progress = await screen.findByRole("button", { name: /^审查中 · 待判断 1 \/ 1$/ });
    expect(progress.closest('[role="status"]')).toHaveAttribute("aria-atomic", "true");
    const focused = screen.getByRole("button", { name: "补充材料" });
    focused.focus();
    const execution = review.execution!;
    const terminal = { ...execution.attempt, state: "awaiting_human", finished_at: at };
    review.execution = { ...execution, attempt: terminal, attempts: [terminal] };
    review.run.state = "awaiting_human";
    api.cases.get("c1")!.latest_run!.state = "awaiting_human";
    act(() =>
      source.onmessage?.({
        data: JSON.stringify({ seq: 1, type: "run_state", state: "awaiting_human" }),
      }),
    );
    await waitFor(() => expect(decision).toBeEnabled());
    expect(await screen.findByRole("button", { name: /^待人工 · 待判断 1 \/ 1$/ })).toBe(progress);
    expect(focused).toHaveFocus();
  });

  it("keeps the run stream connected while an event refreshes case permissions", async () => {
    const api = new Service();
    api.addReview();
    open(api, "/cases/c1/reviews/r1");
    const decision = await screen.findByRole("radio", { name: "确认是风险" });
    await waitFor(() => expect(decision).toBeEnabled());
    const source = Stream.latest!;
    const held = Promise.withResolvers<Response>();
    let pending = false;
    vi.stubGlobal("fetch", (input: RequestInfo | URL, init?: RequestInit) => {
      if (String(input) === "/api/cases/c1" && !pending) {
        pending = true;
        return held.promise;
      }
      return api.handle(input, init);
    });
    try {
      act(() =>
        source.onmessage?.({
          data: JSON.stringify({
            seq: 23,
            type: "run_state",
            state: "awaiting_human",
          }),
        }),
      );
      await waitFor(() => expect(decision).toBeDisabled());
      expect(pending).toBe(true);
      expect(source.closed).toBe(false);
      held.resolve(api.json(api.cases.get("c1")));
      await waitFor(() => expect(decision).toBeEnabled());
      expect(Stream.latest).toBe(source);
    } finally {
      held.resolve(api.json(api.cases.get("c1")));
    }
  });

  it("labels a refused run stream as closed instead of reconnecting", async () => {
    const api = new Service();
    api.addReview();
    open(api, "/cases/c1/reviews/r1");
    expect((await screen.findAllByText("质保期限不一致")).length).toBeGreaterThan(0);
    const source = Stream.latest!;
    // Non-200 connect: the browser closes the stream and does not retry.
    source.readyState = 2;
    act(() => source.onerror?.());
    expect(await screen.findByText(/实时进度连接已关闭/)).toBeInTheDocument();
    expect(screen.queryByText("连接中断，正在按游标重连")).not.toBeInTheDocument();
  });

  it("clears protected workspace data when the session is revoked on an open stream", async () => {
    const api = new Service();
    api.addReview();
    open(api, "/cases/c1/reviews/r1");
    expect((await screen.findAllByText("质保期限不一致")).length).toBeGreaterThan(0);
    api.signedIn = false;
    const source = Stream.latest!;
    source.readyState = 2;
    act(() => source.onerror?.());
    expect(await screen.findByRole("heading", { name: "登录" })).toBeInTheDocument();
    expect(screen.queryByText("质保期限不一致")).not.toBeInTheDocument();
  });

  it("refuses a revoked review read without presenting the cached workspace", async () => {
    const api = new Service();
    api.addReview();
    open(api, "/cases/c1/reviews/r1");
    expect((await screen.findAllByText("质保期限不一致")).length).toBeGreaterThan(0);
    // The refusal must not be masked by a duplicate refetch of the same workspace.
    api.fail("GET /api/cases/c1/reviews/r1", 403);
    act(() => {
      Stream.latest?.onmessage?.({
        data: JSON.stringify({
          seq: 31,
          type: "run_state",
          state: "awaiting_human",
        }),
      });
    });
    const alert = await screen.findByRole("alert");
    expect(alert).toBeVisible();
    expect(screen.queryByText("质保期限不一致")).not.toBeInTheDocument();
    // A refused read must also leave no live stream behind: the browser fails a
    // 403 connect terminally, so the page must not keep a stream it cannot trust.
    expect(Stream.instances.filter((entry) => !entry.closed)).toHaveLength(0);
  });

  it("shows operational totals and unknown queue depth only to administrators", async () => {
    const api = new Service();
    const review = api.addReview("partial");
    review.execution!.all_attempts_usage = {
      input_tokens: null,
      output_tokens: null,
      total_tokens: null,
      calls: 2,
      unknown_calls: 2,
      sources: ["model_http"],
      known_subtotals: {
        input_tokens: null,
        output_tokens: null,
        total_tokens: null,
      },
      cost: null,
    };
    open(api, "/admin/settings", <AdminApp />);
    const operations = await screen.findByRole("region", {
      name: "执行运维统计",
    });
    expect(within(operations).getByText("全部执行记录").parentElement).toHaveTextContent("1");
    expect(within(operations).getByText("用量未知的调用").parentElement).toHaveTextContent("2");
    expect(within(operations).getByText("未报告")).toBeInTheDocument();
  });

  it("does not show admin operational execution metadata to a viewer", async () => {
    const api = new Service();
    api.role = "viewer";
    open(api, "/admin/settings", <AdminApp />);
    expect(await screen.findByRole("alert")).toBeVisible();
    expect(api.requests.some((entry) => entry.key === "GET /api/admin/settings")).toBe(false);
    expect(screen.queryByRole("heading", { name: "执行运维统计" })).not.toBeInTheDocument();
  });

  it("renders an unknown route and returns to cases", async () => {
    const api = new Service();
    const { user } = open(api, "/unknown");
    const heading = await screen.findByRole("heading", { name: "页面不存在", level: 1 });
    const content = within(heading.closest("main")!);
    expect(content.getByRole("link", { name: "返回工作台" })).toHaveAttribute("href", "/");
    await user.click(content.getByRole("link", { name: "打开案件中心" }));
    expect(await screen.findByRole("heading", { name: "案件", level: 1 })).toBeInTheDocument();
  });

  it("renders an unknown admin route and returns to rule pack governance", async () => {
    const api = new Service();
    const { user } = open(api, "/admin/unknown", <AdminApp />);
    const heading = await screen.findByRole("heading", { name: "管理页面不存在", level: 1 });
    const content = within(heading.closest("main")!);
    expect(content.getByRole("link", { name: "返回管理工作台" })).toHaveAttribute(
      "href",
      "/admin/settings",
    );
    await user.click(content.getByRole("link", { name: "规则包治理" }));
    expect(
      await content.findByRole("heading", { name: "规则库 / RulePack 治理", level: 1 }),
    ).toBeInTheDocument();
  });
});
