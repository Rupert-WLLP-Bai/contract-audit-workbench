// File metadata (manifest mirror):
// Purpose: Displays scoped workbench lists and a record drawer for tasks, remediation, reports, templates and other modules, with authorized record actions and navigation.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-20
// Revision: r14
// Copyright: See LICENSE
// End file metadata.

import { Button, Drawer, Input, Select, Table, Tabs } from "antd";
import type { InputRef, TableColumnsType } from "antd";
import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { Navigate, useParams, useSearchParams } from "react-router";
import { errorMessage } from "../api/http";
import { paths } from "../api/paths";
import {
  useCreateKnowledge,
  useKnowledge,
  useCreateWorkbenchTask,
  useSession,
  useUpdateWorkbenchTask,
  useWorkbench,
} from "../api/queries";
import type { KnowledgeInput, WorkbenchPeriod, WorkbenchSnapshot } from "../api/types";
import { PageStatus } from "../components/page-status";
import { ListPage } from "../components/page-patterns";
import { WorkbenchReportStatistics } from "../components/workbench-report-statistics";
import { StatusText } from "../components/status-text";
import { TechnicalDetail, TechnicalFieldGroup } from "../components/technical-detail";
import { caseSelectPresentation } from "../components/case-select-presentation";
import { QccMcpPanel } from "../components/qcc-mcp-panel";
import { caseHref } from "../domain/review";
import { compactTime, formatDateTime } from "../domain/time";
import { caseOptionLabel } from "../domain/case-identity";
import { businessSourceTypeLabel } from "../domain/business-labels";
import {
  projectWorkbenchRecords,
  WORKBENCH_MODULES,
  type WorkbenchModuleKey,
  type WorkbenchRecord,
} from "../features/workbench/records";
import { SettingsPage } from "./settings-page";
import "./workbench-module-page.css";
import "../components/workbench-side-peek.css";

function TenantTemplateMaintenanceLink() {
  const adminSession = useSession("admin");
  if (
    !adminSession.isSuccess ||
    adminSession.isFetching ||
    adminSession.isError ||
    adminSession.data.role !== "admin"
  )
    return null;
  return (
    <Button type="text" href="/admin/governed-knowledge/new?kind=template">
      维护租户模板
    </Button>
  );
}

function TaskCreateForm({
  snapshot,
  onCreated,
  canCreateTask,
}: {
  snapshot: WorkbenchSnapshot;
  onCreated: () => void;
  canCreateTask: boolean;
}) {
  const [caseId, setCaseId] = useState("");
  const [title, setTitle] = useState("");
  const [assigneeId, setAssigneeId] = useState("");
  const [dueDate, setDueDate] = useState("");
  const create = useCreateWorkbenchTask(caseId);
  const creatableCases = snapshot.cases.filter((item) => item.can_create_task === true);
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!canCreateTask || !creatableCases.some((item) => item.id === caseId)) return;
    create.mutate(
      {
        title: title.trim(),
        kind: "general",
        assignee_id: assigneeId,
        due_at: dueDate ? `${dueDate}T23:59:59+08:00` : null,
        status: "open",
        priority: "medium",
        finding_id: null,
      },
      {
        onSuccess: () => {
          setTitle("");
          setDueDate("");
          onCreated();
        },
      },
    );
  }
  return (
    <form className="module-create-form" onSubmit={submit}>
      <h2>新建任务</h2>
      <label>
        关联案件
        <Select<string>
          {...caseSelectPresentation}
          showSearch={{ optionFilterProp: "label" }}
          aria-label={"关联案件"}
          value={String(caseId)}
          onChange={(selectedValue) => setCaseId(selectedValue)}
          options={[
            { value: "", label: "选择案件" },
            ...creatableCases.map((item) => ({
              value: String(item.id),
              label: caseOptionLabel(item, snapshot.members),
            })),
          ]}
        />
      </label>
      <label>
        任务名称
        <Input
          required
          maxLength={240}
          value={title}
          onChange={(event) => setTitle(event.target.value)}
        />
      </label>
      <label>
        责任人
        <Select<string>
          aria-label={"责任人"}
          value={String(assigneeId)}
          onChange={(selectedValue) => setAssigneeId(selectedValue)}
          options={[
            { value: "", label: "选择责任人" },
            ...snapshot.members.map((item) => ({
              value: String(item.id),
              label: (
                <>
                  {item.display_name}，{item.role}
                </>
              ),
            })),
          ]}
        />
      </label>
      <label>
        截止日期
        <Input type="date" value={dueDate} onChange={(event) => setDueDate(event.target.value)} />
      </label>
      {create.isError ? <p role="alert">{errorMessage(create.error)}</p> : null}
      {canCreateTask ? (
        <Button
          aria-label={String(create.isPending ? "正在保存" : "保存任务")}
          type="primary"
          htmlType="submit"
          disabled={
            create.isPending ||
            !creatableCases.some((item) => item.id === caseId) ||
            assigneeId === ""
          }
        >
          {create.isPending ? "正在保存" : "保存任务"}
        </Button>
      ) : null}
    </form>
  );
}

function KnowledgeCreateForm({ onClose }: { onClose: () => void }) {
  const [id, setId] = useState("");
  const [title, setTitle] = useState("");
  const [version, setVersion] = useState("1.0.0");
  const [sourceType, setSourceType] = useState<KnowledgeInput["source_type"]>("synthetic_policy");
  const [effectiveAt, setEffectiveAt] = useState("");
  const [body, setBody] = useState("");
  const create = useCreateKnowledge();
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    create.mutate(
      {
        id: id.trim() || undefined,
        title: title.trim(),
        version: version.trim(),
        body: body.trim(),
        source_type: sourceType,
        effective_at: effectiveAt ? new Date(effectiveAt).toISOString() : null,
      },
      { onSuccess: onClose },
    );
  }
  return (
    <form className="module-create-form" onSubmit={submit}>
      <h2>新增知识条目</h2>
      <label>
        稳定 ID（可选）
        <Input value={id} onChange={(event) => setId(event.target.value)} />
      </label>
      <label>
        标题
        <Input required value={title} onChange={(event) => setTitle(event.target.value)} />
      </label>
      <label>
        版本
        <Input required value={version} onChange={(event) => setVersion(event.target.value)} />
      </label>
      <label>
        来源类型
        <Select<string>
          aria-label={"来源类型"}
          value={String(sourceType)}
          onChange={(selectedValue) =>
            setSourceType(selectedValue === "reference" ? "reference" : "synthetic_policy")
          }
          options={[
            {
              value: "synthetic_policy",
              label: businessSourceTypeLabel("synthetic_policy"),
            },
            { value: "reference", label: businessSourceTypeLabel("reference") },
          ]}
        />
      </label>
      <label>
        生效时间
        <Input
          type="datetime-local"
          value={effectiveAt}
          onChange={(event) => setEffectiveAt(event.target.value)}
        />
      </label>
      <label className="module-form-wide">
        全文
        <Input.TextArea
          required
          rows={7}
          value={body}
          onChange={(event) => setBody(event.target.value)}
        />
      </label>
      {create.isError ? <p role="alert">{errorMessage(create.error)}</p> : null}
      <div className="module-form-actions">
        <Button aria-label={"取消"} htmlType="button" onClick={onClose}>
          取消
        </Button>
        <Button
          aria-label={String(create.isPending ? "正在保存" : "保存知识条目")}
          type="primary"
          htmlType="submit"
          disabled={create.isPending || title.trim() === "" || body.trim() === ""}
        >
          {create.isPending ? "正在保存" : "保存知识条目"}
        </Button>
      </div>
    </form>
  );
}

function isWorkbenchModuleKey(value: string): value is WorkbenchModuleKey {
  return Object.hasOwn(WORKBENCH_MODULES, value);
}

export function WorkbenchModulePage() {
  const { module: routeModule = "" } = useParams();
  // Model configuration moved to settings; keep old bookmarks working rather
  // than leaving a retired module URL on the generic empty state.
  if (routeModule === "models") return <Navigate to="/workbench/settings" replace />;
  if (routeModule === "settings") return <SettingsPage audience="client" />;
  if (!isWorkbenchModuleKey(routeModule))
    return <PageStatus kind="empty" title="没有这个工作区页面" />;
  return <WorkbenchModule key={routeModule} module={routeModule} />;
}

function FrozenReportPreview({ caseId, reportId }: { caseId: string; reportId: string }) {
  const [attempt, setAttempt] = useState(0);
  const [state, setState] = useState<{
    status: "loading" | "ready" | "error";
    html: string;
    error: string;
  }>({
    status: "loading",
    html: "",
    error: "",
  });
  useEffect(() => {
    let cancelled = false;
    setState({ status: "loading", html: "", error: "" });
    fetch(paths.report(caseId, reportId, "html"), {
      credentials: "same-origin",
      headers: { Accept: "text/html" },
    })
      .then(async (response) => {
        if (!response.ok) throw new Error(`报告正文请求失败（HTTP ${response.status}）`);
        const html = await response.text();
        if (!cancelled) setState({ status: "ready", html, error: "" });
      })
      .catch((cause: unknown) => {
        if (!cancelled)
          setState({
            status: "error",
            html: "",
            error: cause instanceof Error ? cause.message : "报告正文请求失败",
          });
      });
    return () => {
      cancelled = true;
    };
  }, [caseId, reportId, attempt]);
  if (state.status === "loading") return <p role="status">正在加载报告正文…</p>;
  if (state.status === "error") {
    return (
      <div className="module-report-error" role="alert">
        <span>{state.error}</span>
        <Button type="primary" htmlType="button" onClick={() => setAttempt((value) => value + 1)}>
          重试
        </Button>
      </div>
    );
  }
  return (
    <iframe className="module-report-frame" title="报告正文预览" sandbox="" srcDoc={state.html} />
  );
}

function TemplateFieldPreview({
  fields,
}: {
  fields: NonNullable<WorkbenchRecord["templateFields"]>;
}) {
  if (fields.length === 0)
    return <p className="module-evidence-note">暂无字段定义，未提供模板正文。</p>;
  return (
    <section className="module-template-preview" aria-label="模板字段占位预览">
      <p className="module-evidence-note">当前仅提供字段定义，未提供模板正文。</p>
      <ul>
        {fields.map((field) => (
          <li key={field.key}>
            <code>{`{{${field.label}}}`}</code>
            <span>
              {field.typeLabel} · {field.requirementLabel}
            </span>
          </li>
        ))}
      </ul>
    </section>
  );
}

function OriginalEvidencePreview({
  caseId,
  documentId,
  filename,
  mediaType,
}: {
  caseId: string;
  documentId: string;
  filename: string;
  mediaType: string;
}) {
  const [state, setState] = useState<{
    status: "loading" | "ready" | "error" | "unsupported";
    url: string;
    error: string;
  }>({
    status: "loading",
    url: "",
    error: "",
  });
  const urlRef = useRef("");
  useEffect(() => {
    let cancelled = false;
    urlRef.current = "";
    const image = mediaType.startsWith("image/");
    const pdf = mediaType === "application/pdf";
    if (!image && !pdf) {
      setState({ status: "unsupported", url: "", error: "" });
      return () => {
        cancelled = true;
      };
    }
    setState({ status: "loading", url: "", error: "" });
    fetch(paths.documentOriginal(caseId, documentId), {
      credentials: "same-origin",
    })
      .then(async (response) => {
        if (!response.ok) throw new Error(`原件读取失败（HTTP ${response.status}）`);
        const blob = await response.blob();
        if (cancelled) return;
        const url = URL.createObjectURL(blob);
        urlRef.current = url;
        setState({ status: "ready", url, error: "" });
      })
      .catch((cause: unknown) => {
        if (!cancelled)
          setState({
            status: "error",
            url: "",
            error: cause instanceof Error ? cause.message : "原件读取失败",
          });
      });
    return () => {
      cancelled = true;
      if (urlRef.current) URL.revokeObjectURL(urlRef.current);
    };
  }, [caseId, documentId, mediaType]);
  if (state.status === "loading") return <p role="status">正在加载原件预览…</p>;
  if (state.status === "error")
    return (
      <p role="alert" className="module-evidence-error">
        {state.error}
      </p>
    );
  if (state.status === "unsupported")
    return <p className="module-evidence-note">该文件格式不提供内嵌预览，请使用“读取原件”。</p>;
  if (mediaType.startsWith("image/"))
    return <img className="module-evidence-image" src={state.url} alt={filename} />;
  return (
    <iframe
      className="module-evidence-frame"
      title={`${filename}原件预览`}
      src={state.url}
      sandbox=""
    />
  );
}

function WorkbenchModule({ module }: { module: WorkbenchModuleKey }) {
  const [search, setSearch] = useState("");
  const [tab, setTab] = useState<string>(WORKBENCH_MODULES[module].tabs[0]);
  const [detailTab, setDetailTab] = useState<string>(WORKBENCH_MODULES[module].details[0]);
  const triggerRef = useRef<HTMLElement | null>(null);
  const searchRef = useRef<InputRef>(null);
  const focusRestore = useRef(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [updatedTaskId, setUpdatedTaskId] = useState("");
  const [searchParams, setSearchParams] = useSearchParams();
  const recordParam = module === "knowledge" ? "version" : module === "tasks" ? "task" : "record";
  const requestedRecord = searchParams.get(recordParam) ?? searchParams.get("record");

  function updateSelection(id: string | null, replace: boolean) {
    if (id === requestedRecord) return;
    const next = new URLSearchParams(searchParams);
    next.delete(recordParam);
    next.delete("record");
    if (id !== null) next.set(recordParam, id);
    setSearchParams(next, { replace });
  }
  const session = useSession();
  const actorScope = session.data
    ? [
        session.data.audience,
        session.data.tenant_id,
        session.data.org_id,
        session.data.id,
        session.data.role,
        session.data.active_context?.context_version ?? "",
      ].join("\u0000")
    : "";
  const [period, setPeriod] = useState<WorkbenchPeriod>("week");
  const [statisticsExpanded, setStatisticsExpanded] = useState(false);
  const query = useWorkbench(module === "reports" ? period : "week", actorScope);
  const updateTask = useUpdateWorkbenchTask();
  const hasCachedModuleData = Boolean(session.data && query.data);
  const moduleRevalidating = hasCachedModuleData && (session.isFetching || query.isFetching);
  const moduleRevalidationFailed =
    hasCachedModuleData &&
    !session.isFetching &&
    !query.isFetching &&
    (session.isError || query.isError);
  const taskCapabilitySnapshotFresh =
    session.isSuccess &&
    !session.isFetching &&
    !session.isError &&
    query.isSuccess &&
    !query.isFetching &&
    !query.isError;
  const hasCreatableCase = query.data?.cases.some((item) => item.can_create_task === true) === true;
  const canCreateTask = module === "tasks" && taskCapabilitySnapshotFresh && hasCreatableCase;
  const taskCapabilityRevalidating =
    module === "tasks" &&
    hasCachedModuleData &&
    (session.isFetching || query.isFetching || session.isError || query.isError);
  useEffect(() => {
    if (module === "tasks" && taskCapabilitySnapshotFresh && !hasCreatableCase)
      setCreateOpen(false);
  }, [module, taskCapabilitySnapshotFresh, hasCreatableCase]);
  const [selectionScope, setSelectionScope] = useState("");
  const contextChanged = Boolean(selectionScope && actorScope && selectionScope !== actorScope);
  useEffect(() => {
    if (!actorScope || selectionScope === actorScope) return;
    setSelectionScope(actorScope);
    if (!selectionScope) return;
    const next = new URLSearchParams(searchParams);
    next.delete(recordParam);
    next.delete("record");
    setSearchParams(next, { replace: true });
    triggerRef.current = null;
    focusRestore.current = false;
    setUpdatedTaskId("");
    setCreateOpen(false);
    setSearch("");
    setTab(WORKBENCH_MODULES[module].tabs[0]);
    setDetailTab(WORKBENCH_MODULES[module].details[0]);
  }, [actorScope, selectionScope, module, recordParam, searchParams, setSearchParams]);
  const availableSnapshot = query.isError ? undefined : query.data;
  const projection = useMemo(
    () => projectWorkbenchRecords(module, availableSnapshot),
    [module, availableSnapshot],
  );
  const actorId = session.data?.id;
  const { records, notice, emptyMessage } = useMemo(
    () => projection.list({ tab, search, actorId }),
    [projection, tab, search, actorId],
  );
  const selected =
    requestedRecord && !contextChanged
      ? (records.find((record) => record.id === requestedRecord) ?? null)
      : null;
  useEffect(() => {
    if (
      !requestedRecord ||
      selected ||
      !triggerRef.current ||
      !query.isSuccess ||
      contextChanged ||
      moduleRevalidating ||
      moduleRevalidationFailed
    )
      return;
    const next = new URLSearchParams(searchParams);
    next.delete(recordParam);
    next.delete("record");
    focusRestore.current = true;
    setSearchParams(next, { replace: true });
  }, [
    requestedRecord,
    selected,
    query.isSuccess,
    contextChanged,
    moduleRevalidating,
    moduleRevalidationFailed,
    searchParams,
    recordParam,
    setSearchParams,
  ]);
  const restoreDetailsFocus = useCallback(() => {
    if (!focusRestore.current) return;
    focusRestore.current = false;
    const trigger = triggerRef.current;
    triggerRef.current = null;
    if (trigger?.isConnected) trigger.focus();
    else searchRef.current?.focus();
  }, []);
  useEffect(() => {
    if (requestedRecord !== null || !focusRestore.current) return;
    const frame = requestAnimationFrame(restoreDetailsFocus);
    return () => cancelAnimationFrame(frame);
  }, [requestedRecord, restoreDetailsFocus]);
  const knowledge = useKnowledge(
    module === "knowledge" && !moduleRevalidating ? (selected?.knowledgeId ?? "") : "",
    module === "knowledge" && !moduleRevalidating ? (selected?.id ?? "") : "",
  );
  const exactKnowledge =
    module === "knowledge" &&
    !knowledge.isError &&
    !knowledge.isFetching &&
    knowledge.data?.id === selected?.knowledgeId &&
    knowledge.data?.version_id === selected?.id &&
    knowledge.data?.version === selected?.knowledgeVersion
      ? knowledge.data
      : null;
  const knowledgePanelSet = useMemo(
    () => (exactKnowledge ? projection.knowledgeDetails(exactKnowledge) : null),
    [exactKnowledge, projection],
  );
  const refresh = () => void query.refetch();

  if ((session.isLoading || query.isLoading) && !hasCachedModuleData)
    return <PageStatus kind="loading" title={`正在加载${WORKBENCH_MODULES[module].title}`} />;
  if ((session.isError || !session.data) && !hasCachedModuleData)
    return (
      <PageStatus
        kind="error"
        title={`${WORKBENCH_MODULES[module].title}身份没有加载`}
        detail={errorMessage(session.error)}
        action={
          <Button type="primary" htmlType="button" onClick={() => void session.refetch()}>
            重试
          </Button>
        }
      />
    );
  if ((query.isError || !query.data) && !hasCachedModuleData)
    return (
      <PageStatus
        kind="error"
        title={`${WORKBENCH_MODULES[module].title}没有加载`}
        detail={errorMessage(query.error)}
        action={
          <Button aria-label={"重试"} type="primary" htmlType="button" onClick={refresh}>
            重试
          </Button>
        }
      />
    );
  const snapshot = query.data;
  if (!snapshot)
    return (
      <PageStatus
        kind="error"
        title={`${WORKBENCH_MODULES[module].title}没有加载`}
        detail={errorMessage(query.error)}
        action={
          <Button type="primary" htmlType="button" onClick={refresh}>
            重试
          </Button>
        }
      />
    );
  const selectedTask = selected?.task ?? null;
  const currentPanel =
    module === "knowledge"
      ? (knowledgePanelSet?.[detailTab] ?? null)
      : module === "evidence" && tab === "完整性校验"
        ? (selected?.panels["完整性校验"] ?? null)
        : (selected?.panels[detailTab] ?? null);
  const config = WORKBENCH_MODULES[module];
  const canCreateKnowledge = module === "knowledge";

  function selectRecord(id: string, trigger?: HTMLElement | null) {
    if (trigger) triggerRef.current = trigger;
    if (id !== requestedRecord) setDetailTab(config.details[0]);
    updateSelection(id, false);
  }

  function closeDetails() {
    focusRestore.current = true;
    updateSelection(null, true);
  }

  const columns: TableColumnsType<WorkbenchRecord> = [
    {
      title: module === "remediation" ? "整改事项" : "记录",
      key: "title",
      render: (_, record) => (
        <>
          <strong className="module-record-title">{record.title}</strong>
          {!["remediation", "organization", "templates"].includes(module) &&
          record.subtitle &&
          record.subtitle !== record.title ? (
            <div className="meta">{record.subtitle}</div>
          ) : null}
        </>
      ),
    },
    ...(module === "remediation"
      ? [
          {
            title: "案件",
            key: "case",
            width: "23%",
            render: (_: unknown, record: WorkbenchRecord) => record.subtitle,
          },
        ]
      : []),
    {
      title:
        module === "knowledge"
          ? "来源类型"
          : module === "templates"
            ? "版本"
            : module === "organization"
              ? "组织与角色"
              : "状态",
      key: "status",
      width: 160,
      render: (_, record) =>
        module === "templates" || module === "organization" ? (
          record.statusDisplay.label
        ) : (
          <StatusText tone={record.statusDisplay.tone}>{record.statusDisplay.label}</StatusText>
        ),
    },
    {
      title: "更新",
      key: "updated",
      width: 165,
      render: (_, record) => compactTime(record.updatedAt),
    },
    {
      title: "操作",
      key: "open",
      width: 100,
      align: "right",
      render: (_, record) => (
        <Button
          aria-label={`查看：${record.title}${module === "knowledge" ? `，${record.subtitle}` : ""}`}
          aria-haspopup="dialog"
          className="module-record-open"
          type="link"
          onClick={(event) => selectRecord(record.id, event.currentTarget)}
        >
          查看
        </Button>
      ),
    },
  ];

  function completeTask(task: WorkbenchSnapshot["tasks"][number]) {
    if (!taskCapabilitySnapshotFresh || task.can_complete !== true || task.status === "completed")
      return;
    setUpdatedTaskId(task.id);
    updateTask.mutate(
      {
        caseId: task.case_id,
        taskId: task.id,
        update: {
          title: task.title,
          kind: task.kind,
          assignee_id: task.assignee_id,
          due_at: task.due_at,
          status: "completed",
          priority: task.priority,
          finding_id: task.finding_id,
          expected_version: task.version,
        },
      },
      { onSettled: () => setUpdatedTaskId("") },
    );
  }

  let headerAction = null;
  if (canCreateTask)
    headerAction = (
      <Button
        aria-label={String(createOpen ? "关闭新建" : "分派任务")}
        type="primary"
        htmlType="button"
        onClick={() => setCreateOpen((value) => !value)}
      >
        {createOpen ? "关闭新建" : "分派任务"}
      </Button>
    );
  if (canCreateKnowledge)
    headerAction = (
      <Button
        aria-label={String(createOpen ? "关闭新建" : "新增知识")}
        type="primary"
        htmlType="button"
        onClick={() => setCreateOpen((value) => !value)}
      >
        {createOpen ? "关闭新建" : "新增知识"}
      </Button>
    );
  if (module === "templates") headerAction = <TenantTemplateMaintenanceLink />;

  return (
    <>
      <div
        hidden={moduleRevalidating || moduleRevalidationFailed}
        inert={moduleRevalidating || moduleRevalidationFailed}
        aria-hidden={moduleRevalidating || moduleRevalidationFailed}
        style={{
          display: moduleRevalidating || moduleRevalidationFailed ? "none" : undefined,
        }}
      >
        <ListPage
          className="module-page"
          headingClassName="module-page-head"
          standaloneSurface={false}
          title={config.title}
          actions={headerAction}
          beforeSummary={
            <>
              {module === "tools" ? <QccMcpPanel /> : null}
              {module === "reports" ? (
                <WorkbenchReportStatistics
                  snapshot={snapshot}
                  changePeriod={setPeriod}
                  expanded={statisticsExpanded}
                  setExpanded={setStatisticsExpanded}
                />
              ) : null}
              {createOpen && (canCreateTask || taskCapabilityRevalidating) ? (
                <TaskCreateForm
                  snapshot={snapshot}
                  canCreateTask={canCreateTask}
                  onCreated={() => setCreateOpen(false)}
                />
              ) : null}
              {createOpen && canCreateKnowledge ? (
                <KnowledgeCreateForm onClose={() => setCreateOpen(false)} />
              ) : null}
              {updateTask.isError && !selected ? (
                <p className="module-error" role="alert">
                  {errorMessage(updateTask.error)}
                </p>
              ) : null}
            </>
          }
          filters={
            <div className="module-toolbar">
              {config.tabs.length > 1 ? (
                <Tabs
                  aria-label={`${config.title}分类`}
                  activeKey={tab}
                  onChange={(key) => {
                    setTab(key);
                    setDetailTab(config.details[0]);
                    updateSelection(null, true);
                  }}
                  classNames={{
                    header: "module-tabs-header",
                    item: "module-tab",
                  }}
                  tabBarGutter={16}
                  items={config.tabs.map((label) => ({ key: label, label }))}
                />
              ) : (
                <h2 className="module-toolbar-title">{config.tabs[0]}</h2>
              )}
              <div className="module-search">
                <Input
                  ref={searchRef}
                  aria-label="搜索记录"
                  type="search"
                  value={search}
                  onChange={(event) => {
                    setSearch(event.target.value);
                    updateSelection(null, true);
                  }}
                  placeholder={
                    module === "knowledge" ? "检索标题或制度正文" : "搜索名称、编号、状态"
                  }
                />
              </div>
            </div>
          }
        >
          {notice && records.length > 0 ? (
            <p className="module-note" role="status">
              {notice}
            </p>
          ) : null}
          <section className="module-list-panel" aria-label={`${config.title}记录`}>
            {requestedRecord !== null && !selected && !contextChanged && records.length > 0 ? (
              <p className="module-note" role="status">
                指定记录暂不可查看。
              </p>
            ) : null}
            <Table
              rowKey="id"
              dataSource={records}
              locale={{
                emptyText: (
                  <p role="status" className="module-empty">
                    {requestedRecord !== null && !selected
                      ? "指定记录暂不可查看。"
                      : (notice ?? emptyMessage)}
                  </p>
                ),
              }}
              pagination={
                records.length > 20
                  ? {
                      defaultPageSize: 20,
                      pageSizeOptions: [10, 20, 50],
                      showSizeChanger: true,
                    }
                  : false
              }
              size="small"
              tableLayout="fixed"
              columns={columns}
              classNames={{ header: { cell: "module-table-header" } }}
              rowClassName={(record) => (selected?.id === record.id ? "module-row-selected" : "")}
              onRow={(record) => ({
                onClick: (event) => {
                  if (
                    event.target instanceof Element &&
                    event.target.closest("a,button,input,label")
                  )
                    return;
                  selectRecord(record.id, event.currentTarget.querySelector(".module-record-open"));
                },
              })}
            />
          </section>
          <Drawer
            title={
              selected && !moduleRevalidating && !moduleRevalidationFailed ? (
                <h2 className="module-drawer-title">{selected.title}</h2>
              ) : undefined
            }
            placement="right"
            size={520}
            open={Boolean(selected && !moduleRevalidating && !moduleRevalidationFailed)}
            destroyOnHidden
            keyboard
            closable={{ placement: "end", "aria-label": "关闭记录详情" }}
            focusable={{ focusTriggerAfterClose: false }}
            onClose={closeDetails}
            afterOpenChange={(open) => {
              if (!open) restoreDetailsFocus();
            }}
            rootClassName="workbench-side-peek"
            classNames={{
              body: "module-drawer-body",
              mask: "workbench-side-peek-mask",
              wrapper: "workbench-side-peek-wrapper",
            }}
          >
            <section aria-label="所选记录详情">
              {selected && !moduleRevalidating && !moduleRevalidationFailed ? (
                <>
                  <header className="module-detail-head">
                    <div>
                      <span>{selected.subtitle}</span>
                    </div>
                    {selected.href ? (
                      <Button
                        aria-label={String(
                          module === "reports"
                            ? "打开报告"
                            : module === "evidence"
                              ? "读取材料原件"
                              : "打开关联记录",
                        )}
                        type={module === "reports" || module === "evidence" ? "primary" : "default"}
                        href={selected.href}
                        target={
                          module === "reports" || module === "evidence" ? "_blank" : undefined
                        }
                        rel={
                          module === "reports" || module === "evidence" ? "noreferrer" : undefined
                        }
                      >
                        {module === "reports"
                          ? "打开报告"
                          : module === "evidence"
                            ? "读取材料原件"
                            : "打开关联记录"}
                      </Button>
                    ) : null}
                  </header>
                  {selected.assignment ? (
                    <dl
                      className="workbench-record-summary"
                      aria-label={module === "tasks" ? "所选任务摘要" : "所选整改摘要"}
                    >
                      <div>
                        <dt>当前状态</dt>
                        <dd>{selected.statusDisplay.label}</dd>
                      </div>
                      <div>
                        <dt>负责人员</dt>
                        <dd>{selected.assignment.assignee}</dd>
                      </div>
                      <div>
                        <dt>处理期限</dt>
                        <dd>
                          {selected.assignment.dueAt === null
                            ? "未设期限"
                            : formatDateTime(selected.assignment.dueAt)}
                        </dd>
                      </div>
                      <div>
                        <dt>所属案件</dt>
                        <dd>{selected.subtitle}</dd>
                      </div>
                    </dl>
                  ) : null}
                  {updateTask.isError ? (
                    <p className="module-error" role="alert">
                      {errorMessage(updateTask.error)}
                    </p>
                  ) : null}
                  {selectedTask &&
                  selectedTask.status !== "completed" &&
                  selectedTask.can_complete === true &&
                  taskCapabilitySnapshotFresh ? (
                    <Button
                      aria-label={String(
                        updatedTaskId === selectedTask.id ? "正在保存" : "标记任务完成",
                      )}
                      type="primary"
                      className="module-complete-task"
                      htmlType="button"
                      disabled={updateTask.isPending}
                      onClick={() => completeTask(selectedTask)}
                    >
                      {updatedTaskId === selectedTask.id ? "正在保存" : "标记任务完成"}
                    </Button>
                  ) : null}
                  {selected.caseId && module === "remediation" ? (
                    <Button
                      aria-label={"进入案件整改与复核"}
                      type="primary"
                      className="module-complete-task"
                      href={`${caseHref(selected.caseId)}?${new URLSearchParams({ work_kind: "remediation", work_item: selected.id })}#case-remediation`}
                    >
                      进入案件整改与复核
                    </Button>
                  ) : null}
                  {selected.auditActor !== undefined && selected.updatedAt !== null ? (
                    <dl className="audit-event-summary" aria-label="所选审计事件摘要">
                      <div>
                        <dt>业务动作</dt>
                        <dd>{selected.title}</dd>
                      </div>
                      <div>
                        <dt>操作者</dt>
                        <dd>{selected.auditActor}</dd>
                      </div>
                      <div>
                        <dt>发生时间</dt>
                        <dd>
                          <time dateTime={selected.updatedAt}>
                            {formatDateTime(selected.updatedAt)}
                          </time>
                        </dd>
                      </div>
                      <div>
                        <dt>目标案件</dt>
                        <dd>{selected.subtitle}</dd>
                      </div>
                    </dl>
                  ) : null}
                  {module === "evidence" && tab === "完整性校验" ? null : (
                    <Tabs
                      aria-label="记录详情分类"
                      tabBarGutter={16}
                      activeKey={detailTab}
                      onChange={setDetailTab}
                      items={config.details.map((label) => ({
                        key: label,
                        label,
                      }))}
                    />
                  )}
                  {currentPanel ? (
                    <div
                      className={
                        module === "audit"
                          ? "module-detail-content audit-detail-card"
                          : "module-detail-content"
                      }
                    >
                      {module === "audit" ? (
                        <h3>{detailTab === "事件详情" ? "当前事项" : detailTab}</h3>
                      ) : null}
                      {module === "reports" && detailTab === "报告预览" && selected.caseId ? (
                        <FrozenReportPreview caseId={selected.caseId} reportId={selected.id} />
                      ) : null}
                      {module === "evidence" && detailTab === "原文预览" && selected.caseId ? (
                        <OriginalEvidencePreview
                          caseId={selected.caseId}
                          documentId={selected.id}
                          filename={selected.title}
                          mediaType={selected.mediaType ?? ""}
                        />
                      ) : null}
                      {module === "templates" &&
                      detailTab === "模板预览" &&
                      selected.templateFields ? (
                        <TemplateFieldPreview fields={selected.templateFields} />
                      ) : null}
                      {currentPanel.body !== null ? (
                        <p
                          className={
                            module === "knowledge" ? "module-knowledge-body" : "module-detail-note"
                          }
                        >
                          {currentPanel.body}
                        </p>
                      ) : null}
                      {currentPanel.fields.some((item) => !item.technical) ? (
                        <dl className="module-detail-fields">
                          {currentPanel.fields
                            .filter((item) => !item.technical)
                            .map((item) => (
                              <div key={item.label}>
                                <dt>{item.label}</dt>
                                <dd>{item.value}</dd>
                              </div>
                            ))}
                        </dl>
                      ) : null}
                      <TechnicalFieldGroup
                        fields={currentPanel.fields
                          .filter((item) => item.technical)
                          .map((item) => ({
                            label: item.label,
                            value: item.value,
                          }))}
                      />
                      {module === "reports" && detailTab === "版本与来源" && selected.caseId ? (
                        <div className="module-detail-links">
                          {projection.allRecords
                            .filter(
                              (record) =>
                                record.caseId === selected.caseId && record.id !== selected.id,
                            )
                            .map((record) => (
                              <Button
                                key={record.id}
                                type="link"
                                onClick={() => {
                                  setSearch("");
                                  selectRecord(record.id);
                                }}
                              >
                                查看{record.reference}
                              </Button>
                            ))}
                        </div>
                      ) : null}
                      {currentPanel.links.length > 0 ? (
                        <div className="module-detail-links">
                          {currentPanel.links.map((item) => (
                            <a
                              key={item.href}
                              href={item.href}
                              target={
                                module === "reports" || module === "evidence" ? "_blank" : undefined
                              }
                              rel={
                                module === "reports" || module === "evidence"
                                  ? "noreferrer"
                                  : undefined
                              }
                            >
                              {item.label}
                            </a>
                          ))}
                        </div>
                      ) : null}
                    </div>
                  ) : module === "knowledge" ? (
                    <p
                      className="module-empty"
                      role={
                        knowledge.isError || (knowledge.data && !knowledge.isFetching)
                          ? "alert"
                          : "status"
                      }
                    >
                      {knowledge.isFetching
                        ? "正在加载指定知识版本。"
                        : knowledge.isError
                          ? `知识版本详情没有加载：${errorMessage(knowledge.error)}`
                          : knowledge.data
                            ? "知识版本详情与所选版本不一致。"
                            : "知识版本详情没有返回。"}
                    </p>
                  ) : (
                    <p className="module-empty">暂无此类详情。</p>
                  )}
                  <TechnicalDetail
                    value={selected.reference ?? selected.knowledgeId ?? selected.id}
                    label="记录标识"
                  />
                </>
              ) : null}
            </section>
          </Drawer>
        </ListPage>
      </div>
      {moduleRevalidating ? (
        <PageStatus kind="loading" title={`正在加载${WORKBENCH_MODULES[module].title}`} />
      ) : null}
      {moduleRevalidationFailed ? (
        <PageStatus
          kind="error"
          title={
            session.isError
              ? `${WORKBENCH_MODULES[module].title}身份没有加载`
              : `${WORKBENCH_MODULES[module].title}没有加载`
          }
          detail={errorMessage(session.isError ? session.error : query.error)}
          action={
            <Button
              type="primary"
              htmlType="button"
              onClick={() => void (session.isError ? session.refetch() : query.refetch())}
            >
              重试
            </Button>
          }
        />
      ) : null}
    </>
  );
}
