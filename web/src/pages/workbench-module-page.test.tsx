// File metadata (manifest mirror):
// Purpose: Checks the web behavior for “workbench tasks, workbench knowledge”; representative assertions cover uses assignee and creator IDs for task tabs and resolves authorized case details, creates a dated task and moves its persisted completion to the completed tab, retains task input after an authorization failure and accepts a task without a deadline. It protects the rendered/API state expected by this component without starting the full browser journey.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-28
// Revision: r15
// Copyright: See LICENSE
// End file metadata.

import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { chooseOption, renderWithAntd as render } from "../test/antd";
import { onlineManager, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";
import { setSessionIdentity } from "../api/http";
import { queryKeys } from "../api/queries";
import { workbenchSnapshotKey } from "../api/workbench-queries";
import * as statusText from "../components/status-text";
import { actorReadContextKey } from "../domain/actor-read-context";
import type {
  Actor,
  KnowledgeInput,
  WorkbenchDocument,
  WorkbenchRemediation,
  WorkbenchRun,
  WorkbenchSnapshot,
  WorkbenchTask,
  WorkbenchTaskInput,
  WorkbenchTaskUpdateInput,
} from "../api/types";
import { WorkbenchModulePage } from "./workbench-module-page";
import { AdministrativeTechnicalDetails } from "../components/app-shell-preferences";

const at = "2026-10-21T06:00:00Z";
const later = "2026-10-21T07:00:00Z";
const policyV1 = "1".repeat(64);
const policyV2 = "2".repeat(64);
const referenceVersion = "3".repeat(64);
const clients: QueryClient[] = [];
type User = ReturnType<typeof userEvent.setup>;

function task(
  overrides: Partial<WorkbenchTask> & { can_complete?: boolean } = {},
): WorkbenchTask & { can_complete?: boolean } {
  return {
    id: "task/assigned",
    case_id: "case/alpha",
    title: "核实付款依据",
    kind: "decision",
    assignee_id: "reviewer-1",
    due_at: "2026-10-28T15:59:59Z",
    status: "open",
    priority: "high",
    finding_id: "finding/payment",
    version: 7,
    created_by: "reviewer-2",
    created_at: at,
    updated_at: at,
    can_complete: true,
    ...overrides,
  };
}

function document(overrides: Partial<WorkbenchDocument> = {}): WorkbenchDocument {
  return {
    id: "document/source",
    case_id: "case/alpha",
    case_title: "专线采购案件",
    role: "draft_contract",
    filename: "采购原件.pdf",
    media_type: "application/pdf",
    digest: "original-sha256",
    size: 2048,
    parse_status: "ready",
    parse_error: null,
    created_at: at,
    superseded: false,
    parsed_document: {
      id: overrides.id ? `parsed/${overrides.id}` : "parsed/source",
      document_id: overrides.id ?? "document/source",
      original_digest: "original-sha256",
      parser_id: "pdf-parser",
      parser_version: "3.2.1",
      config_hash: "config-sha256",
      normalization_version: "normalization-v2",
      normalized_digest: "normalized-sha256",
      ir_digest: "ir-sha256",
      artifact_digest: "artifact-sha256",
      created_at: at,
      status: "ready",
    },
    ...overrides,
  };
}

function run(overrides: Partial<WorkbenchRun> = {}): WorkbenchRun {
  return {
    id: "run/current",
    case_id: "case/alpha",
    case_title: "专线采购案件",
    state: "completed",
    created_at: at,
    updated_at: later,
    attempt_id: "attempt/frozen-3",
    started_at: at,
    finished_at: later,
    usage: {
      input_tokens: 120,
      output_tokens: 30,
      total_tokens: 150,
      calls: 7,
      unknown_calls: 2,
      sources: ["provider", "gateway"],
      known_subtotals: {
        input_tokens: 120,
        output_tokens: 30,
        total_tokens: 150,
      },
      cost: null,
    },
    ...overrides,
  };
}

function remediation(overrides: Partial<WorkbenchRemediation> = {}): WorkbenchRemediation {
  return {
    id: "remediation/open",
    case_id: "case/alpha",
    case_title: "专线采购案件",
    run_id: "run/original",
    attempt_id: "attempt/original",
    finding_ids: ["finding/payment"],
    assignee_id: "reviewer-2",
    due_at: "2026-10-29T15:59:59Z",
    measure: "补充付款材料",
    status: "open",
    version: 4,
    document_ids: ["document/source", "not-in-authorized-snapshot"],
    reason: "缺少签章",
    verification_run_id: null,
    verification_attempt_id: null,
    created_at: at,
    updated_at: later,
    ...overrides,
  };
}

function snapshot(): WorkbenchSnapshot {
  return {
    schema_version: "workbench/v1",
    generated_at: later,
    period: "week",
    dashboard: {
      visible_cases: 2,
      my_pending_tasks: 1,
      overdue_tasks: 0,
      pending_review_cases: 1,
      remediation_cases: 1,
      completed_reviews: 1,
      average_duration_ms: null,
      progress: [],
      risks: [],
    },
    cases: [
      {
        id: "case/alpha",
        title: "专线采购案件",
        contract_type: "procurement_ict",
        document_count: 2,
        pending_decisions: 1,
        latest_run: {
          id: "run/current",
          state: "completed",
          updated_at: later,
        },
        updated_at: later,
        business_line: "ENT",
        scenario: "telecom_dedicated_line",
        business_status: "active",
        archived_at: null,
        can_create_task: true,
        severity: "high",
        progress: 80,
        profile: {
          case_id: "case/alpha",
          number: "ENT-026",
          customer: "甲方",
          supplier: "乙方",
          contract_category: "专线",
          owner_id: "reviewer-2",
          due_at: null,
          version: 2,
          updated_at: at,
        },
      },
      {
        id: "case-empty",
        title: "未启动案件",
        contract_type: "procurement_ict",
        document_count: 1,
        pending_decisions: 0,
        latest_run: null,
        updated_at: at,
        archived_at: null,
        profile: null,
        severity: null,
        progress: null,
      },
    ],
    profiles: [],
    relations: [],
    tasks: [
      task(),
      task({
        id: "task-created",
        title: "我创建的复核",
        assignee_id: "reviewer-2",
        created_by: "reviewer-1",
        status: "in_progress",
        priority: "low",
      }),
      task({
        id: "task-completed",
        title: "历史已办任务",
        assignee_id: "reviewer-2",
        created_by: null,
        status: "completed",
        due_at: null,
      }),
    ],
    knowledge: [
      {
        id: "knowledge-policy",
        version_id: policyV2,
        title: "采购安全制度",
        version: "2.0.0",
        body: "签约前必须完成安全性评估。SPECIAL-CLAUSE 必须留存。",
        source_type: "synthetic_policy",
        effective_at: null,
        created_by: "reviewer-1",
        created_at: at,
      },
      {
        id: "knowledge-reference",
        version_id: referenceVersion,
        title: "外部参考资料",
        version: "2026-10",
        body: "供应商应提供资质材料。",
        source_type: "reference",
        effective_at: at,
        created_by: "former-member",
        created_at: later,
      },
    ],
    members: [
      {
        id: "reviewer-1",
        display_name: "审查员甲",
        role: "reviewer",
        tenant_id: "tenant-public",
        org_id: "org-alpha",
      },
      {
        id: "reviewer-2",
        display_name: "管理员乙",
        role: "admin",
        tenant_id: "tenant-public",
        org_id: "org-beta",
      },
      {
        id: "reviewer-idle",
        display_name: "未活动成员",
        role: "reviewer",
        tenant_id: "tenant-public",
        org_id: "org-beta",
      },
    ],
    remediations: [
      remediation(),
      remediation({
        id: "remediation-reopened",
        measure: "重新整改付款条款",
        status: "reopened",
      }),
      remediation({
        id: "remediation-submitted",
        measure: "等待复核签章",
        status: "submitted",
        verification_run_id: "run/verification",
        verification_attempt_id: "attempt/verification",
      }),
      remediation({
        id: "remediation-closed",
        measure: "已关闭签章整改",
        status: "closed",
      }),
    ],
    reports: [
      {
        id: "report/frozen-2",
        case_id: "case/alpha",
        case_title: "专线采购案件",
        version: 2,
        run_id: "run/report-2",
        attempt_id: "attempt/report-2",
        input_hash: "input-v2-sha256",
        output_hash: "output-v2-sha256",
        decision_snapshot_hash: "decision-v2-sha256",
        digest: "report-v2-sha256",
        created_at: later,
      },
      {
        id: "report/frozen-1",
        case_id: "case/alpha",
        case_title: "专线采购案件",
        version: 1,
        run_id: "run/report-1",
        attempt_id: "attempt/report-1",
        input_hash: "input-v1-sha256",
        output_hash: "output-v1-sha256",
        decision_snapshot_hash: "decision-v1-sha256",
        digest: "report-v1-sha256",
        created_at: at,
      },
      {
        id: "report-single",
        case_id: "case-empty",
        case_title: "独立单版案件",
        version: 1,
        run_id: "run-single",
        attempt_id: "attempt-single",
        input_hash: "input-single",
        output_hash: "output-single",
        decision_snapshot_hash: "decision-single",
        digest: "digest-single",
        created_at: at,
      },
    ],
    documents: [
      document(),
      document({
        id: "document/mismatch",
        filename: "来源不一致.txt",
        digest: "replaced-original-sha256",
        parse_status: "failed",
      }),
      document({
        id: "document-unparsed",
        case_id: "case-empty",
        case_title: "未启动案件",
        filename: "尚未解析.txt",
        parsed_document: null,
        parse_status: "pending",
        size: 0,
      }),
    ],
    runs: [
      run(),
      run({
        id: "run-no-usage",
        case_id: "case-empty",
        case_title: "失败且无用量的案件",
        state: "failed",
        usage: null,
        attempt_id: null,
        started_at: null,
        finished_at: null,
      }),
    ],
    audit: [
      {
        id: "audit-case-1",
        case_id: "case/alpha",
        case_title: "专线采购案件",
        actor_id: "reviewer-1",
        actor_name: "审查员甲",
        action: "task.created",
        at,
        summary: "创建付款核对任务",
      },
      {
        id: "audit-case-2",
        case_id: "case/alpha",
        case_title: "专线采购案件",
        actor_id: "reviewer-2",
        actor_name: "管理员乙",
        action: "remediation.submitted",
        at: "2026-10-21T05:00:00Z",
        summary: "提交签章材料",
      },
      {
        id: "audit-platform",
        case_id: null,
        case_title: null,
        actor_id: "reviewer-2",
        actor_name: "管理员乙",
        action: "rulepack.published",
        at,
        summary: "发布运营商规则包",
      },
      {
        id: "audit-mine-platform",
        case_id: null,
        case_title: null,
        actor_id: "reviewer-1",
        actor_name: "审查员甲",
        action: "knowledge.created",
        at: later,
        summary: "维护安全制度",
      },
      {
        id: "audit-detached",
        case_id: "case-not-in-snapshot",
        case_title: null,
        actor_id: "reviewer-2",
        actor_name: "管理员乙",
        action: "case.updated",
        at,
        summary: "更新旧案件资料",
      },
    ],
    templates: [
      {
        id: "template/line",
        name: "专线服务模板",
        version: "3.0.0",
        digest: "template-sha256",
        fields: [
          { key: "supplier", label: "供应商", type: "string", required: true },
          { key: "amount", label: "金额", type: "decimal", required: true },
          { key: "basis", label: "口径", type: "enum", required: true },
          { key: "note", label: "备注", type: "textarea", required: false },
        ],
      },
    ],
    model: {
      name: "model/configured",
      ocr_name: "ocr/model",
      status: "configured",
      label: "已登记审查模型",
    },
    tools: [
      {
        id: "tool/read-only",
        name: "授权证据检索",
        description: "读取案件内证据",
        capabilities: ["search", "read"],
        calls: 19,
        last_status: "completed",
      },
      {
        id: "tool/no-data",
        name: "尚未使用工具",
        description: "只返回登记信息",
        capabilities: [],
        calls: 0,
        last_status: null,
      },
    ],
  };
}

function json(value: unknown, status = 200): Response {
  return new Response(JSON.stringify(value), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

// Only HTTP is replaced: response parsing, query invalidation and all page
// projections run against the same stateful service fixture.
class WorkbenchService {
  snapshot = snapshot();
  responseSnapshot: unknown = undefined;
  actorId = "reviewer-1";
  membershipId = "member-reviewer-1";
  requests: { key: string; body: unknown }[] = [];
  failures = new Map<string, { status: number; message: string }[]>();
  taskVersions = new Map<string, number>();
  unsupportedTaskCapabilities = false;
  revokeTaskCapabilityOnFailure = false;
  unsupportedTaskCreationCapabilities = false;
  revokeTaskCreationCapabilityOnFailure = false;
  snapshotGate: ReturnType<typeof Promise.withResolvers<void>> | null = null;
  sessionGate: ReturnType<typeof Promise.withResolvers<void>> | null = null;
  taskCreationGate: Promise<void> | null = null;
  knowledgeResponses = new Map<string, unknown>();
  pendingKnowledge = new Map<string, Promise<Response>>();
  pendingPreviews = new Map<string, Promise<Response>>();

  fail(key: string, status: number, message: string) {
    this.failures.set(key, [...(this.failures.get(key) ?? []), { status, message }]);
  }

  handle = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const path = String(input);
    const method = init?.method ?? "GET";
    const key = `${method} ${path}`;
    const body: unknown = typeof init?.body === "string" ? JSON.parse(init.body) : null;
    this.requests.push({ key, body });
    const failure = this.failures.get(key)?.shift();
    if (failure) {
      if (this.revokeTaskCreationCapabilityOnFailure && method === "POST") {
        const caseId = decodeURIComponent(
          new URL(path, "http://workbench.test").pathname.split("/").at(3) ?? "",
        );
        const caseToRevoke = this.snapshot.cases.find((item) => item.id === caseId);
        if (caseToRevoke) caseToRevoke.can_create_task = false;
      }
      if (this.revokeTaskCapabilityOnFailure && method === "PUT") {
        const taskId = decodeURIComponent(
          new URL(path, "http://workbench.test").pathname.split("/").at(-1) ?? "",
        );
        const taskToRevoke = this.snapshot.tasks.find((item) => item.id === taskId);
        if (taskToRevoke) taskToRevoke.can_complete = false;
      }
      return json(
        {
          error: {
            code: failure.status === 409 ? "conflict" : "request_failed",
            message: failure.message,
            retryable: false,
          },
        },
        failure.status,
      );
    }
    if (key === "GET /api/session" && this.sessionGate) await this.sessionGate.promise;
    if (key === "GET /api/session")
      return json({
        audience: "client",
        actor: {
          id: this.actorId,
          display_name: "审查员甲",
          role: "reviewer",
          tenant_id: "tenant-public",
          org_id: "org-alpha",
        },
        active_context: {
          membership_id: this.membershipId,
          tenant_id: "tenant-public",
          tenant_name: "公开租户",
          org_id: "org-alpha",
          org_name: "甲组织",
          context_version: "1",
        },
        principal_id: "principal-reviewer-1",
        csrf_token: "test-csrf",
        context_switch_enabled: false,
      });
    if (key.startsWith("GET /api/workbench?period=week") && this.snapshotGate)
      await this.snapshotGate.promise;
    if (
      key.startsWith("GET /api/workbench?period=week") &&
      this.unsupportedTaskCapabilities &&
      key.includes("task_capabilities=1")
    )
      return json({ error: { message: "旧工作台不支持任务 capability" } }, 422);
    if (
      key.startsWith("GET /api/workbench?period=week") &&
      this.unsupportedTaskCreationCapabilities &&
      key.includes("task_capabilities=1")
    )
      return json({ error: { message: "旧工作台不支持案件创建 capability" } }, 422);
    if (key.startsWith("GET /api/workbench?period=")) {
      const period = new URL(path, "http://localhost").searchParams.get("period");
      return period === "week"
        ? json(this.responseSnapshot ?? this.snapshot)
        : json({ ...this.snapshot, period });
    }
    if (key === "GET /api/settings")
      return json({
        model: { status: "disabled", label: "服务端规则模式" },
        queue: { depth: null, oldest_wait_ms: null },
        redaction_policy: "案件正文按授权脱敏",
        users: [],
      });
    const preview = this.pendingPreviews.get(key);
    if (preview) return preview;
    const parts = new URL(path, "http://workbench.test").pathname
      .split("/")
      .map(decodeURIComponent);
    if (
      method === "GET" &&
      parts[2] === "cases" &&
      parts[4] === "documents" &&
      parts[6] === "original"
    ) {
      return new Response(new Uint8Array([137, 80, 78, 71]), {
        headers: { "Content-Type": "image/png" },
      });
    }
    if (method === "GET" && parts[2] === "cases" && parts[4] === "reports" && parts.length === 6) {
      return new Response("<html><body><h1>冻结审查报告</h1><p>报告正文示例</p></body></html>", {
        headers: { "Content-Type": "text/html; charset=utf-8" },
      });
    }
    if (
      method === "GET" &&
      parts[2] === "knowledge" &&
      parts[4] === "versions" &&
      parts.length === 6
    ) {
      const pending = this.pendingKnowledge.get(key);
      if (pending) return pending;
      if (this.knowledgeResponses.has(key)) return json(this.knowledgeResponses.get(key));
      const item = this.snapshot.knowledge.find(
        (entry) => entry.id === parts[3] && entry.version_id === parts[5],
      );
      return item ? json(item) : json({ error: "知识版本不存在" }, 404);
    }
    if (method === "POST" && parts[2] === "cases" && parts[4] === "tasks") {
      if (this.taskCreationGate) await this.taskCreationGate;
      const submitted = body as WorkbenchTaskInput;
      if (
        !this.snapshot.cases.some((item) => item.id === parts[3]) ||
        !this.snapshot.members.some((item) => item.id === submitted.assignee_id)
      )
        return json({ error: "案件或责任人不可见" }, 403);
      const created = task({
        ...submitted,
        id: "task/server-created",
        case_id: parts[3],
        version: 1,
        created_by: this.actorId,
        updated_at: later,
      });
      this.snapshot.tasks.push(created);
      return json(created, 201);
    }
    if (method === "PUT" && parts[2] === "cases" && parts[4] === "tasks") {
      const submitted = body as WorkbenchTaskUpdateInput;
      const index = this.snapshot.tasks.findIndex(
        (item) => item.id === parts[5] && item.case_id === parts[3],
      );
      const current = this.snapshot.tasks[index];
      if (!current) return json({ error: "任务不存在" }, 404);
      const version = this.taskVersions.get(current.id) ?? current.version;
      if (submitted.expected_version !== version)
        return json(
          {
            error: {
              code: "conflict",
              message: "该任务版本已更新，请刷新后重试",
            },
          },
          409,
        );
      const { expected_version: _expectedVersion, ...changes } = submitted;
      const updated = {
        ...current,
        ...changes,
        version: version + 1,
        updated_at: later,
      };
      this.snapshot.tasks[index] = updated;
      return json(updated);
    }
    if (key === "POST /api/knowledge") {
      const submitted = body as KnowledgeInput;
      if (!submitted.title.trim() || !submitted.version.trim() || !submitted.body.trim())
        return json({ error: "标题、版本与全文不能为空" }, 422);
      if (
        this.snapshot.knowledge.some(
          (item) => item.id === submitted.id && item.version === submitted.version,
        )
      )
        return json({ error: "知识条目 ID 已存在" }, 409);
      const created = {
        ...submitted,
        id: submitted.id ?? "knowledge-server-generated",
        version_id: (this.snapshot.knowledge.length + 16).toString(16).padStart(64, "0"),
        created_by: this.actorId,
        created_at: later,
      };
      this.snapshot.knowledge.push(created);
      return json(created, 201);
    }
    return json({ error: `没有测试路由：${key}` }, 404);
  };
}

function addPolicyV1(service: WorkbenchService) {
  const current = service.snapshot.knowledge.find((entry) => entry.version_id === policyV2);
  if (!current) throw new Error("policy fixture is missing");
  service.snapshot.knowledge.push({
    ...current,
    version_id: policyV1,
    version: "1.0.0",
    body: "旧版本限定：签约前核实供应商资质。",
  });
}

function open(module: string, service = new WorkbenchService(), search = "") {
  setSessionIdentity({
    id: service.actorId,
    role: "reviewer",
    audience: "client",
    tenant_id: "tenant-public",
    org_id: "org-alpha",
    principal_id: "principal-reviewer-1",
    active_context: { context_version: "1" },
    csrf_token: "test-csrf",
  });
  vi.stubGlobal("fetch", vi.fn(service.handle));
  const client = new QueryClient({
    defaultOptions: {
      queries: { retry: false, gcTime: 300_000 },
      mutations: { retry: false },
    },
  });
  clients.push(client);
  const router = createMemoryRouter(
    [
      {
        path: "/workbench/:module",
        element: <WorkbenchModulePage />,
      },
    ],
    { initialEntries: [`/workbench/${module}${search}`] },
  );
  const view = render(
    <QueryClientProvider client={client}>
      <AdministrativeTechnicalDetails>
        <RouterProvider router={router} />
      </AdministrativeTechnicalDetails>
    </QueryClientProvider>,
  );
  return { ...view, service, router, client, user: userEvent.setup() };
}

async function list(title: string) {
  return within(await screen.findByRole("region", { name: `${title}记录` }));
}

function details() {
  return within(screen.getByRole("dialog"));
}

function expectField(label: string, value: string) {
  expect(details().getByText(label, { selector: "dt" }).nextElementSibling).toHaveTextContent(
    value,
  );
}

function expectDisplayField(label: string, value: string) {
  const content = details().getByText(label, { selector: "dt" }).nextElementSibling;
  expect(content).toBeVisible();
  expect(content).toHaveTextContent(value);
  expect(content?.querySelector("details")).toBeNull();
}

async function expectTechnicalField(user: User, label: string, value: string) {
  const toggle = details().getByText(/溯源记录/, {
    selector: "summary",
  });
  if (!(toggle.closest("details") as HTMLDetailsElement | null)?.open) await user.click(toggle);
  const content = details().getByText(label, { selector: "dt" }).nextElementSibling;
  if (!content) throw new Error(`missing technical field ${label}`);
  expect(within(content as HTMLElement).getByText(value, { selector: "code" })).toBeVisible();
}

async function detailTab(user: User, name: string) {
  await user.click(within(details().getByRole("tablist")).getByRole("tab", { name }));
}

async function category(user: User, _title: string, name: string) {
  const dialog = screen.queryByRole("dialog");
  if (dialog) {
    await user.click(within(dialog).getByRole("button", { name: "关闭记录详情" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  }
  const tabs = within(screen.getAllByRole("tablist")[0]!);
  await user.click(tabs.getByRole("tab", { name }));
}

async function selectRecord(user: User, name: RegExp | string) {
  await user.click(within(screen.getByRole("row", { name })).getByRole("button"));
}

async function openFirstRecord(title: string) {
  const rows = await list(title);
  await userEvent.setup().click(within(rows.getByRole("table")).getAllByRole("button")[0]!);
}

afterEach(() => {
  cleanup();
  for (const client of clients.splice(0)) client.clear();
  setSessionIdentity(null);
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("workbench tasks", () => {
  it("hides cached module records during session revalidation", async () => {
    const service = new WorkbenchService();
    const { client } = open("tasks", service);
    const rows = await list("审查任务");
    expect(await rows.findByRole("row", { name: /核实付款依据/ })).toBeInTheDocument();
    service.sessionGate = Promise.withResolvers<void>();
    const revalidation = client.invalidateQueries({ queryKey: queryKeys.session, exact: true });

    expect(await screen.findByRole("heading", { name: "正在加载审查任务" })).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "审查任务记录" })).not.toBeInTheDocument();
    const hiddenModule = window.document.querySelector(".module-page")?.parentElement;
    expect(hiddenModule).toHaveAttribute("hidden");
    expect(hiddenModule).toHaveAttribute("inert");
    expect(hiddenModule).toHaveStyle({ display: "none" });
    expect(screen.queryByRole("button", { name: "标记任务完成" })).not.toBeInTheDocument();
    service.sessionGate.resolve();
    service.sessionGate = null;
    await revalidation;
    const refreshedRows = await list("审查任务");
    expect(await refreshedRows.findByRole("row", { name: /核实付款依据/ })).toBeInTheDocument();
  });

  it("hides cached module records during snapshot revalidation", async () => {
    const service = new WorkbenchService();
    const { client } = open("tasks", service);
    const rows = await list("审查任务");
    expect(await rows.findByRole("row", { name: /核实付款依据/ })).toBeInTheDocument();
    service.snapshotGate = Promise.withResolvers<void>();
    const refresh = client.invalidateQueries({ queryKey: queryKeys.workbenchPrefix });

    expect(await screen.findByRole("heading", { name: "正在加载审查任务" })).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "审查任务记录" })).not.toBeInTheDocument();
    const hiddenModule = window.document.querySelector(".module-page")?.parentElement;
    expect(hiddenModule).toHaveAttribute("hidden");
    expect(hiddenModule).toHaveAttribute("inert");
    expect(hiddenModule).toHaveStyle({ display: "none" });
    expect(screen.queryByRole("button", { name: "标记任务完成" })).not.toBeInTheDocument();
    service.snapshotGate.resolve();
    service.snapshotGate = null;
    await refresh;
    const refreshedRows = await list("审查任务");
    expect(await refreshedRows.findByRole("row", { name: /核实付款依据/ })).toBeInTheDocument();
  });

  it.each([
    ["authorized case", true, false, true],
    ["denied case", false, false, false],
    ["missing field", undefined, false, false],
    ["legacy server", undefined, true, false],
  ])(
    "offers task creation only when a case grants it (%s)",
    async (_label, canCreate, unsupported, visible) => {
      const service = new WorkbenchService();
      service.unsupportedTaskCreationCapabilities = unsupported;
      if (canCreate === undefined) delete service.snapshot.cases[0]!.can_create_task;
      else service.snapshot.cases[0]!.can_create_task = canCreate;
      open("tasks", service);
      await list("审查任务");

      if (visible) {
        expect(screen.getByRole("button", { name: "分派任务" })).toBeInTheDocument();
      } else {
        expect(screen.queryByRole("button", { name: "分派任务" })).not.toBeInTheDocument();
        expect(screen.queryByRole("button", { name: "新增知识" })).not.toBeInTheDocument();
      }
    },
  );

  it("offers only authorized cases in the task creation form", async () => {
    const { user, service } = open("tasks");
    await list("审查任务");
    await user.click(screen.getByRole("button", { name: "分派任务" }));
    await user.click(screen.getByRole("combobox", { name: "关联案件" }));

    expect(
      screen.getByRole("option", { name: /专线采购案件.*案件标识 case\/alpha/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("option", { name: /未启动案件.*案件标识 case-empty/ }),
    ).not.toBeInTheDocument();
    await user.type(screen.getByRole("combobox", { name: "关联案件" }), "case/alpha");
    await user.click(screen.getByRole("option", { name: /专线采购案件.*案件标识 case\/alpha/ }));
    await chooseOption(
      user,
      screen.getByRole("combobox", { name: "责任人" }),
      "审查员甲，reviewer",
    );
    await user.type(screen.getByRole("textbox", { name: "任务名称" }), "按精确身份分派");
    await user.click(screen.getByRole("button", { name: "保存任务" }));
    await waitFor(() =>
      expect(
        service.requests.some((item) => item.key === "POST /api/cases/case%2Falpha/tasks"),
      ).toBe(true),
    );
  });

  it.each([
    ["resumes a queued task for the submitted case after the selection changes", false],
    ["does not resume a queued task after the session context changes", true],
  ])("%s", async (_name, changeContext) => {
    const service = new WorkbenchService();
    service.snapshot.cases.find((item) => item.id === "case-empty")!.can_create_task = true;
    const { user, client } = open("tasks", service);
    await list("审查任务");
    await user.click(screen.getByRole("button", { name: "分派任务" }));
    await chooseOption(user, screen.getByLabelText("关联案件"), /专线采购案件.*case\/alpha/);
    await chooseOption(user, screen.getByLabelText("责任人"), "审查员甲，reviewer");
    await user.type(screen.getByLabelText("任务名称"), "提交时选定的案件");
    const taskRequests = () =>
      service.requests.filter(({ key }) => /^POST \/api\/cases\/.+\/tasks$/.test(key));

    act(() => onlineManager.setOnline(false));
    try {
      await user.click(screen.getByRole("button", { name: "保存任务" }));
      expect(await screen.findByRole("button", { name: "正在保存" })).toBeDisabled();
      expect(taskRequests()).toHaveLength(0);
      if (changeContext) {
        const actor = client.getQueryData<Actor>(queryKeys.session)!;
        setSessionIdentity({ ...actor, csrf_token: "new-session-proof" });
      } else {
        await chooseOption(user, screen.getByLabelText("关联案件"), /未启动案件.*case-empty/);
      }
      act(() => onlineManager.setOnline(true));

      if (changeContext) {
        await waitFor(() =>
          expect(client.getMutationCache().getAll()[0]?.state.status).toBe("error"),
        );
        expect(taskRequests()).toHaveLength(0);
      } else {
        await waitFor(() => expect(taskRequests()).toHaveLength(1));
        expect(taskRequests()[0]!.key).toBe("POST /api/cases/case%2Falpha/tasks");
      }
    } finally {
      act(() => onlineManager.setOnline(true));
    }
  });

  it("preserves the knowledge creation entry without task capability", async () => {
    const service = new WorkbenchService();
    for (const item of service.snapshot.cases) item.can_create_task = false;
    open("knowledge", service);
    expect(await screen.findByRole("button", { name: "新增知识" })).toBeInTheDocument();
  });

  it("clears the task form and selected case after an identity context switch", async () => {
    const service = new WorkbenchService();
    const { user, client } = open("tasks", service);
    await list("审查任务");
    await user.click(screen.getByRole("button", { name: "分派任务" }));
    await chooseOption(
      user,
      screen.getByRole("combobox", { name: "关联案件" }),
      /专线采购案件.*案件标识 case\/alpha/,
    );
    await user.type(screen.getByRole("textbox", { name: "任务名称" }), "旧身份任务");

    service.snapshot.cases[0]!.can_create_task = false;
    service.snapshotGate = Promise.withResolvers<void>();
    client.setQueryData(queryKeys.session, {
      id: service.actorId,
      display_name: "审查员甲",
      role: "viewer",
      tenant_id: "tenant-public",
      org_id: "org-alpha",
      audience: "client",
      active_context: {
        membership_id: "member-reviewer-1",
        tenant_id: "tenant-public",
        tenant_name: "公开租户",
        org_id: "org-alpha",
        org_name: "甲组织",
        context_version: "2",
      },
      principal_id: "principal-reviewer-1",
      csrf_token: "test-csrf",
      context_switch_enabled: false,
    });

    expect(await screen.findByRole("heading", { name: "正在加载审查任务" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "分派任务" })).not.toBeInTheDocument();
    expect(screen.queryByRole("textbox", { name: "任务名称" })).not.toBeInTheDocument();
    service.snapshotGate.resolve();
    service.snapshotGate = null;
    await waitFor(() =>
      expect(screen.getByRole("heading", { name: /审查任务/ })).toBeInTheDocument(),
    );
    expect(screen.queryByRole("button", { name: "分派任务" })).not.toBeInTheDocument();
    expect(screen.queryByRole("textbox", { name: "任务名称" })).not.toBeInTheDocument();
  });

  it("refreshes task creation capability after a refusal and closes the revoked form", async () => {
    const service = new WorkbenchService();
    service.revokeTaskCreationCapabilityOnFailure = true;
    service.fail("POST /api/cases/case%2Falpha/tasks", 403, "任务创建权限已撤销");
    const { user } = open("tasks", service);
    await list("审查任务");
    await user.click(screen.getByRole("button", { name: "分派任务" }));
    await chooseOption(
      user,
      screen.getByRole("combobox", { name: "关联案件" }),
      /专线采购案件.*案件标识 case\/alpha/,
    );
    await chooseOption(
      user,
      screen.getByRole("combobox", { name: "责任人" }),
      "审查员甲，reviewer",
    );
    await user.type(screen.getByRole("textbox", { name: "任务名称" }), "授权外任务");
    await user.click(screen.getByRole("button", { name: "保存任务" }));

    await waitFor(() =>
      expect(screen.queryByRole("button", { name: "分派任务" })).not.toBeInTheDocument(),
    );
    expect(screen.queryByRole("textbox", { name: "任务名称" })).not.toBeInTheDocument();
    expect(service.requests.filter((request) => request.key === "GET /api/session")).toHaveLength(
      2,
    );
    expect(
      service.requests.filter((request) => request.key.includes("GET /api/workbench?period=week")),
    ).toHaveLength(2);
  });

  it.each([
    ["explicit denial", false, false],
    ["missing field", undefined, false],
    ["legacy server fallback", true, true],
  ])(
    "hides task completion without an affirmative capability (%s)",
    async (_name, canComplete, unsupported) => {
      const service = new WorkbenchService();
      service.unsupportedTaskCapabilities = unsupported;
      if (canComplete === undefined) delete service.snapshot.tasks[0]!.can_complete;
      else service.snapshot.tasks[0]!.can_complete = canComplete;
      open("tasks", service);
      const rows = await list("审查任务");
      await openFirstRecord("审查任务");

      expect(rows.getByRole("button", { name: /核实付款依据/ })).toBeInTheDocument();
      expect(details().getByRole("link", { name: "打开关联记录" })).toHaveAttribute(
        "href",
        "/cases/case%2Falpha/reviews/run%2Fcurrent",
      );
      expect(screen.queryByRole("button", { name: "标记任务完成" })).not.toBeInTheDocument();
    },
  );

  it("refreshes the session and workbench after a completion refusal", async () => {
    const service = new WorkbenchService();
    service.revokeTaskCapabilityOnFailure = true;
    service.fail("PUT /api/cases/case%2Falpha/tasks/task%2Fassigned", 403, "任务完成权限已撤销");
    const { user } = open("tasks", service);
    await list("审查任务");
    await openFirstRecord("审查任务");
    expect(details().getByRole("button", { name: "标记任务完成" })).toBeInTheDocument();
    await user.click(details().getByRole("button", { name: "标记任务完成" }));

    expect(await screen.findByRole("alert")).toBeInTheDocument();
    expect(service.requests.map((request) => request.key)).toContain(
      "PUT /api/cases/case%2Falpha/tasks/task%2Fassigned",
    );
    expect(service.snapshot.tasks.find((item) => item.id === "task/assigned")?.can_complete).toBe(
      false,
    );
    expect(
      service.requests.filter((request) => request.key.includes("GET /api/workbench?period=week")),
    ).toHaveLength(2);
    await waitFor(() =>
      expect(details().queryByRole("button", { name: "标记任务完成" })).not.toBeInTheDocument(),
    );
    expect(service.requests.filter((request) => request.key === "GET /api/session")).toHaveLength(
      2,
    );
    expect(
      service.requests.filter((request) => request.key.includes("GET /api/workbench?period=week")),
    ).toHaveLength(2);
  });

  it("uses assignee and creator IDs for task tabs and resolves authorized case details", async () => {
    const service = new WorkbenchService();
    service.snapshot.tasks[0]!.due_at = "";
    const { user } = open("tasks", service);
    const rows = await list("审查任务");
    await openFirstRecord("审查任务");
    expect(await rows.findByRole("row", { name: /核实付款依据/ })).toHaveClass(
      "module-row-selected",
    );
    expect(rows.queryByRole("button", { name: /我创建的复核/ })).not.toBeInTheDocument();
    expect(rows.queryByRole("button", { name: /历史已办任务/ })).not.toBeInTheDocument();
    expectField("责任人", "审查员甲");
    expectDisplayField("任务类型", "审查判断");
    expectDisplayField("优先级", "高优先级");
    expectDisplayField("状态", "待处理");
    const taskSummary = details().getByLabelText("所选任务摘要");
    expect(within(taskSummary).getByText("待处理")).toBeInTheDocument();
    expect(within(taskSummary).getByText("审查员甲")).toBeInTheDocument();
    expect(within(taskSummary).getByText("未设期限")).toBeInTheDocument();
    expect(within(taskSummary).getByText("专线采购案件")).toBeInTheDocument();
    await expectTechnicalField(user, "任务类型编码", "decision");
    await expectTechnicalField(user, "状态编码", "open");
    expectField("版本", "7");
    expect(details().getByRole("button", { name: "标记任务完成" })).toBeInTheDocument();
    expect(details().getByRole("link", { name: "打开关联记录" })).toHaveAttribute(
      "href",
      "/cases/case%2Falpha/reviews/run%2Fcurrent",
    );
    await detailTab(user, "处理记录");
    expect(details().getByText(/创建付款核对任务/)).toBeInTheDocument();
    await expectTechnicalField(user, "事件 1 操作编码", "task.created");
    expect(details().getByText(/提交签章材料/)).toBeInTheDocument();
    expect(details().queryByText(/维护安全制度/)).not.toBeInTheDocument();
    await detailTab(user, "关联材料");
    expectDisplayField("采购原件.pdf", "拟签合同，已解析");
    await expectTechnicalField(user, "材料 1 标识", "document/source");
    await expectTechnicalField(user, "材料 1 角色编码", "draft_contract");
    expect(details().getByRole("link", { name: "读取 采购原件.pdf" })).toHaveAttribute(
      "href",
      "/api/cases/case%2Falpha/documents/document%2Fsource/original",
    );
    expect(details().queryByRole("link", { name: "读取 尚未解析.txt" })).not.toBeInTheDocument();
    await detailTab(user, "协作成员");
    expectField("当前责任人", "审查员甲");
    expectField("案件负责人", "管理员乙");

    await category(user, "审查任务", "我发起的");
    expect(screen.getByText(/你发起的任务/, { selector: 'p[role="status"]' })).toBeVisible();
    expect(rows.getByRole("button", { name: /我创建的复核/ })).toBeInTheDocument();
    expect(
      rows.queryByRole("button", { name: /核实付款依据|历史已办任务/ }),
    ).not.toBeInTheDocument();
    await category(user, "审查任务", "已完成");
    expect(rows.getByRole("button", { name: /历史已办任务/ })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "标记任务完成" })).not.toBeInTheDocument();
    await user.type(screen.getByRole("searchbox"), "does-not-exist");
    expect(rows.getByText("没有匹配的记录。")).toBeInTheDocument();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("creates a dated task and moves its persisted completion to the completed tab", async () => {
    const service = new WorkbenchService();
    service.snapshot.tasks = [];
    const creation = Promise.withResolvers<void>();
    service.taskCreationGate = creation.promise;
    const { user } = open("tasks", service);
    const rows = await list("审查任务");
    expect(rows.getByText("当前没有任务")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "分派任务" }));
    expect(screen.getByRole("button", { name: "保存任务" })).toBeDisabled();
    await chooseOption(
      user,
      screen.getByLabelText("关联案件"),
      /专线采购案件.*案件标识 case\/alpha/,
    );
    await chooseOption(user, screen.getByLabelText("责任人"), "审查员甲，reviewer");
    await user.type(screen.getByLabelText("任务名称"), "  核对新合同  ");
    fireEvent.change(screen.getByLabelText("截止日期"), {
      target: { value: "2026-10-28" },
    });
    await user.click(screen.getByRole("button", { name: "保存任务" }));
    try {
      expect(await screen.findByRole("button", { name: "正在保存" })).toBeDisabled();
      const form = screen.getByLabelText("任务名称").closest("form")!;
      await act(async () => {
        fireEvent.submit(form);
      });
      expect(
        service.requests.filter((item) => item.key === "POST /api/cases/case%2Falpha/tasks"),
      ).toHaveLength(1);
    } finally {
      creation.resolve();
    }

    expect(await rows.findByRole("button", { name: /核对新合同/ })).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByLabelText("任务名称")).not.toBeInTheDocument());
    await selectRecord(user, /核对新合同/);
    expectField("任务 ID", "task/server-created");
    expectField("截止时间", "2026-10-28T23:59:59+08:00");
    expectField("版本", "1");
    expect(
      service.requests.find((item) => item.key === "POST /api/cases/case%2Falpha/tasks")?.body,
    ).toEqual({
      title: "核对新合同",
      kind: "general",
      assignee_id: "reviewer-1",
      due_at: "2026-10-28T23:59:59+08:00",
      status: "open",
      priority: "medium",
      finding_id: null,
    });
    await user.click(details().getByRole("button", { name: "标记任务完成" }));
    await waitFor(() =>
      expect(rows.queryByRole("button", { name: /核对新合同/ })).not.toBeInTheDocument(),
    );
    await category(user, "审查任务", "已完成");
    expect(await rows.findByRole("button", { name: /核对新合同/ })).toBeInTheDocument();
    await selectRecord(user, /核对新合同/);
    expectDisplayField("状态", "已完成");
    expectField("版本", "2");
    expect(screen.queryByRole("button", { name: "标记任务完成" })).not.toBeInTheDocument();
    expect(
      service.requests.find(
        (item) => item.key === "PUT /api/cases/case%2Falpha/tasks/task%2Fserver-created",
      )?.body,
    ).toEqual({
      title: "核对新合同",
      kind: "general",
      assignee_id: "reviewer-1",
      due_at: "2026-10-28T23:59:59+08:00",
      status: "completed",
      priority: "medium",
      finding_id: null,
      expected_version: 1,
    });
  });

  it("retains task input after an authorization failure and accepts a task without a deadline", async () => {
    const service = new WorkbenchService();
    service.snapshot.tasks = [];
    service.snapshot.cases.find((item) => item.id === "case-empty")!.can_create_task = true;
    service.fail("POST /api/cases/case-empty/tasks", 403, "该案件不允许分派任务");
    const { user } = open("tasks", service);
    await list("审查任务");
    await user.click(screen.getByRole("button", { name: "分派任务" }));
    await chooseOption(user, screen.getByLabelText("关联案件"), /未启动案件.*案件标识 case-empty/);
    await chooseOption(user, screen.getByLabelText("责任人"), "审查员甲，reviewer");
    await user.type(screen.getByLabelText("任务名称"), "无截止日期的核对");
    await user.click(screen.getByRole("button", { name: "保存任务" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("该案件不允许分派任务");
    expect(screen.getByLabelText("任务名称")).toHaveValue("无截止日期的核对");
    expect(screen.getByLabelText("关联案件").parentElement).toHaveTextContent("未启动案件");
    expect(screen.getByRole("button", { name: "保存任务" })).toBeEnabled();
    await user.click(screen.getByRole("button", { name: "保存任务" }));
    await user.click(await screen.findByRole("button", { name: "查看：无截止日期的核对" }));
    expect(await details().findByRole("heading", { name: "无截止日期的核对" })).toBeInTheDocument();
    expectField("截止时间", "未报告");
    expect(details().getByRole("link", { name: "打开关联记录" })).toHaveAttribute(
      "href",
      "/cases/case-empty",
    );
    expect(
      service.requests
        .filter((item) => item.key === "POST /api/cases/case-empty/tasks")
        .map((item) => item.body),
    ).toEqual([
      {
        title: "无截止日期的核对",
        kind: "general",
        assignee_id: "reviewer-1",
        due_at: null,
        status: "open",
        priority: "medium",
        finding_id: null,
      },
      {
        title: "无截止日期的核对",
        kind: "general",
        assignee_id: "reviewer-1",
        due_at: null,
        status: "open",
        priority: "medium",
        finding_id: null,
      },
    ]);
  });

  it("submits the displayed task version and keeps the open task visible on a concurrent update", async () => {
    const service = new WorkbenchService();
    service.taskVersions.set("task/assigned", 8);
    const { user } = open("tasks", service);
    const rows = await list("审查任务");
    await openFirstRecord("审查任务");
    await rows.findByRole("row", { name: /核实付款依据/ });
    await user.click(details().getByRole("button", { name: "标记任务完成" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("该任务版本已更新，请刷新后重试");
    expectDisplayField("状态", "待处理");
    expectField("版本", "7");
    expect(rows.getByRole("button", { name: /核实付款依据/ })).toBeInTheDocument();
    expect(details().getByRole("button", { name: "标记任务完成" })).toBeEnabled();
    expect(
      service.requests.find(
        (item) => item.key === "PUT /api/cases/case%2Falpha/tasks/task%2Fassigned",
      )?.body,
    ).toEqual({
      title: "核实付款依据",
      kind: "decision",
      assignee_id: "reviewer-1",
      due_at: "2026-10-28T15:59:59Z",
      status: "completed",
      priority: "high",
      finding_id: "finding/payment",
      expected_version: 7,
    });
    await category(user, "审查任务", "已完成");
    expect(rows.queryByRole("button", { name: /核实付款依据/ })).not.toBeInTheDocument();
  });

  it("preserves raw identifiers and reports absent case material and ownership", async () => {
    const service = new WorkbenchService();
    service.snapshot.tasks = [
      task({
        case_id: "case-missing",
        assignee_id: "former-assignee",
        created_by: "reviewer-1",
      }),
    ];
    const { user } = open("tasks", service);
    await list("审查任务");
    await category(user, "审查任务", "我发起的");
    await openFirstRecord("审查任务");
    expectDisplayField("责任人", "姓名未提供");
    await expectTechnicalField(user, "责任人标识", "former-assignee");
    await expectTechnicalField(user, "案件标识", "case-missing");
    expect(details().getByRole("link", { name: "打开关联记录" })).toHaveAttribute(
      "href",
      "/cases/case-missing",
    );
    await detailTab(user, "处理记录");
    expect(details().getByText("没有获取到相关案件的业务审计记录。")).toBeInTheDocument();
    await detailTab(user, "关联材料");
    expect(details().getByText("没有获取到案件材料。")).toBeInTheDocument();
    expect(details().getAllByRole("link")).toHaveLength(1);
    await detailTab(user, "协作成员");
    expectDisplayField("当前责任人", "姓名未提供");
    await expectTechnicalField(user, "当前责任人标识", "former-assignee");
    expectField("案件负责人", "未报告");
  });

  it("keeps unknown material and activity codes searchable and available on demand", async () => {
    const service = new WorkbenchService();
    service.snapshot.documents = [
      document({
        filename: "ENT（测试）合同.pdf",
        role: "draft_contract（旧）",
        parse_status: "ready·",
      }),
    ];
    service.snapshot.audit[0]!.action = "case.relation.created·";
    const { user } = open("tasks", service);
    const rows = await list("审查任务");
    await openFirstRecord("审查任务");
    await detailTab(user, "关联材料");
    expectDisplayField("ENT（测试）合同.pdf", "材料角色待核对，解析状态未识别");
    await expectTechnicalField(user, "材料 1 角色编码", "draft_contract（旧）");
    await expectTechnicalField(user, "材料 1 解析状态编码", "ready·");
    await user.type(screen.getByRole("searchbox"), "ready·");
    await selectRecord(user, /核实付款依据/);
    expect(rows.getByRole("row", { name: /核实付款依据/ })).toHaveClass("module-row-selected");
    await user.clear(screen.getByRole("searchbox"));
    await selectRecord(user, /核实付款依据/);
    await detailTab(user, "处理记录");
    expect(details().getByText(/已记录一项操作，类型待核对/)).toBeVisible();
    await expectTechnicalField(user, "事件 1 操作编码", "case.relation.created·");
    expect(details().getByText(/创建付款核对任务/)).toBeVisible();
  });
});

describe("workbench knowledge", () => {
  it("keeps known and constructed unknown knowledge source categories neutral", async () => {
    const statusSpy = vi.spyOn(statusText, "StatusText");
    try {
      const { client, user } = open("knowledge");
      const rows = await list("知识库");
      await openFirstRecord("知识库");
      expect(await details().findByText(/SPECIAL-CLAUSE/)).toBeVisible();
      const query = client
        .getQueryCache()
        .findAll({ queryKey: queryKeys.workbenchPrefix })
        .find((entry) => entry.state.data !== undefined);
      const original = query && client.getQueryData<WorkbenchSnapshot>(query.queryKey);
      if (!query || !original) throw new Error("workbench fixture is missing");
      const first = original.knowledge[0]!;
      expect(
        within(rows.getByRole("row", { name: /外部参考资料/ })).getByText("参考资料", {
          exact: true,
        }),
      ).toBeVisible();
      expect(
        within(rows.getByRole("row", { name: /采购安全制度/ })).getByText("合成制度", {
          exact: true,
        }),
      ).toBeVisible();
      expect(rows.getByRole("columnheader", { name: "来源类型" })).toBeVisible();
      const lastTone = (label: string) =>
        statusSpy.mock.calls.filter((call) => call[0].children === label).at(-1)?.[0].tone;
      expect(lastTone("参考资料")).toBe("neutral");
      expect(lastTone("合成制度")).toBe("neutral");

      // Display-only constructions: the real workbench wire parser rejects
      // these values before a network response can enter this query cache.
      for (const [value, label] of [
        ["ready", "来源类型待核对"],
        ["closed", "来源类型待核对"],
        ["human_feedback", "人工反馈"],
      ] as const) {
        const constructed = {
          ...first,
          source_type: value,
        } as unknown as WorkbenchSnapshot["knowledge"][number];
        act(() => {
          client.setQueryData(query.queryKey, {
            ...original,
            knowledge: [constructed, ...original.knowledge.slice(1)],
          });
          client.setQueryData(["knowledge", constructed.id, constructed.version_id], constructed);
        });
        await waitFor(() => expectField("来源类型编码", value));
        const badge = await within(rows.getByRole("row", { name: /采购安全制度/ })).findByText(
          label,
          { exact: true },
        );
        expect(badge).toBeVisible();
        await expectTechnicalField(user, "来源类型编码", value);
        expect(lastTone(label)).toBe("neutral");
      }
    } finally {
      statusSpy.mockRestore();
    }
  });

  it("selects exact versions through deep links, history and refresh", async () => {
    const service = new WorkbenchService();
    addPolicyV1(service);
    const { user, router, unmount } = open("knowledge", service, `?keep=one&version=${policyV1}`);
    const rows = await list("知识库");
    const oldVersion = rows.getByRole("row", { name: /采购安全制度.*1\.0\.0/ });
    const newVersion = rows.getByRole("row", { name: /采购安全制度.*2\.0\.0/ });
    expect(oldVersion).toHaveClass("module-row-selected");
    expect(newVersion).not.toHaveClass("module-row-selected");
    expect(await details().findByText(/旧版本限定/)).toBeVisible();
    expectField("版本", "1.0.0");

    await user.click(within(newVersion).getByRole("button", { name: /采购安全制度/ }));
    expect(details().queryByText(/旧版本限定/)).not.toBeInTheDocument();
    expect(await details().findByText(/SPECIAL-CLAUSE/)).toBeVisible();
    expectField("版本", "2.0.0");
    expect(newVersion).toHaveClass("module-row-selected");
    expect(new URLSearchParams(router.state.location.search).get("version")).toBe(policyV2);
    expect(new URLSearchParams(router.state.location.search).get("keep")).toBe("one");
    await user.click(within(newVersion).getByRole("button", { name: /采购安全制度/ }));

    await act(async () => {
      await router.navigate(-1);
    });
    expect(await details().findByText(/旧版本限定/)).toBeInTheDocument();
    expect(oldVersion).toHaveClass("module-row-selected");
    await act(async () => {
      await router.navigate(1);
    });
    expect(await details().findByText(/SPECIAL-CLAUSE/)).toBeInTheDocument();
    expect(newVersion).toHaveClass("module-row-selected");

    const search = router.state.location.search;
    unmount();
    router.dispose();
    const reopened = open("knowledge", service, search);
    await list("知识库");
    expect(await details().findByText(/SPECIAL-CLAUSE/)).toBeInTheDocument();
    expectField("版本", "2.0.0");
    await selectRecord(reopened.user, /采购安全制度.*1\.0\.0/);
    expect(await details().findByText(/旧版本限定/)).toBeInTheDocument();
    expect(new URLSearchParams(reopened.router.state.location.search).get("version")).toBe(
      policyV1,
    );
    expect(service.requests.map((item) => item.key)).toEqual(
      expect.arrayContaining([
        `GET /api/knowledge/knowledge-policy/versions/${policyV1}`,
        `GET /api/knowledge/knowledge-policy/versions/${policyV2}`,
      ]),
    );
  });

  it("closes the previous detail before searching a different version and restores focus", async () => {
    const service = new WorkbenchService();
    addPolicyV1(service);
    const { user, router } = open("knowledge", service, `?keep=one&version=${policyV1}`);
    const rows = await list("知识库");
    expect(await details().findByText(/旧版本限定/)).toBeInTheDocument();
    const search = screen.getByRole("searchbox");
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    await waitFor(() => expect(search).toHaveFocus());
    expect(router.state.location.search).toBe("?keep=one");
    await user.type(search, "special-clause");
    expect(rows.queryByRole("row", { name: /采购安全制度.*1\.0\.0/ })).not.toBeInTheDocument();
    await selectRecord(user, /采购安全制度.*2\.0\.0/);
    expect(await details().findByText(/SPECIAL-CLAUSE/)).toBeInTheDocument();
    expect(new URLSearchParams(router.state.location.search).get("version")).toBe(policyV2);
    const trigger = rows.getByRole("button", { name: /采购安全制度.*2\.0\.0/ });
    await user.keyboard("{Escape}");
    await waitFor(() => expect(trigger).toHaveFocus());
  });

  it("does not substitute another version after the selected one leaves the refreshed snapshot", async () => {
    const service = new WorkbenchService();
    addPolicyV1(service);
    const { client, router } = open("knowledge", service, `?version=${policyV1}`);
    const rows = await list("知识库");
    expect(await details().findByText(/旧版本限定/)).toBeInTheDocument();
    service.snapshot.knowledge = service.snapshot.knowledge.filter(
      (entry) => entry.version_id !== policyV1,
    );
    await act(async () => {
      const actor = client.getQueryData<Actor>(queryKeys.session) ?? null;
      await client.refetchQueries({
        queryKey: workbenchSnapshotKey("week", actorReadContextKey(actor)),
      });
    });
    await waitFor(() => expect(screen.getByText("指定记录暂不可查看。")).toBeInTheDocument());
    expect(rows.getByRole("row", { name: /采购安全制度.*2\.0\.0/ })).toBeInTheDocument();
    expect(screen.queryByText(/SPECIAL-CLAUSE 必须留存|旧版本限定/)).not.toBeInTheDocument();
    expect(new URLSearchParams(router.state.location.search).get("version")).toBe(policyV1);
  });

  it.each(["unknown-version", ""])(
    "does not fall back when the requested version is absent (%s)",
    async (version) => {
      const service = new WorkbenchService();
      const { router } = open("knowledge", service, `?version=${version}`);
      const rows = await list("知识库");
      expect(rows.queryByText(/SPECIAL-CLAUSE|供应商应提供/)).not.toBeInTheDocument();
      expect(screen.getByText("指定记录暂不可查看。")).toBeInTheDocument();
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
      expect(new URLSearchParams(router.state.location.search).get("version")).toBe(version);
      expect(service.requests.some((item) => item.key.includes("/versions/"))).toBe(false);
    },
  );

  it("hides the previous body while the selected exact version is loading", async () => {
    const service = new WorkbenchService();
    addPolicyV1(service);
    const oldVersion = service.snapshot.knowledge.find((item) => item.version_id === policyV1);
    if (!oldVersion) throw new Error("old policy fixture is missing");
    const pending = Promise.withResolvers<Response>();
    service.pendingKnowledge.set(
      `GET /api/knowledge/knowledge-policy/versions/${policyV1}`,
      pending.promise,
    );
    const { user, router } = open("knowledge", service);
    const rows = await list("知识库");
    expect(router.state.location.search).toBe("");
    await openFirstRecord("知识库");
    expect(rows.getByRole("row", { name: /采购安全制度.*2\.0\.0/ })).toHaveClass(
      "module-row-selected",
    );
    expect(await details().findByText(/SPECIAL-CLAUSE/)).toBeInTheDocument();
    await selectRecord(user, /采购安全制度.*1\.0\.0/);
    expect(details().getByText("正在加载指定知识版本。")).toBeInTheDocument();
    expect(screen.queryByText(/SPECIAL-CLAUSE 必须留存|旧版本限定/)).not.toBeInTheDocument();
    await act(async () => {
      pending.resolve(json(oldVersion));
    });
    expect(await details().findByText(/旧版本限定/)).toBeInTheDocument();
  });

  it("keeps the selected version when an earlier request resolves late", async () => {
    const service = new WorkbenchService();
    addPolicyV1(service);
    const oldVersion = service.snapshot.knowledge.find((item) => item.version_id === policyV1);
    if (!oldVersion) throw new Error("old policy fixture is missing");
    const key = `GET /api/knowledge/knowledge-policy/versions/${policyV1}`;
    const pending = Promise.withResolvers<Response>();
    service.pendingKnowledge.set(key, pending.promise);
    const { user } = open("knowledge", service, `?version=${policyV1}`);
    await list("知识库");
    await waitFor(() => expect(service.requests.some((item) => item.key === key)).toBe(true));
    await selectRecord(user, /采购安全制度.*2\.0\.0/);
    expect(await details().findByText(/SPECIAL-CLAUSE/)).toBeInTheDocument();
    await act(async () => {
      pending.resolve(json(oldVersion));
    });
    expect(details().getByText(/SPECIAL-CLAUSE/)).toBeInTheDocument();
    expect(details().queryByText(/旧版本限定/)).not.toBeInTheDocument();
    expectField("版本", "2.0.0");
  });

  it.each([
    "wrong version",
    "wrong knowledge",
    "wrong version label",
    "missing response",
    "not found",
  ])("does not display a cached or unrelated body for %s", async (scenario) => {
    const service = new WorkbenchService();
    addPolicyV1(service);
    const oldVersion = service.snapshot.knowledge.find((item) => item.version_id === policyV1);
    if (!oldVersion) throw new Error("old policy fixture is missing");
    const key = `GET /api/knowledge/knowledge-policy/versions/${policyV1}`;
    if (scenario === "not found") service.fail(key, 404, "知识版本不存在");
    else if (scenario === "missing response") service.knowledgeResponses.set(key, null);
    else
      service.knowledgeResponses.set(key, {
        ...oldVersion,
        ...(scenario === "wrong version"
          ? { version_id: policyV2 }
          : scenario === "wrong knowledge"
            ? { id: "other-knowledge" }
            : { version: "2.0.0" }),
        body: "不应展示的错误版本正文",
      });
    const { user } = open("knowledge", service);
    await list("知识库");
    await openFirstRecord("知识库");
    expect(await details().findByText(/SPECIAL-CLAUSE/)).toBeInTheDocument();
    await selectRecord(user, /采购安全制度.*1\.0\.0/);
    expect(await details().findByRole("alert")).toHaveTextContent(
      scenario === "wrong version label" ? "知识版本详情与所选版本不一致" : "知识版本详情没有加载",
    );
    expect(details().queryByText(/SPECIAL-CLAUSE|旧版本限定|不应展示/)).not.toBeInTheDocument();
  });

  it("hides a previously cached exact body if its refresh fails", async () => {
    const service = new WorkbenchService();
    addPolicyV1(service);
    const { user } = open("knowledge", service);
    await list("知识库");
    await openFirstRecord("知识库");
    expect(await details().findByText(/SPECIAL-CLAUSE/)).toBeInTheDocument();
    await selectRecord(user, /采购安全制度.*1\.0\.0/);
    expect(await details().findByText(/旧版本限定/)).toBeInTheDocument();
    service.fail(`GET /api/knowledge/knowledge-policy/versions/${policyV2}`, 404, "知识版本不存在");
    await selectRecord(user, /采购安全制度.*2\.0\.0/);
    expect(await details().findByRole("alert")).toHaveTextContent("知识版本不存在");
    expect(screen.queryByText(/SPECIAL-CLAUSE 必须留存|旧版本限定/)).not.toBeInTheDocument();
  });

  it("searches saved body text only after a retrieval query and preserves source and version details", async () => {
    const { user } = open("knowledge");
    const rows = await list("知识库");
    await openFirstRecord("知识库");
    await waitFor(() => expectField("维护人", "审查员甲"));
    expectField("生效时间", "未报告");
    expect(details().getByText(/SPECIAL-CLAUSE 必须留存/)).toBeVisible();
    await category(user, "知识库", "知识条目");
    await openFirstRecord("知识库");
    await detailTab(user, "条目与引用");
    await expectTechnicalField(user, "条目 ID", "knowledge-policy");
    expectField("版本", "2.0.0");
    await category(user, "知识库", "检索测试");
    expect(rows.getByText("输入关键词检索制度标题与正文。")).toBeInTheDocument();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    await user.type(screen.getByRole("searchbox"), "  special-clause  ");
    expect(rows.getByRole("button", { name: /采购安全制度/ })).toBeInTheDocument();
    expect(rows.queryByRole("button", { name: /外部参考资料/ })).not.toBeInTheDocument();
    await openFirstRecord("知识库");
    await detailTab(user, "适用范围");
    await waitFor(() => expectField("来源类型", "合成制度"));
    expect(details().getByText("没有获取到其他适用范围信息。")).toBeInTheDocument();
    await user.clear(screen.getByRole("searchbox"));
    await category(user, "知识库", "文档库");
    await selectRecord(user, /外部参考资料/);
    await detailTab(user, "文档内容");
    await waitFor(() => expectDisplayField("维护人", "姓名未提供"));
    await expectTechnicalField(user, "维护人标识", "former-member");
    expectField("生效时间", at);
    await detailTab(user, "版本记录");
    expectField("当前版本", "2026-10");
    expectDisplayField("创建者", "姓名未提供");
    await expectTechnicalField(user, "创建者标识", "former-member");
    expect(details().queryByRole("link")).not.toBeInTheDocument();
  });

  it("persists a trimmed reference entry with its stable ID and local effective time", async () => {
    const { user, service } = open("knowledge");
    await list("知识库");
    await user.click(screen.getByRole("button", { name: "新增知识" }));
    expect(screen.getByRole("button", { name: "保存知识条目" })).toBeDisabled();
    await user.type(screen.getByLabelText("稳定 ID（可选）"), "  knowledge/reference-3  ");
    await user.type(screen.getByLabelText("标题", { exact: true }), "  新签约依据  ");
    await user.clear(screen.getByLabelText("版本", { exact: true }));
    await user.type(screen.getByLabelText("版本", { exact: true }), "  3.1.0  ");
    await chooseOption(user, screen.getByLabelText("来源类型"), "参考资料");
    fireEvent.change(screen.getByLabelText("生效时间"), {
      target: { value: "2026-10-22T09:30" },
    });
    await user.type(screen.getByLabelText("全文"), "  合同签约前应取得审查意见。  ");
    await user.click(screen.getByRole("button", { name: "保存知识条目" }));
    await waitFor(() => expect(screen.queryByLabelText("全文")).not.toBeInTheDocument());
    await selectRecord(user, /新签约依据/);
    await waitFor(() =>
      expect(details().getByText("知识条目标识", { selector: "dt" })).toBeInTheDocument(),
    );
    await expectTechnicalField(user, "知识条目标识", "knowledge/reference-3");
    expectField("版本", "3.1.0");
    expectField("来源", "参考资料");
    expect(details().getByText("合同签约前应取得审查意见。")).toBeInTheDocument();
    expectField("生效时间", new Date(2026, 9, 22, 9, 30).toISOString());
    expect(service.requests.find((item) => item.key === "POST /api/knowledge")?.body).toEqual({
      id: "knowledge/reference-3",
      title: "新签约依据",
      version: "3.1.0",
      body: "合同签约前应取得审查意见。",
      source_type: "reference",
      effective_at: new Date(2026, 9, 22, 9, 30).toISOString(),
    });
  });

  it("rejects whitespace-only content, retains duplicate-ID errors and saves with generated identity", async () => {
    const { user, service } = open("knowledge");
    const rows = await list("知识库");
    await user.click(screen.getByRole("button", { name: "新增知识" }));
    await user.type(screen.getByLabelText("标题", { exact: true }), "   ");
    await user.type(screen.getByLabelText("全文"), "   ");
    expect(screen.getByRole("button", { name: "保存知识条目" })).toBeDisabled();
    expect(service.requests.filter((item) => item.key === "POST /api/knowledge")).toHaveLength(0);
    await user.type(screen.getByLabelText("标题", { exact: true }), "新增合成制度");
    await user.type(screen.getByLabelText("全文"), "保存真实制度正文");
    await user.type(screen.getByLabelText("稳定 ID（可选）"), "knowledge-policy");
    await user.clear(screen.getByLabelText("版本", { exact: true }));
    await user.type(screen.getByLabelText("版本", { exact: true }), "   ");
    await user.click(screen.getByRole("button", { name: "保存知识条目" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("标题、版本与全文不能为空");
    expect(screen.getByLabelText("全文")).toHaveValue("   保存真实制度正文");
    await user.clear(screen.getByLabelText("版本", { exact: true }));
    await user.type(screen.getByLabelText("版本", { exact: true }), "2.0.0");
    await user.click(screen.getByRole("button", { name: "保存知识条目" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("知识条目 ID 已存在");
    expect(screen.getByLabelText("稳定 ID（可选）")).toHaveValue("knowledge-policy");
    await user.clear(screen.getByLabelText("稳定 ID（可选）"));
    await user.clear(screen.getByLabelText("版本", { exact: true }));
    await user.type(screen.getByLabelText("版本", { exact: true }), "1.0.0");
    await user.click(screen.getByRole("button", { name: "保存知识条目" }));
    await waitFor(() => expect(screen.queryByLabelText("全文")).not.toBeInTheDocument());
    await selectRecord(user, /新增合成制度/);
    await waitFor(() =>
      expect(details().getByText("知识条目标识", { selector: "dt" })).toBeInTheDocument(),
    );
    await expectTechnicalField(user, "知识条目标识", "knowledge-server-generated");
    expectField("来源", "合成制度");
    expectField("生效时间", "未报告");
    expect(
      service.requests.filter((item) => item.key === "POST /api/knowledge").at(-1)?.body,
    ).toEqual({
      title: "新增合成制度",
      version: "1.0.0",
      body: "保存真实制度正文",
      source_type: "synthetic_policy",
      effective_at: null,
    });
    await user.click(screen.getByRole("button", { name: "新增知识" }));
    await user.type(screen.getByLabelText("标题", { exact: true }), "未保存的草稿");
    await user.click(screen.getByRole("button", { name: "取消" }));
    expect(screen.queryByLabelText("全文")).not.toBeInTheDocument();
    expect(rows.queryByRole("button", { name: /未保存的草稿/ })).not.toBeInTheDocument();
    expect(service.requests.filter((item) => item.key === "POST /api/knowledge")).toHaveLength(3);
  });
});

describe("workbench remediation and frozen artifacts", () => {
  it("routes remediation status groups to their real materials, original run and verification run", async () => {
    const { user } = open("remediation");
    const rows = await list("整改");
    await openFirstRecord("整改");
    expect(rows.getByRole("button", { name: /补充付款材料/ })).toBeInTheDocument();
    expect(rows.getByRole("button", { name: /重新整改付款条款/ })).toBeInTheDocument();
    expect(
      rows.queryByRole("button", { name: /等待复核签章|已关闭签章整改/ }),
    ).not.toBeInTheDocument();
    expectField("责任人", "管理员乙");
    expectField("最近理由", "缺少签章");
    expectField("版本", "4");
    const remediationSummary = details().getByLabelText("所选整改摘要");
    expect(within(remediationSummary).getByText("管理员乙")).toBeInTheDocument();
    expect(within(remediationSummary).getByText("专线采购案件")).toBeInTheDocument();
    expect(details().getByRole("link", { name: "进入案件整改与复核" })).toHaveAttribute(
      "href",
      "/cases/case%2Falpha?work_kind=remediation&work_item=remediation%2Fopen#case-remediation",
    );
    await detailTab(user, "材料与版本");
    expectDisplayField("采购原件.pdf", "拟签合同，已解析");
    await expectTechnicalField(user, "材料 1 解析状态编码", "ready");
    await expectTechnicalField(user, "材料 1 摘要", "original-sha256");
    expect(details().getByRole("link", { name: "读取 采购原件.pdf" })).toHaveAttribute(
      "href",
      "/api/cases/case%2Falpha/documents/document%2Fsource/original",
    );
    expect(details().queryByRole("link", { name: "读取 来源不一致.txt" })).not.toBeInTheDocument();
    expect(details().queryByText(/not-in-authorized-snapshot/)).not.toBeInTheDocument();
    await detailTab(user, "复核记录");
    expectField("复核运行", "未报告");
    expect(details().getByRole("link", { name: "打开原始审查" })).toHaveAttribute(
      "href",
      "/cases/case%2Falpha/reviews/run%2Foriginal",
    );
    expect(details().queryByRole("link", { name: "打开复核审查" })).not.toBeInTheDocument();
    await category(user, "整改", "待复核");
    expect(within(rows.getByRole("table")).getAllByRole("button")).toHaveLength(1);
    expect(rows.getByRole("button", { name: /等待复核签章/ })).toBeInTheDocument();
    await openFirstRecord("整改");
    await detailTab(user, "复核记录");
    expectField("复核尝试", "attempt/verification");
    expectField("原始尝试", "attempt/original");
    expect(details().getByRole("link", { name: "打开复核审查" })).toHaveAttribute(
      "href",
      "/cases/case%2Falpha/reviews/run%2Fverification",
    );
    await detailTab(user, "操作历史");
    expect(details().getByText(/提交签章材料/)).toBeInTheDocument();
    await expectTechnicalField(user, "事件 2 操作编码", "remediation.submitted");
    await category(user, "整改", "已关闭");
    expect(within(rows.getByRole("table")).getAllByRole("button")).toHaveLength(1);
    expect(rows.getByRole("button", { name: /已关闭签章整改/ })).toBeInTheDocument();
  });

  it("keeps missing remediation materials, member identities and audit history explicit", async () => {
    const service = new WorkbenchService();
    service.snapshot.remediations = [
      remediation({
        case_id: "case-empty",
        document_ids: [],
        assignee_id: "former-assignee",
        reason: "",
        due_at: "",
      }),
    ];
    const { user } = open("remediation", service);
    await list("整改");
    await openFirstRecord("整改");
    expectDisplayField("责任人", "姓名未提供");
    await expectTechnicalField(user, "责任人标识", "former-assignee");
    await expectTechnicalField(user, "案件标识", "case-empty");
    expectField("截止时间", "未报告");
    expectField("最近理由", "未报告");
    await detailTab(user, "材料与版本");
    expect(details().getByText("暂无关联材料。")).toBeInTheDocument();
    await detailTab(user, "操作历史");
    expect(details().getByText("没有获取到相关案件的审计历史。")).toBeInTheDocument();
  });

  it("shows collapsible statistics above the reports list", async () => {
    const service = new WorkbenchService();
    service.snapshot.dashboard.progress = [
      { status: "active", count: 2 },
      { status: "unrecognized", count: 1 },
    ];
    service.snapshot.dashboard.risks = [
      { severity: "high", count: 1 },
      { severity: "unrated", count: 2 },
    ];
    const { user } = open("reports", service);
    await list("报告");
    const toggle = screen.getByRole("button", { name: "审查统计与业务记录" });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    await user.click(toggle);
    expect(screen.getByRole("heading", { name: "审查发现分布" })).toBeVisible();
    expect(screen.getByRole("heading", { name: "最近业务动态" })).toBeVisible();
    expect(screen.getByLabelText("统计周期")).toBeVisible();
    expect(screen.getByText("状态未识别")).toBeVisible();
    expect(screen.getByText("等级待核对")).toBeVisible();
    await user.click(screen.getByText("今天", { selector: ".ant-segmented-item-label" }));
    await waitFor(() =>
      expect(
        service.requests.some((request) => request.key.includes("GET /api/workbench?period=day")),
      ).toBe(true),
    );
    expect(await screen.findByRole("table")).toBeVisible();
    expect(globalThis.document.querySelector("meter")).toBeNull();
    const currentToggle = screen.getByRole("button", { name: "审查统计与业务记录" });
    expect(currentToggle).toHaveAttribute("aria-expanded", "true");
    await user.click(currentToggle);
    expect(currentToggle).toHaveAttribute("aria-expanded", "false");
  });

  it("shows frozen report versions without exposing raw IDs or digests in the business view", async () => {
    const { service, user } = open("reports");
    const reportRequest = "GET /api/cases/case%2Falpha/reports/report%2Ffrozen-2?format=html";
    service.fail(reportRequest, 503, "报告暂时不可用");
    const rows = await list("报告");
    await openFirstRecord("报告");
    expect(within(rows.getByRole("table")).getAllByRole("button")).toHaveLength(3);
    expect(within(rows.getByRole("table")).getAllByText("已生成")).toHaveLength(3);
    expect(details().queryByText("报告 ID")).not.toBeInTheDocument();
    expect(details().queryByText("report/frozen-2")).not.toBeInTheDocument();
    expect(details().getByRole("heading", { name: "专线采购案件，审查报告 v2" })).toBeVisible();
    expectField("案件", "专线采购案件");
    expectField("报告版本", "2");
    expect(await details().findByRole("alert")).toHaveTextContent("报告正文请求失败（HTTP 503）");
    expect(details().queryByTitle("报告正文预览")).not.toBeInTheDocument();
    expect(service.requests.filter((request) => request.key === reportRequest)).toHaveLength(1);
    await user.click(details().getByRole("button", { name: "重试" }));
    const reportFrame = await details().findByTitle("报告正文预览");
    expect(reportFrame).toHaveAttribute("sandbox", "");
    expect(service.requests.filter((request) => request.key === reportRequest)).toHaveLength(2);
    await waitFor(() => expect(reportFrame.getAttribute("srcdoc")).toContain("冻结审查报告"));
    const frozen = details().getByRole("link", { name: "打开报告" });
    expect(frozen).toHaveAttribute(
      "href",
      "/api/cases/case%2Falpha/reports/report%2Ffrozen-2?format=html",
    );
    expect(frozen).toHaveAttribute("target", "_blank");
    expect(frozen).toHaveAttribute("rel", "noreferrer");
    expect(details().getByRole("link", { name: "查看 JSON 报告" })).toHaveAttribute(
      "href",
      "/api/cases/case%2Falpha/reports/report%2Ffrozen-2?format=json",
    );
    await detailTab(user, "发现与决定");
    expect(details().getByText(/报告正文中的发现和审查判断/)).toBeInTheDocument();
    expect(details().queryByText("run/report-2")).not.toBeInTheDocument();
    expect(details().queryByText("attempt/report-2")).not.toBeInTheDocument();
    await detailTab(user, "版本与来源");
    expectField("报告版本", "2");
    expectField("报告状态", "已生成");
    for (const label of ["输入摘要", "输出摘要", "决定快照摘要", "报告摘要"]) {
      expect(details().queryByText(label)).not.toBeInTheDocument();
    }
    for (const digest of [
      "input-v2-sha256",
      "output-v2-sha256",
      "decision-v2-sha256",
      "report-v2-sha256",
    ]) {
      expect(details().queryByText(digest)).not.toBeInTheDocument();
    }
    await user.click(details().getByRole("button", { name: "查看审查报告 v1" }));
    expectField("报告版本", "1");
    expect(details().queryByText("report-v1-sha256")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "审查统计与业务记录", hidden: true }));
    await user.click(screen.getByRole("button", { name: "审查统计与业务记录", hidden: true }));
    await selectRecord(user, /独立单版案件/);
    await detailTab(user, "导出记录");
    expect(details().queryByText("run-single")).not.toBeInTheDocument();
    expect(details().queryByText("attempt-single")).not.toBeInTheDocument();
    expect(details().getByRole("link", { name: "查看 HTML 报告" })).toHaveAttribute(
      "href",
      "/api/cases/case-empty/reports/report-single?format=html",
    );
  });

  it("cancels a report request when the selected frozen version changes", async () => {
    const service = new WorkbenchService();
    const reportPath = "/api/cases/case%2Falpha/reports/report%2Ffrozen-2?format=html";
    const oldReport = Promise.withResolvers<Response>();
    service.pendingPreviews.set(`GET ${reportPath}`, oldReport.promise);
    const { user } = open("reports", service);
    await openFirstRecord("报告");
    expect(await details().findByText("正在加载报告正文…")).toBeVisible();
    const init = vi.mocked(fetch).mock.calls.find(([input]) => input === reportPath)?.[1];
    expect(new Headers(init?.headers).get("Accept")).toBe("text/html");

    await selectRecord(user, /专线采购案件，审查报告 v1/);
    expect((await details().findByTitle("报告正文预览")).getAttribute("srcdoc")).toContain(
      "冻结审查报告",
    );
    expect(init?.signal?.aborted).toBe(true);

    await act(async () => oldReport.resolve(new Response("<p>上一个版本的正文</p>")));
    expect(details().getByTitle("报告正文预览").getAttribute("srcdoc")).not.toContain(
      "上一个版本的正文",
    );
  });

  it("clears the old preview selection when only the session membership changes", async () => {
    const { client, router, service } = open("reports");
    await openFirstRecord("报告");
    expect(await details().findByTitle("报告正文预览")).toBeVisible();

    service.sessionGate = Promise.withResolvers<void>();
    const revalidation = client.invalidateQueries({ queryKey: queryKeys.session, exact: true });
    expect(await screen.findByRole("heading", { name: "正在加载报告" })).toBeInTheDocument();
    expect(screen.queryByTitle("报告正文预览")).not.toBeInTheDocument();
    service.membershipId = "different-membership";
    service.sessionGate.resolve();
    service.sessionGate = null;
    await revalidation;

    await waitFor(() => expect(router.state.location.search).toBe(""));
    await list("报告");
    expect(screen.queryByTitle("报告正文预览")).not.toBeInTheDocument();
    expect(
      service.requests.filter(
        ({ key }) => key === "GET /api/workbench?period=week&task_capabilities=1",
      ),
    ).toHaveLength(2);
    expect(service.requests.filter(({ key }) => key.includes("?format=html"))).toHaveLength(1);
  });

  it("links evidence originals, parser identity and citations to actual document and run IDs", async () => {
    vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:evidence");
    const revoke = vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => undefined);
    const { user } = open("evidence");
    const rows = await list("证据中心");
    await openFirstRecord("证据中心");
    expect(rows.getByRole("columnheader", { name: "状态" })).toBeVisible();
    expectField("文件名", "采购原件.pdf");
    const evidenceFrame = await details().findByTitle("采购原件.pdf原件预览");
    expect(evidenceFrame).toHaveAttribute("src", "blob:evidence");
    expect(evidenceFrame).toHaveAttribute("sandbox", "");
    expectDisplayField("已记录文件类型", "PDF 文档");
    await expectTechnicalField(user, "文件类型标识", "application/pdf");
    expectField("字节数", "2048");
    expect(details().getByRole("link", { name: "读取材料原件" })).toHaveAttribute(
      "href",
      "/api/cases/case%2Falpha/documents/document%2Fsource/original",
    );
    expect(details().getByRole("link", { name: "读取原件" })).toHaveAttribute("target", "_blank");
    await category(user, "证据中心", "引用片段");
    expect(revoke).toHaveBeenCalledExactlyOnceWith("blob:evidence");
    expect(
      screen.getByText(/具体的审查和执行记录/, { selector: 'p[role="status"]' }),
    ).toBeVisible();
    await openFirstRecord("证据中心");
    await detailTab(user, "引用片段");
    await expectTechnicalField(user, "解析产物", "parsed/source");
    expect(details().getByRole("link", { name: "查看审查引用" })).toHaveAttribute(
      "href",
      "/cases/case%2Falpha/reviews/run%2Fcurrent",
    );
    await detailTab(user, "来源与身份");
    expectField("材料 ID", "document/source");
    expectField("原件摘要", "original-sha256");
    expectDisplayField("角色", "拟签合同");
    await expectTechnicalField(user, "解析器标识", "pdf-parser");
    await expectTechnicalField(user, "解析版本", "3.2.1");
    await detailTab(user, "使用记录");
    expectField("最新运行", "run/current");
    expectDisplayField("最新状态", "执行完成");
    await expectTechnicalField(user, "最新状态编码", "completed");
    expect(details().getByRole("link", { name: "打开最近审查" })).toHaveAttribute(
      "href",
      "/cases/case%2Falpha/reviews/run%2Fcurrent",
    );
  });

  it("shows unknown material and run states without treating mixed codes as names", async () => {
    const service = new WorkbenchService();
    service.snapshot.documents = [
      document({
        filename: "ENT（测试）股份有限公司.pdf",
        media_type: "application/pdf（旧）",
        role: "attachment（旧）",
        parse_status: "ready（旧）",
      }),
      document({ id: "document/no-type", filename: "无类型原件.txt", media_type: "" }),
      document({
        id: "document/word",
        filename: "Word资料.txt",
        media_type: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
      }),
    ];
    service.snapshot.cases[0]!.latest_run!.state = "completed·";
    const { user } = open("evidence", service);
    const rows = await list("证据中心");
    await openFirstRecord("证据中心");
    expectDisplayField("文件名", "ENT（测试）股份有限公司.pdf");
    expectDisplayField("已记录文件类型", "文件类型待核对");
    await expectTechnicalField(user, "文件类型标识", "application/pdf（旧）");
    expectDisplayField("解析状态", "解析状态未识别");
    await expectTechnicalField(user, "解析状态编码", "ready（旧）");
    await detailTab(user, "来源与身份");
    expectDisplayField("角色", "材料角色待核对");
    await expectTechnicalField(user, "角色编码", "attachment（旧）");
    await detailTab(user, "使用记录");
    expectDisplayField("最新状态", "状态未识别");
    await expectTechnicalField(user, "最新状态编码", "completed·");
    await user.type(screen.getByRole("searchbox"), "attachment（旧）");
    await selectRecord(user, /ENT（测试）股份有限公司.pdf/);
    expect(rows.getByRole("row", { name: /ENT（测试）股份有限公司.pdf/ })).toHaveClass(
      "module-row-selected",
    );
    await user.clear(screen.getByRole("searchbox"));
    await selectRecord(user, /无类型原件.txt/);
    await detailTab(user, "原文预览");
    expectDisplayField("已记录文件类型", "文件类型未提供");
    expectField("文件类型标识", "未报告");
    await selectRecord(user, /Word资料.txt/);
    expectDisplayField("已记录文件类型", "Word 文档");
    await expectTechnicalField(
      user,
      "文件类型标识",
      "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
    );
  });

  it("distinguishes matching, mismatched and unavailable persisted evidence integrity", async () => {
    const { user } = open("evidence");
    const rows = await list("证据中心");
    await category(user, "证据中心", "完整性校验");
    await openFirstRecord("证据中心");
    expect(screen.queryByRole("tablist", { name: "记录详情分类" })).not.toBeInTheDocument();
    expectField("校验结果", "原件摘要与解析来源一致");
    expectField("解析产物 ID", "parsed/source");
    expectField("归一化内容摘要", "normalized-sha256");
    await selectRecord(user, /来源不一致.txt/);
    expectField("校验结果", "原件摘要与解析来源不一致");
    expectField("原件摘要", "replaced-original-sha256");
    expectField("解析来源原件摘要", "original-sha256");
    await selectRecord(user, /尚未解析.txt/);
    expectField("校验结果", "尚未生成解析结果");
    expectField("解析产物 ID", "未报告");
    expectField("归一化内容摘要", "未报告");
    await category(user, "证据中心", "证据材料");
    await selectRecord(user, /尚未解析.txt/);
    expectField("字节数", "0");
    await detailTab(user, "引用片段");
    expectField("解析产物", "未报告");
    expect(details().queryByRole("link", { name: "查看审查引用" })).not.toBeInTheDocument();
    expect(details().getByRole("link", { name: "读取原件" })).toHaveAttribute(
      "href",
      "/api/cases/case-empty/documents/document-unparsed/original",
    );
    await detailTab(user, "来源与身份");
    expectField("解析器标识", "未报告");
    expectField("解析版本", "未报告");
    await detailTab(user, "使用记录");
    expect(details().getByText("此案件暂无审查记录。")).toBeInTheDocument();
    expect(details().queryByRole("link", { name: "打开最近审查" })).not.toBeInTheDocument();
    await user.type(screen.getByRole("searchbox"), "未报告");
    expect(rows.getByRole("button", { name: "查看：尚未解析.txt" })).toBeVisible();
  });
});

describe("workbench execution and platform projections", () => {
  it("renders reported run usage and preserves missing usage instead of inventing zeroes", async () => {
    const { user } = open("executions");
    const rows = await list("执行轨迹");
    await openFirstRecord("执行轨迹");
    expect(details().getByText("记录标识")).toBeInTheDocument();
    expect(details().getByText("run/current")).toBeInTheDocument();
    expect(details().queryByText("运行 ID")).not.toBeInTheDocument();
    expect(details().queryByText("尝试 ID")).not.toBeInTheDocument();
    expectField("开始时间", at);
    expect(details().getByRole("link", { name: "打开完整执行工作区" })).toHaveAttribute(
      "href",
      "/cases/case%2Falpha/reviews/run%2Fcurrent",
    );
    expect(screen.getByRole("heading", { name: "运行记录" })).toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: "模型调用" })).not.toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: "规则执行" })).not.toBeInTheDocument();
    await detailTab(user, "调用时间轴");
    expectField("实际调用数", "7");
    expectField("用量未知调用数", "2");
    expectDisplayField("已记录来源", "2 项");
    await expectTechnicalField(user, "来源 1 标识", "provider");
    await expectTechnicalField(user, "来源 2 标识", "gateway");
    expect(details().getByRole("link", { name: "查看执行事件" })).toHaveAttribute(
      "href",
      "/cases/case%2Falpha/reviews/run%2Fcurrent",
    );
    await detailTab(user, "输入与输出");
    expectField("输入 tokens", "120");
    expectField("输出 tokens", "30");
    expectField("总 tokens", "150");
    expectField("成本", "未报告");
    await user.type(screen.getByRole("searchbox"), " FAILED ");
    expect(within(rows.getByRole("table")).getAllByRole("button")).toHaveLength(1);
    await openFirstRecord("执行轨迹");
    await detailTab(user, "输入与输出");
    expectField("输入 tokens", "未报告");
    expectField("输出 tokens", "未报告");
    expectField("总 tokens", "未报告");
    await detailTab(user, "调用时间轴");
    expectField("实际调用数", "未报告");
    expectField("用量未知调用数", "未报告");
    expectField("已记录来源", "未报告");
    await detailTab(user, "运行概览");
    expectField("开始时间", "未报告");
    expectField("结束时间", "未报告");
    await detailTab(user, "执行日志");
    expectDisplayField("状态", "失败");
    await expectTechnicalField(user, "状态编码", "failed");
    expect(details().getByRole("link", { name: "查看运行记录" })).toHaveAttribute(
      "href",
      "/cases/case-empty/reviews/run-no-usage",
    );
  });

  it("shows the read-only Qichacha MCP catalog and skill counts on the tools page", async () => {
    open("tools");
    const panel = await screen.findByRole("region", { name: "企查查 MCP 集成目录" });
    expect(panel).toHaveTextContent("已识别 9 个 MCP Server、170 个 Skill");
    expect(within(panel).getByRole("article", { name: "企业数据 MCP Server" })).toHaveTextContent(
      "16 Skills",
    );
    expect(within(panel).getByRole("article", { name: "风险大脑 MCP Server" })).toHaveTextContent(
      "38 Skills",
    );
    expect(within(panel).getByRole("article", { name: "历史存档 MCP Server" })).toHaveTextContent(
      "未授权",
    );
    expect(
      within(panel).getByText("get_actual_controller", { selector: "span" }),
    ).toBeInTheDocument();
  });

  it("keeps registered tool capabilities, call counts and unreported status distinct from private payloads", async () => {
    const { user } = open("tools");
    await list("工具网关");
    await openFirstRecord("工具网关");
    await expectTechnicalField(user, "工具 ID", "tool/read-only");
    expectDisplayField("名称", "授权证据检索");
    expectDisplayField("最近状态", "调用完成");
    await expectTechnicalField(user, "最近状态编码", "completed");
    await detailTab(user, "输入与输出");
    expectDisplayField("能力", "2 项");
    await expectTechnicalField(user, "能力 1 标识", "search");
    await expectTechnicalField(user, "能力 2 标识", "read");
    expect(details().getByText("暂无单次调用的输入和输出正文。")).toBeInTheDocument();
    await category(user, "工具网关", "权限策略");
    await openFirstRecord("工具网关");
    await detailTab(user, "权限与预算");
    expectDisplayField("登记能力", "2 项");
    expect(details().getByText("公开的工具信息不包含权限与预算。")).toBeInTheDocument();
    await category(user, "工具网关", "调用记录");
    await openFirstRecord("工具网关");
    await detailTab(user, "调用记录");
    expectField("已统计调用", "19");
    await selectRecord(user, /尚未使用工具/);
    await detailTab(user, "调用记录");
    expectField("已统计调用", "0");
    expectDisplayField("最近状态", "状态未报告");
    await detailTab(user, "输入与输出");
    expectDisplayField("能力", "0 项");
    await detailTab(user, "权限与预算");
    expectDisplayField("登记能力", "0 项");
    await detailTab(user, "工具信息");
    await expectTechnicalField(user, "工具 ID", "tool/no-data");
    expect(details().queryByRole("link")).not.toBeInTheDocument();
  });

  it("keeps unknown run state and source identities in technical details", async () => {
    const service = new WorkbenchService();
    service.snapshot.runs[0]!.state = "ready";
    service.snapshot.runs[0]!.usage!.sources = ["provider（旧）", "外部来源"];
    const { user } = open("executions", service);
    const rows = await list("执行轨迹");
    await openFirstRecord("执行轨迹");
    expectDisplayField("运行状态", "状态未识别");
    await expectTechnicalField(user, "运行状态编码", "ready");
    await detailTab(user, "调用时间轴");
    expectDisplayField("已记录来源", "2 项");
    await expectTechnicalField(user, "来源 1 标识", "provider（旧）");
    await expectTechnicalField(user, "来源 2 标识", "外部来源");
    await user.type(screen.getByRole("searchbox"), "provider（旧）");
    await selectRecord(user, /专线采购案件/);
    expect(rows.getByRole("row", { name: /专线采购案件/ })).toHaveClass("module-row-selected");
  });

  it("distinguishes the known capability-only projection from supplied tool names", async () => {
    const service = new WorkbenchService();
    service.snapshot.tools = [
      {
        id: "capability.unknown",
        name: "capability.unknown",
        description: "持久工具调用账本中的实际能力",
        capabilities: ["capability.unknown"],
        calls: 2,
        last_status: "ready",
      },
      {
        id: "same-name",
        name: "same-name",
        description: "登记的原始工具说明",
        capabilities: ["same-name"],
        calls: 1,
        last_status: "reserved",
      },
      {
        id: "other-tool",
        name: "ENT（测试）股份有限公司",
        description: "业务工具原文",
        capabilities: [],
        calls: 0,
        last_status: null,
      },
    ];
    const { user } = open("tools", service);
    const rows = await list("工具网关");
    await openFirstRecord("工具网关");
    expect(rows.getByRole("button", { name: "查看：工具名称未提供" })).toBeVisible();
    expect(rows.getByRole("button", { name: "查看：same-name" })).toBeVisible();
    expect(rows.getByRole("button", { name: "查看：ENT（测试）股份有限公司" })).toBeVisible();
    expectDisplayField("名称", "工具名称未提供");
    expectDisplayField("说明", "持久工具调用账本中的实际能力");
    expectDisplayField("最近状态", "状态待核对");
    await expectTechnicalField(user, "工具 ID", "capability.unknown");
    await expectTechnicalField(user, "来源名称原值", "capability.unknown");
    await expectTechnicalField(user, "最近状态编码", "ready");
    await detailTab(user, "输入与输出");
    expectDisplayField("能力", "1 项");
    await expectTechnicalField(user, "能力 1 标识", "capability.unknown");
    await user.type(screen.getByRole("searchbox"), "capability.unknown");
    await selectRecord(user, /工具名称未提供/);
    expect(rows.getByRole("row", { name: /工具名称未提供/ })).toHaveClass("module-row-selected");
  });
});

describe("workbench public directory, templates and audit", () => {
  it("shows public member identity without inferring case ACL and sorts only that actor audit events", async () => {
    const { user } = open("organization");
    const rows = await list("组织与权限");
    await openFirstRecord("组织与权限");
    await expectTechnicalField(user, "身份 ID", "reviewer-1");
    await expectTechnicalField(user, "租户 ID", "tenant-public");
    await expectTechnicalField(user, "组织 ID", "org-alpha");
    await category(user, "组织与权限", "角色权限");
    expect(screen.getByText(/成员的角色和组织/, { selector: 'p[role="status"]' })).toBeVisible();
    await openFirstRecord("组织与权限");
    await detailTab(user, "角色与权限");
    expectDisplayField("角色", "审查员");
    expectDisplayField("组织", "组织名称未提供");
    await expectTechnicalField(user, "角色编码", "reviewer");
    await expectTechnicalField(user, "组织 ID", "org-alpha");
    await detailTab(user, "案件授权");
    expect(details().getByText(/成员信息不含每个案件的授权明细/)).toBeInTheDocument();
    expect(details().queryByText("专线采购案件")).not.toBeInTheDocument();
    await detailTab(user, "活动记录");
    await expectTechnicalField(user, "事件 1 操作编码", "knowledge.created");
    expect(
      details()
        .getAllByText(/维护安全制度|创建付款核对任务/)
        .map((item) => item.textContent),
    ).toEqual(["平台级事件，维护安全制度", "专线采购案件，创建付款核对任务"]);
    expect(details().queryByText(/提交签章材料|发布运营商规则包/)).not.toBeInTheDocument();
    expect(details().getByRole("link", { name: "查看审计事件" })).toHaveAttribute(
      "href",
      "/workbench/audit",
    );
    await selectRecord(user, /未活动成员/);
    await detailTab(user, "活动记录");
    expect(details().getByText("没有获取到与该成员关联的业务审计记录。")).toBeInTheDocument();
    expect(details().queryByRole("link")).not.toBeInTheDocument();
    await category(user, "组织与权限", "组织架构");
    expect(screen.getByText(/成员按所属组织列出/, { selector: 'p[role="status"]' })).toBeVisible();
    await user.type(screen.getByRole("searchbox"), "org-beta");
    expect(within(rows.getByRole("table")).getAllByRole("button")).toHaveLength(2);
    expect(rows.queryByRole("button", { name: /审查员甲/ })).not.toBeInTheDocument();
  });

  it("shows Chongqing districts and English names for the legacy local demo directory", async () => {
    const service = new WorkbenchService();
    service.snapshot.members = [
      {
        id: "demo-admin",
        display_name: "演示管理员",
        role: "admin",
        tenant_id: "local-demo",
        org_id: "demo-org",
      },
      {
        id: "demo-clerk",
        display_name: "演示经办",
        role: "clerk",
        tenant_id: "local-demo",
        org_id: "demo-org",
      },
      {
        id: "demo-reviewer",
        display_name: "演示审查员",
        role: "reviewer",
        tenant_id: "local-demo",
        org_id: "demo-org",
      },
      {
        id: "demo-viewer",
        display_name: "演示只读",
        role: "viewer",
        tenant_id: "local-demo",
        org_id: "demo-org",
      },
      {
        id: "demo-otherorg-clerk",
        display_name: "演示其他组织经办",
        role: "clerk",
        tenant_id: "local-demo",
        org_id: "demo-other-org",
      },
    ];
    const { user } = open("organization", service);
    const rows = await list("组织与权限");
    expect(rows.queryByRole("button", { name: "查看：演示管理员" })).not.toBeInTheDocument();
    await user.type(screen.getByRole("searchbox", { name: "搜索记录" }), "万州区");
    expect(rows.getByRole("button", { name: "查看：Ethan Brooks" })).toBeVisible();
    expect(rows.getByRole("row", { name: /Ethan Brooks/ })).toHaveTextContent("万州区");
    expect(rows.getByRole("button", { name: "查看：Grace Coleman" })).toBeVisible();
    await selectRecord(user, /Ethan Brooks/);
    expectDisplayField("组织", "万州区");
    expectDisplayField("显示姓名", "Ethan Brooks");
    await user.clear(screen.getByRole("searchbox", { name: "搜索记录" }));
    await user.type(screen.getByRole("searchbox", { name: "搜索记录" }), "James Carter");
    expect(rows.getByRole("button", { name: "查看：James Carter" })).toBeVisible();
    await selectRecord(user, /James Carter/);
    expectDisplayField("组织", "两江新区");
    expectDisplayField("显示姓名", "James Carter");
  });

  it("renders returned template field definitions and current version without fabricating generated documents", async () => {
    const { user } = open("templates");
    const rows = await list("合同模板");
    expect(rows.getByRole("row", { name: /专线服务模板/ })).toHaveTextContent("3.0.0");
    await openFirstRecord("合同模板");
    expectField("ID", "template/line");
    expectField("版本", "3.0.0");
    expectField("摘要", "template-sha256");
    expect(details().queryByRole("link")).not.toBeInTheDocument();
    const placeholders = details().getByLabelText("模板字段占位预览");
    expect(placeholders).toHaveTextContent("当前仅提供字段定义，未提供模板正文。");
    expect(placeholders).toHaveTextContent("{{供应商}}");
    expect(placeholders).toHaveTextContent("{{金额}}");
    expect(placeholders).toHaveTextContent("文本 · 必填");
    await category(user, "合同模板", "字段配置");
    await openFirstRecord("合同模板");
    await detailTab(user, "字段定义");
    expectDisplayField("供应商", "文本，必填");
    expectDisplayField("金额", "小数，必填");
    expectDisplayField("口径", "选项，必填");
    expectDisplayField("备注", "类型待核对，选填");
    await expectTechnicalField(user, "字段 1 标识", "supplier");
    await expectTechnicalField(user, "字段 4 类型编码", "textarea");
    await category(user, "合同模板", "生成记录");
    await openFirstRecord("合同模板");
    await detailTab(user, "使用记录");
    expect(details().getByText("可在案件详情中查看该案件保存的生成记录。")).toBeInTheDocument();
    expect(details().getByRole("link", { name: "打开案件中心查看生成记录" })).toHaveAttribute(
      "href",
      "/cases",
    );
    await detailTab(user, "版本记录");
    expectField("当前版本", "3.0.0");
    await expectTechnicalField(user, "内容摘要", "template-sha256");
  });

  it("keeps an empty template definition empty", async () => {
    const service = new WorkbenchService();
    service.snapshot.templates = [
      {
        id: "template-empty",
        name: "空字段模板",
        version: "1.0.0",
        digest: "empty-sha256",
        fields: [],
      },
    ];
    const { user } = open("templates", service);
    await list("合同模板");
    await openFirstRecord("合同模板");
    expect(details().getByText("暂无字段定义，未提供模板正文。")).toBeVisible();
    await detailTab(user, "字段定义");
    expect(details().getByRole("heading", { name: "空字段模板" })).toBeInTheDocument();
    expect(details().queryByRole("definition")).not.toBeInTheDocument();
    expect(details().queryByRole("link")).not.toBeInTheDocument();
  });

  it("preserves supplied member names while making unknown roles and identities explicit", async () => {
    const service = new WorkbenchService();
    service.snapshot.members = [
      {
        id: "member/unnamed",
        display_name: "",
        role: "reviewer（旧）",
        tenant_id: "tenant-precise",
        org_id: "org-precise",
      },
      {
        id: "member/second",
        display_name: "",
        role: "reviewer",
        tenant_id: "tenant-precise",
        org_id: "org-precise",
      },
      {
        id: "member/named",
        display_name: "ENT（测试）股份有限公司",
        role: "reviewer",
        tenant_id: "tenant-precise",
        org_id: "org-precise",
      },
    ];
    const { user } = open("organization", service);
    const rows = await list("组织与权限");
    await openFirstRecord("组织与权限");
    expect(rows.getAllByRole("button", { name: "查看：姓名未提供" })).toHaveLength(2);
    expect(rows.getByRole("button", { name: "查看：ENT（测试）股份有限公司" })).toBeVisible();
    expectDisplayField("显示姓名", "姓名未提供");
    expectDisplayField("角色", "角色未识别");
    expectDisplayField("租户", "租户名称未提供");
    expectDisplayField("组织", "组织名称未提供");
    await expectTechnicalField(user, "角色编码", "reviewer（旧）");
    await expectTechnicalField(user, "租户 ID", "tenant-precise");
    await expectTechnicalField(user, "组织 ID", "org-precise");
    await user.type(screen.getByRole("searchbox"), "member/unnamed");
    await selectRecord(user, /姓名未提供/);
    expect(
      rows
        .getAllByRole("row", { name: /姓名未提供/ })
        .some((row) => row.classList.contains("module-row-selected")),
    ).toBe(true);
    await expectTechnicalField(user, "身份 ID", "member/unnamed");
    const identity = details().getByText("身份 ID", { selector: "dt" }).nextElementSibling;
    if (!identity) throw new Error("missing identity field");
    await user.click(within(identity as HTMLElement).getByRole("button", { name: "复制完整值" }));
    expect(await navigator.clipboard.readText()).toBe("member/unnamed");
  });

  it("keeps an unknown event code in technical context while presenting an actionable label", async () => {
    const service = new WorkbenchService();
    service.snapshot.audit[0]!.action = "case.relation.created·";
    const { user } = open("audit", service);
    const rows = await list("审计日志");
    expect(rows.getByRole("button", { name: /已记录一项操作，类型待核对/ })).toBeInTheDocument();
    await selectRecord(user, /已记录一项操作，类型待核对/);
    await detailTab(user, "来源上下文");
    expectField("操作编码", "case.relation.created·");
    expect(details().getByText("case.relation.created·")).not.toBeVisible();
  });

  it("separates case, platform and current-actor audit projections and never treats them as access logs", async () => {
    const { user } = open("audit");
    const rows = await list("审计日志");
    await openFirstRecord("审计日志");
    expectField("事件标识", "audit-case-1");
    expectField("资源范围", "专线采购案件");
    const summary = within(details().getByLabelText("所选审计事件摘要"));
    expect(summary.getByText("创建办理任务")).toBeVisible();
    expect(summary.getByText("专线采购案件")).toBeVisible();
    expect(details().getByRole("link", { name: "打开关联记录" })).toHaveAttribute(
      "href",
      "/cases/case%2Falpha",
    );
    await detailTab(user, "变更内容");
    expectField("操作", "创建办理任务");
    expectField("摘要", "创建付款核对任务");
    await detailTab(user, "来源上下文");
    expectField("操作人标识", "reviewer-1");
    await detailTab(user, "关联事件");
    expect(details().getByText(/创建付款核对任务/)).toBeInTheDocument();
    expect(details().getByText(/提交签章材料/)).toBeInTheDocument();
    expect(details().queryByText(/维护安全制度|发布运营商规则包/)).not.toBeInTheDocument();
    await selectRecord(user, /发布规则包/);
    await detailTab(user, "关联事件");
    expect(summary.getByText("平台级事件")).toBeVisible();
    expect(summary.getByText("发布规则包")).toBeVisible();
    expect(details().getByText("平台级事件没有案件关联。")).toBeInTheDocument();
    expect(details().queryByRole("link")).not.toBeInTheDocument();
    await detailTab(user, "事件详情");
    expectField("资源范围", "平台级事件");
    await selectRecord(user, /更新案件信息/);
    expectDisplayField("资源范围", "案件名称未提供");
    await expectTechnicalField(user, "案件标识", "case-not-in-snapshot");
    expect(details().getByRole("link", { name: "打开关联记录" })).toHaveAttribute(
      "href",
      "/cases/case-not-in-snapshot",
    );
    await detailTab(user, "关联事件");
    expect(details().getByText("没有获取到该案件的其他审计记录。")).toBeInTheDocument();
    await category(user, "审计日志", "操作日志");
    expect(
      screen.getByText(/与当前用户有关的业务审计记录/, { selector: 'p[role="status"]' }),
    ).toBeVisible();
    expect(within(rows.getByRole("table")).getAllByRole("button")).toHaveLength(2);
    expect(rows.getByRole("button", { name: /创建办理任务/ })).toBeInTheDocument();
    expect(rows.getByRole("button", { name: /新增知识条目/ })).toBeInTheDocument();
    expect(
      rows.queryByRole("button", {
        name: /发布规则包|提交整改材料|更新案件信息/,
      }),
    ).not.toBeInTheDocument();
    await category(user, "审计日志", "访问记录");
    expect(
      screen.getByText(/工作台的业务审计记录不包含 HTTP 访问日志/, {
        selector: 'p[role="status"]',
      }),
    ).toBeVisible();
    expect(rows.queryByRole("button")).not.toBeInTheDocument();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });
});

it("keeps all status tabs and the actual five table headers when remediation is empty", async () => {
  const service = new WorkbenchService();
  service.snapshot.remediations = [];
  const { user } = open("remediation", service);
  const rows = await list("整改");
  expect(rows.getAllByRole("columnheader").map((cell) => cell.textContent)).toEqual([
    "整改事项",
    "案件",
    "状态",
    "更新",
    "操作",
  ]);
  expect(rows.getByText("当前没有待整改事项")).toBeVisible();
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  await category(user, "整改", "待复核");
  expect(rows.getByText("当前没有待复核事项")).toBeVisible();
});

describe("workbench snapshot boundaries", () => {
  it("retries an unavailable snapshot and renders only the authorized response", async () => {
    const service = new WorkbenchService();
    service.fail(
      "GET /api/workbench?period=week&task_capabilities=1",
      503,
      "持久业务快照暂时不可用",
    );
    service.snapshot.documents = [
      document({ id: "authorized-document", filename: "授权材料.pdf" }),
    ];
    const { user } = open("evidence", service);
    expect(await screen.findByRole("alert")).toHaveTextContent("持久业务快照暂时不可用");
    expect(screen.getByRole("heading", { name: "证据中心没有加载" })).toBeInTheDocument();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "重试" }));
    const rows = await list("证据中心");
    await openFirstRecord("证据中心");
    expect(within(rows.getByRole("table")).getAllByRole("button")).toHaveLength(1);
    expect(details().getByRole("heading", { name: "授权材料.pdf" })).toBeInTheDocument();
    expect(details().getByRole("link", { name: "读取材料原件" })).toHaveAttribute(
      "href",
      "/api/cases/case%2Falpha/documents/authorized-document/original",
    );
    expect(
      service.requests.filter(
        (item) => item.key === "GET /api/workbench?period=week&task_capabilities=1",
      ),
    ).toHaveLength(2);
  });

  it("shows a server denial without exposing any cached fixture records", async () => {
    const service = new WorkbenchService();
    service.fail(
      "GET /api/workbench?period=week&task_capabilities=1",
      403,
      "没有读取工作台快照的权限",
    );
    open("reports", service);
    expect(await screen.findByRole("alert")).toHaveTextContent("没有读取工作台快照的权限");
    expect(screen.queryByRole("link", { name: "打开报告" })).not.toBeInTheDocument();
    expect(screen.queryByText("专线采购案件")).not.toBeInTheDocument();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("rejects an invalid parsed-document projection and can recover with a valid snapshot", async () => {
    const service = new WorkbenchService();
    service.responseSnapshot = {
      ...service.snapshot,
      documents: [{ ...document(), parsed_document: undefined }],
    };
    const { user } = open("evidence", service);
    expect(await screen.findByRole("alert")).toHaveTextContent("工作台数据无效：解析产物不是对象");
    expect(screen.queryByRole("link", { name: "读取材料原件" })).not.toBeInTheDocument();
    service.responseSnapshot = undefined;
    await user.click(screen.getByRole("button", { name: "重试" }));
    await openFirstRecord("证据中心");
    expectField("文件名", "采购原件.pdf");
  });

  it("does not retain a selected record when a refreshed snapshot no longer contains it", async () => {
    const { client, service } = open("reports");
    await list("报告");
    await openFirstRecord("报告");
    expect(details().getByRole("link", { name: "打开报告" })).toBeInTheDocument();
    service.snapshot.reports = [];
    await act(async () => {
      await client.refetchQueries({ queryKey: queryKeys.workbenchPrefix });
    });
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(await screen.findByText("暂无审查报告")).toBeInTheDocument();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("rejects prototype property names as module routes without fetching business data", () => {
    const { service } = open("constructor");
    expect(screen.getByRole("heading", { name: "没有这个工作区页面" })).toBeInTheDocument();
    expect(service.requests).toHaveLength(0);
  });

  it("sends the retired model service route to client settings", async () => {
    const { service, router } = open("models");
    expect(await screen.findByRole("heading", { name: "设置" })).toBeInTheDocument();
    await waitFor(() => expect(router.state.location.pathname).toBe("/workbench/settings"));
    expect(service.requests.some((item) => item.key.startsWith("GET /api/workbench"))).toBe(false);
  });

  it("routes settings to client settings and never loads a workbench projection", async () => {
    const { service } = open("settings");
    expect(await screen.findByRole("heading", { name: "设置" })).toBeInTheDocument();
    expect(screen.getByText(/服务端规则模式/)).toBeInTheDocument();
    expect(screen.getByText("案件正文按授权脱敏")).toBeInTheDocument();
    expect(service.requests.some((item) => item.key === "GET /api/settings")).toBe(true);
    expect(service.requests.some((item) => item.key.startsWith("GET /api/workbench"))).toBe(false);
    expect(service.requests.some((item) => item.key.includes("audience=admin"))).toBe(false);
  });
});
