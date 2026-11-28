// File metadata (manifest mirror):
// Purpose: Renders the authorized contract ledger and personal draft workspace, including scoped searches, saved views, CSV exports, legacy imports and contract lifecycle commands.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-01
// Updated: 2026-11-20
// Revision: r16
// Copyright: See LICENSE
// End file metadata.

import {
  Alert,
  Button,
  Checkbox,
  Empty,
  Input,
  InputNumber,
  Modal,
  Popover,
  Radio,
  Select,
  Table,
  Tabs,
  Tag,
} from "antd";
import { actorReadContextKey } from "../domain/actor-read-context";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useLocation } from "react-router";
import {
  ApiError,
  assertCommandContextCurrent,
  captureCommandContext,
  errorMessage,
} from "../api/http";
import {
  CONTRACT_LEDGER_COLUMNS,
  contractLedgerExportColumns,
  createContractDraft,
  createContractExport,
  downloadContractExport,
  emptyDraft,
  getContract,
  importLegacyContract,
  isMaskedRestricted,
  listMyContractDrafts,
  replaceContractDraft,
  type ContractDetail,
  type ContractDraftSummary,
  type ContractExportRequest,
  type ContractLedgerColumn,
  type ContractLedgerFilter,
  type ContractLedgerItem,
  type DraftContent,
  type DraftFunding,
  type DraftItem,
  type MaterialRef,
} from "../api/contracts";
import { queryKeys, useCaseDetail, useCases, useSession } from "../api/queries";
import {
  clearPendingMutationKey,
  idempotencyActorScope,
  pendingMutationKey,
} from "../api/idempotency";
import type { Actor } from "../api/types";
import { PageStatus } from "../components/page-status";
import { ListPage } from "../components/page-patterns";
import { StatusText } from "../components/status-text";
import { TechnicalDetail } from "../components/technical-detail";
import { ContractReferencesPanel } from "../components/contract-references-panel";
import { caseSelectPresentation } from "../components/case-select-presentation";
import { ContractSigningPanel } from "../components/contract-signing-panel";
import { ContractFulfillmentPanel } from "../components/contract-fulfillment-panel";
import { ContractReminderInbox } from "../components/contract-reminder-inbox";
import { ContractPaymentsPanel } from "../components/contract-payments-panel";
import { ContractAssetsPanel } from "../components/contract-assets-panel";
import { ContractLifecycleOverviewPanel } from "../components/contract-lifecycle-overview-panel";
import { ContractSourceCapabilityPanel } from "../components/contract-source-capability-panel";
import { formatDateTime } from "../domain/review";
import { compactTime } from "../domain/time";
import {
  useContractLedger,
  useContractSavedViews,
  useCreateContractSavedView,
  useDeleteContractSavedView,
  useReplaceContractSavedView,
} from "../features/contracts/queries";
import "./contracts-page.css";
import type { InputRef, TableColumnsType } from "antd";

const DRAFTING_PARTIES = [
  { value: "buyer", label: "采购方拟定" },
  { value: "supplier", label: "供应方拟定" },
  { value: "joint", label: "双方共同拟定" },
  { value: "other", label: "其他（备注说明）" },
];

const SETTLEMENT_MODES = [
  { value: "fixed_total_price", label: "固定总价" },
  { value: "framework", label: "框架协议" },
  { value: "by_quantity", label: "按量结算" },
];

function newId(): string {
  return crypto.randomUUID();
}

function optionalText(value: string): string | undefined {
  const trimmed = value.trim();
  return trimmed === "" ? undefined : trimmed;
}

function actorScope(actor: Actor | null): string {
  return actorReadContextKey(actor);
}
function fullActorScope(actor: Actor | null): string {
  return actorReadContextKey(actor);
}

function emptyItem(): DraftItem {
  return { item_id: newId() };
}

function emptyFunding(): DraftFunding {
  return {};
}

function amountLabel(amount: string | null, currency: string | null): string {
  if (amount === null || currency === null) return "金额未知";
  return `${currency} ${amount}`;
}

function groupedLedgerAmount(amount: string): string {
  const decimal = /^([+-]?)(\d+)(\.\d+)?$/.exec(amount);
  if (!decimal) return amount;
  const [, sign, digits, fraction] = decimal;
  return `${sign}${digits!.replace(/\B(?=(?:\d{3})+(?!\d))/g, ",")}${fraction ?? ""}`;
}

const DRAFT_CLASSIFICATIONS = ["支出类合同", "收入类合同", "收支双向合同", "无金额框架协议"];
const DRAFT_CATEGORIES = [
  "ICT 与信息化采购",
  "通信与网络工程",
  "维保与技术服务",
  "云网与专线服务",
  "综合行政采购",
  "其他类别",
];
const DRAFT_GRADES = ["重大合同", "重点合同", "一般合同", "标准制式合同"];
const ALL_LEDGER_EXPORT_COLUMNS = contractLedgerExportColumns(
  CONTRACT_LEDGER_COLUMNS.map(({ key }) => key),
);

function withLegacyOption(options: readonly string[], value: string | null | undefined) {
  const values = value && !options.includes(value) ? [...options, value] : options;
  return values.map((item) => ({ label: item, value: item }));
}

type ExportMode = "visible" | "all";

const CONTRACT_FORM_SECTIONS = [
  { key: "basic", label: "合同基本信息" },
  { key: "parties", label: "相关方与标的" },
  { key: "funding", label: "资金与付款" },
  { key: "materials", label: "材料与核对" },
] as const;
type ContractFormSection = (typeof CONTRACT_FORM_SECTIONS)[number]["key"];

function contractErrorSection(text: string): ContractFormSection | null {
  if (/资金|付款|金额|预付款|币种/.test(text)) return "funding";
  if (/当事方|相关方|标的|对方|供应方/.test(text)) return "parties";
  if (/材料|核对|摘要/.test(text)) return "materials";
  if (/名称|编号|类型|分类|类别|等级|期限|日期/.test(text)) return "basic";
  return null;
}

const CONTRACT_STATE_OPTIONS = [
  { value: "draft", label: "草稿" },
  { value: "ready_to_sign", label: "待签署" },
  { value: "registered", label: "已登记" },
  { value: "performing", label: "履约中" },
  { value: "closed", label: "已关闭" },
  { value: "terminated", label: "已终止" },
  { value: "external_observed", label: "外部来源已观测" },
];

const WORKFLOW_STATE_OPTIONS = [
  { value: "not_started", label: "当前无进行中会签" },
  { value: "in_review", label: "会签中" },
];

const WORKFLOW_DISPLAY_OPTIONS = [
  ...WORKFLOW_STATE_OPTIONS,
  { value: "external_observed", label: "外部来源已观测" },
];

const AUTHORITY_MODE_OPTIONS = [
  { value: "native", label: "本地登记" },
  { value: "external", label: "外部来源" },
];

const VALIDITY_STATE_OPTIONS = [
  { value: "active", label: "有效" },
  { value: "voided", label: "已作废" },
];

const LEDGER_COLUMN_OPTIONS = CONTRACT_LEDGER_COLUMNS.map((column) => ({
  value: column.key,
  label: column.label,
}));

const LEDGER_DEFAULT_COLUMNS: ContractLedgerColumn[] = [
  "contract_name",
  "contract_number",
  "supplier_name",
  "amount",
  "currency",
  "contract_state",
  "workflow_state",
  "updated_at",
];

type LedgerSearchField = "text" | "supplier_name";
const LEDGER_SEARCH_FIELDS = [
  { value: "text", label: "名称或编号" },
  { value: "supplier_name", label: "供应商" },
] as const;

function LedgerTool({
  label,
  accessibleName,
  children,
  disabled,
}: {
  label: string;
  accessibleName: string;
  children: ReactNode;
  disabled: boolean;
}) {
  const [open, setOpen] = useState(false);
  return (
    <div
      className="contracts-ledger-tool"
      onKeyDown={(event) => {
        if (event.key !== "Escape" || !open || event.defaultPrevented) return;
        setOpen(false);
        event.currentTarget.querySelector("button")?.focus();
      }}
    >
      <Popover
        trigger="click"
        placement="bottomRight"
        open={open}
        onOpenChange={setOpen}
        getPopupContainer={(trigger) => trigger.parentElement ?? document.body}
        content={
          <div role="dialog" aria-label={accessibleName}>
            {children}
          </div>
        }
      >
        <Button aria-haspopup="dialog" aria-expanded={open} disabled={disabled}>
          {label}
        </Button>
      </Popover>
    </div>
  );
}

function stateLabel(state: string): string {
  return enumLabel(state, CONTRACT_STATE_OPTIONS);
}

function enumLabel(value: string, options: { value: string; label: string }[]): string {
  const known = options.find((option) => option.value === value);
  if (known) return known.label;
  return value === "" ? "未记录" : "待核对";
}

function unknownEnumDetail(
  value: string,
  options: { value: string; label: string }[],
  label: string,
): ReactNode {
  if (value === "" || options.some((option) => option.value === value)) return null;
  return <TechnicalDetail value={value} label={label} />;
}

function enumPresentation(
  value: string,
  options: { value: string; label: string }[],
  detailLabel: string,
): ReactNode {
  return (
    <>
      {enumLabel(value, options)} {unknownEnumDetail(value, options, detailLabel)}
    </>
  );
}

function ledgerCellValue(item: ContractLedgerItem, column: ContractLedgerColumn): ReactNode {
  switch (column) {
    case "contract_number":
      return item.number ?? "—";
    case "contract_name":
      return item.name || "未命名合同";
    case "authority_mode":
      return enumPresentation(item.authority_mode, AUTHORITY_MODE_OPTIONS, "来源类型技术详情");
    case "supplier_name":
      return item.supplier_name ?? "—";
    case "amount":
      return item.amount === null ? "未知" : groupedLedgerAmount(item.amount);
    case "currency":
      return item.currency ?? "—";
    case "department_id":
      return item.department_id ?? "—";
    case "project_type":
      return item.project_type ?? "—";
    case "procurement_method":
      return item.procurement_method ?? "—";
    case "contract_state":
      return (
        <>
          <StatusText
            tone={
              item.contract_state === "registered"
                ? "good"
                : item.contract_state === "performing"
                  ? "progress"
                  : item.contract_state === "ready_to_sign"
                    ? "attention"
                    : item.contract_state === "terminated"
                      ? "bad"
                      : "neutral"
            }
          >
            {stateLabel(item.contract_state)}
          </StatusText>
          {unknownEnumDetail(item.contract_state, CONTRACT_STATE_OPTIONS, "合同状态技术详情")}
        </>
      );
    case "workflow_state":
      return (
        <>
          <StatusText tone={item.workflow_state === "in_review" ? "progress" : "neutral"}>
            {enumLabel(item.workflow_state, WORKFLOW_DISPLAY_OPTIONS)}
          </StatusText>
          {unknownEnumDetail(item.workflow_state, WORKFLOW_DISPLAY_OPTIONS, "会签状态技术详情")}
        </>
      );
    case "signing_date":
      return item.signing_date ?? "—";
    case "source_system":
      return item.source_system ?? "—";
    case "created_at":
      return formatDateTime(item.created_at);
    case "updated_at":
      return compactTime(item.updated_at);
  }
}

function ledgerDateInput(value: string | undefined): string {
  return value === undefined ? "" : value.slice(0, 10);
}

function ledgerDayToIso(day: string): string | undefined {
  return day === "" ? undefined : new Date(`${day}T00:00:00.000Z`).toISOString();
}

function saveDownload(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = filename;
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 0);
}

export function ContractsPage() {
  const queryClient = useQueryClient();
  const location = useLocation();
  const session = useSession();
  const actor = session.data ?? null;
  const scope = actorScope(actor);
  const drafts = useQuery({
    queryKey: queryKeys.contractDrafts(scope),
    queryFn: ({ signal }) => listMyContractDrafts(signal),
    enabled: actor !== null,
  });
  const routeText = new URLSearchParams(location.search).get("q")?.trim() || undefined;
  const previousRouteText = useRef(routeText);
  const [ledgerForm, setLedgerForm] = useState<ContractLedgerFilter>({ text: routeText });
  const [ledgerFilter, setLedgerFilter] = useState<ContractLedgerFilter>({ text: routeText });
  const [ledgerColumns, setLedgerColumns] = useState<ContractLedgerColumn[]>([
    ...LEDGER_DEFAULT_COLUMNS,
  ]);
  const [searchField, setSearchField] = useState<LedgerSearchField>("text");
  const [selectedViewId, setSelectedViewId] = useState<string | null>(null);
  const [selectedViewVersion, setSelectedViewVersion] = useState<number | null>(null);
  const [viewName, setViewName] = useState("");
  const [viewMessage, setViewMessage] = useState<string | null>(null);
  const [viewSaving, setViewSaving] = useState(false);
  const [exporting, setExporting] = useState(false);
  const [exportScope, setExportScope] = useState<string | null>(null);
  const [exportMode, setExportMode] = useState<ExportMode>("visible");
  const [exportError, setExportError] = useState<string | null>(null);
  const [exportReceipt, setExportReceipt] = useState<{
    scope: string;
    fileName: string;
    rows: number;
    at: string;
  } | null>(null);
  const ledger = useContractLedger(ledgerFilter, scope, actor !== null);
  const savedViews = useContractSavedViews(scope, actor !== null);
  const createSavedView = useCreateContractSavedView();
  const replaceSavedView = useReplaceContractSavedView();
  const deleteSavedView = useDeleteContractSavedView();

  const [contractID, setContractID] = useState<string | null>(null);
  const editorIdentityRef = useRef({ contractID: null as string | null, actorScope: "" });
  const currentActorScope = fullActorScope(actor);
  editorIdentityRef.current = { contractID, actorScope: currentActorScope };
  const [contractDetail, setContractDetail] = useState<ContractDetail | null>(null);
  const [detailActorScope, setDetailActorScope] = useState("");
  const [rowVersion, setRowVersion] = useState<number | null>(null);
  const [draft, setDraft] = useState<DraftContent>(emptyDraft);
  const [loaded, setLoaded] = useState<DraftContent>(emptyDraft);
  const [allowed, setAllowed] = useState<string[]>([]);
  const [warnings, setWarnings] = useState<string[]>([]);
  const [sourceLabel, setSourceLabel] = useState<string | null>(null);
  const [message, setMessage] = useState<{
    kind: "saved" | "error" | "conflict";
    text: string;
  } | null>(null);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [importOpen, setImportOpen] = useState(false);
  const [workspaceTab, setWorkspaceTab] = useState<"ledger" | "drafts">("ledger");
  const draftName = useRef<InputRef>(null);
  const [draftFocusRequest, setDraftFocusRequest] = useState(0);
  useEffect(() => {
    if (!draftFocusRequest || workspaceTab !== "drafts") return;
    const frame = requestAnimationFrame(() => {
      draftName.current?.focus();
      setDraftFocusRequest(0);
    });
    return () => cancelAnimationFrame(frame);
  }, [draftFocusRequest, workspaceTab]);
  useEffect(() => {
    if (!routeText && !previousRouteText.current) return;
    previousRouteText.current = routeText;
    setSearchField("text");
    setLedgerForm((current) => ({ ...current, text: routeText, supplier_name: undefined }));
    setLedgerFilter((current) => ({ ...current, text: routeText, supplier_name: undefined }));
    setSelectedViewId(null);
    setSelectedViewVersion(null);
    setWorkspaceTab("ledger");
  }, [location.key, routeText]);
  const [formSection, setFormSection] = useState<ContractFormSection>("basic");
  const [errorSection, setErrorSection] = useState<ContractFormSection | null>(null);
  const errorSummary = useRef<HTMLDivElement>(null);
  const nextSection =
    CONTRACT_FORM_SECTIONS[CONTRACT_FORM_SECTIONS.findIndex(({ key }) => key === formSection) + 1];

  useEffect(() => {
    if (message?.kind !== "error" || workspaceTab !== "drafts") return;
    const frame = requestAnimationFrame(() => {
      errorSummary.current?.focus({ preventScroll: true });
      errorSummary.current?.scrollIntoView?.({ block: "nearest" });
    });
    return () => cancelAnimationFrame(frame);
  }, [message, workspaceTab]);

  function focusSection(section: ContractFormSection) {
    setFormSection(section);
    requestAnimationFrame(() => {
      const panel = document.getElementById(`contract-draft-panel-${section}`);
      panel?.focus({ preventScroll: true });
      panel?.scrollIntoView?.({ block: "nearest" });
    });
  }

  const dirty = useMemo(() => JSON.stringify(draft) !== JSON.stringify(loaded), [draft, loaded]);
  const isEditableDraft = contractID === null || contractDetail?.summary.contract_state === "draft";
  const canSave = contractID === null || (isEditableDraft && allowed.includes("replace_draft"));
  const readOnly = contractID !== null && (!isEditableDraft || !allowed.includes("replace_draft"));

  useEffect(() => {
    if (!dirty) return;
    function warn(event: BeforeUnloadEvent) {
      event.preventDefault();
      event.returnValue = "";
    }
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty]);

  function resetEditor(detail: ContractDetail | null) {
    if (detail === null) {
      setContractDetail(null);
      setDetailActorScope("");
      setContractID(null);
      setRowVersion(null);
      setDraft(emptyDraft());
      setLoaded(emptyDraft());
      setAllowed([]);
      setWarnings([]);
      setSourceLabel(null);
      setFormSection("basic");
      setErrorSection(null);
      return;
    }
    const next = detail.draft ?? emptyDraft();
    setContractDetail(detail);
    setDetailActorScope(currentActorScope);
    setContractID(detail.summary.contract_id);
    setRowVersion(detail.summary.row_version);
    setDraft(next);
    setLoaded(next);
    setAllowed(detail.allowed_commands);
    setWarnings(detail.warnings);
    setFormSection("basic");
    setErrorSection(null);
    setSourceLabel(
      detail.source_ref === undefined
        ? null
        : [
            detail.source_ref.system,
            detail.source_ref.id,
            detail.source_ref.source_version ? `版本 ${detail.source_ref.source_version}` : null,
          ]
            .filter((part): part is string => part !== null)
            .join(" · "),
    );
  }

  useEffect(() => {
    if (contractDetail === null || detailActorScope === currentActorScope) return;
    resetEditor(null);
    setMessage({
      kind: "error",
      text: "登录身份已变化，旧合同详情已清除。请重新选择合同。",
    });
  }, [contractDetail, currentActorScope, detailActorScope, resetEditor]);

  function invalidateSourceAccess(expectedContractId: string, expectedActorScope: string) {
    const current = editorIdentityRef.current;
    if (current.contractID !== expectedContractId || current.actorScope !== expectedActorScope)
      return;
    resetEditor(null);
    queryClient.setQueryData<ContractDraftSummary[]>(queryKeys.contractDrafts(scope), (current) =>
      current?.filter((item) => item.contract_id !== expectedContractId),
    );
    setMessage({
      kind: "error",
      text: "合同来源或查看授权已变化，当前详情已清除。请重新选择合同。",
    });
  }

  async function refreshContractAfterFact(expectedContractID: string, expectedActorScope: string) {
    let latest: ContractDetail;
    try {
      latest = await getContract(expectedContractID);
    } catch (caught) {
      const current = editorIdentityRef.current;
      if (current.contractID === expectedContractID && current.actorScope === expectedActorScope)
        resetEditor(null);
      throw caught;
    }
    const current = editorIdentityRef.current;
    if (current.contractID === expectedContractID && current.actorScope === expectedActorScope)
      resetEditor(latest);
  }

  async function openDraft(id: string) {
    await openContractDetail(id);
  }

  async function openContractDetail(id: string) {
    if (dirty) {
      const discard = await confirmDiscard();
      if (!discard) return;
    }
    setLoading(true);
    setMessage(null);
    try {
      resetEditor(await getContract(id));
      setWorkspaceTab("drafts");
    } catch (error) {
      setMessage({ kind: "error", text: errorMessage(error) });
    } finally {
      setLoading(false);
    }
  }

  function confirmDiscard(): Promise<boolean> {
    // The project's TS lib target predates Promise.withResolvers, so the
    // executor form is the only available construction here.
    return new Promise((resolve) => {
      Modal.confirm({
        title: "当前草稿有未保存的修改",
        content: "切换后会丢失本页尚未保存的内容。",
        okText: "放弃并切换",
        cancelText: "留在本页",
        onOk: () => resolve(true),
        onCancel: () => resolve(false),
      });
    });
  }

  async function startNew() {
    if (dirty) {
      const discard = await confirmDiscard();
      if (!discard) return;
    }
    resetEditor(null);
    setMessage(null);
    setWorkspaceTab("drafts");
    setDraftFocusRequest((count) => count + 1);
  }

  function update(patch: Partial<DraftContent["contract"]>) {
    setDraft((current) => ({ ...current, contract: { ...current.contract, ...patch } }));
  }

  function updateSupplier(patch: NonNullable<DraftContent["supplier"]>) {
    setDraft((current) => ({ ...current, supplier: { ...current.supplier, ...patch } }));
  }

  async function save() {
    if (actor === null || saving || !canSave) return;
    setSaving(true);
    setMessage(null);
    setErrorSection(null);
    const operation = contractID === null ? "clm-create-draft" : "clm-replace-draft";
    const target = contractID ?? "new";
    try {
      const pending = await pendingMutationKey(operation, idempotencyActorScope(actor), target, {
        rowVersion,
        draft,
      });
      try {
        const detail =
          contractID === null
            ? await createContractDraft(draft, pending.key)
            : await replaceContractDraft(contractID, rowVersion ?? 1, draft, pending.key);
        clearPendingMutationKey(pending.storageKey);
        resetEditor(detail);
        setMessage({ kind: "saved", text: `已保存于 ${new Date().toLocaleTimeString()}` });
        void queryClient.invalidateQueries({ queryKey: queryKeys.contractDraftsPrefix });
      } catch (error) {
        if (error instanceof ApiError && error.status === 409) {
          setMessage({
            kind: "conflict",
            text: "服务端已有更新的内容。请先刷新查看最新版本；本页输入仍保留，未覆盖他人修改。",
          });
        } else {
          const text = errorMessage(error);
          const section = contractErrorSection(text);
          setErrorSection(section);
          if (section !== null) setFormSection(section);
          setMessage({ kind: "error", text });
        }
      }
    } finally {
      setSaving(false);
    }
  }

  function updateLedgerForm(key: keyof ContractLedgerFilter, value: string) {
    setLedgerForm((current) => ({
      ...current,
      [key]: value.trim() === "" ? undefined : value,
    }));
  }

  function applyLedgerForm() {
    setLedgerFilter({ ...ledgerForm });
    setSelectedViewId(null);
    setSelectedViewVersion(null);
    setViewMessage(null);
  }

  function applySearch(text: string) {
    const search = { [searchField]: text.trim() || undefined };
    setLedgerForm((current) => ({ ...current, ...search }));
    setLedgerFilter((current) => ({ ...current, ...search }));
    setSelectedViewId(null);
    setSelectedViewVersion(null);
    setViewMessage(null);
  }

  function resetLedgerForm() {
    setLedgerForm({});
    setLedgerFilter({});
    setSelectedViewId(null);
    setSelectedViewVersion(null);
    setViewName("");
    setViewMessage(null);
    setExportError(null);
  }

  function applySavedView(viewId: string) {
    const view = (savedViews.data ?? []).find((item) => item.view_id === viewId);
    if (view === undefined) return;
    setSelectedViewId(view.view_id);
    setSelectedViewVersion(view.row_version);
    setViewName(view.name);
    setSearchField(!view.filter.text && view.filter.supplier_name ? "supplier_name" : "text");
    setLedgerForm(view.filter);
    setLedgerFilter(view.filter);
    setLedgerColumns(view.columns.length === 0 ? [...LEDGER_DEFAULT_COLUMNS] : view.columns);
    setViewMessage(null);
  }

  async function saveLedgerView() {
    const name = viewName.trim();
    if (name === "") {
      setViewMessage("请先填写视图名称");
      return;
    }
    setViewSaving(true);
    setViewMessage(null);
    try {
      if (selectedViewId !== null && selectedViewVersion !== null) {
        const updated = await replaceSavedView.mutateAsync({
          viewId: selectedViewId,
          expectedRowVersion: selectedViewVersion,
          name,
          filter: ledgerFilter,
          columns: ledgerColumns,
        });
        setSelectedViewVersion(updated.row_version);
        setLedgerColumns(
          updated.columns.length === 0 ? [...LEDGER_DEFAULT_COLUMNS] : updated.columns,
        );
        setViewMessage("视图已更新");
      } else {
        const created = await createSavedView.mutateAsync({
          name,
          filter: ledgerFilter,
          columns: ledgerColumns,
        });
        setSelectedViewId(created.view_id);
        setSelectedViewVersion(created.row_version);
        setLedgerColumns(
          created.columns.length === 0 ? [...LEDGER_DEFAULT_COLUMNS] : created.columns,
        );
        setViewMessage("视图已保存");
      }
    } catch (error) {
      setViewMessage(errorMessage(error));
    } finally {
      setViewSaving(false);
    }
  }

  function confirmDeleteLedgerView(): Promise<boolean> {
    return new Promise((resolve) => {
      Modal.confirm({
        title: "删除这个台账视图？",
        content: "只删除个人筛选与列设置，不会删除任何合同。",
        okText: "删除视图",
        cancelText: "取消",
        onOk: () => resolve(true),
        onCancel: () => resolve(false),
      });
    });
  }

  async function deleteLedgerView() {
    if (selectedViewId === null || selectedViewVersion === null) return;
    if (!(await confirmDeleteLedgerView())) return;
    try {
      await deleteSavedView.mutateAsync({
        viewId: selectedViewId,
        expectedRowVersion: selectedViewVersion,
      });
      setSelectedViewId(null);
      setSelectedViewVersion(null);
      setViewName("");
      setViewMessage("视图已删除");
    } catch (error) {
      setViewMessage(errorMessage(error));
    }
  }

  async function exportLedger() {
    if (actor === null || exporting || exportScope !== currentActorScope) return;
    setExporting(true);
    setExportError(null);
    try {
      const commandContext = captureCommandContext(actor);
      const payload: ContractExportRequest = {
        filter: ledgerFilter,
        columns:
          exportMode === "all"
            ? ALL_LEDGER_EXPORT_COLUMNS
            : contractLedgerExportColumns(ledgerColumns),
        format: "csv",
      };
      if (!payload.columns.length) return;
      const pending = await pendingMutationKey(
        "clm-contract-export",
        idempotencyActorScope(actor),
        "ledger",
        payload,
        commandContext,
      );
      const created = await createContractExport(payload, pending.key);
      const blob = await downloadContractExport(created.export_id, commandContext);
      clearPendingMutationKey(pending.storageKey);
      assertCommandContextCurrent(commandContext);
      const fileName = `contracts-${created.export_id}.csv`;
      saveDownload(blob, fileName);
      setExportReceipt({
        scope: currentActorScope,
        fileName,
        rows: created.row_count,
        at: new Date().toISOString(),
      });
    } catch (error) {
      if (editorIdentityRef.current.actorScope === currentActorScope)
        setExportError(errorMessage(error));
    } finally {
      setExporting(false);
    }
  }

  const draftsData = drafts.data ?? [];
  const ledgerItems = useMemo(
    () => ledger.data?.pages.flatMap((page) => page.items) ?? [],
    [ledger.data],
  );
  const hasIdentity =
    ledgerColumns.includes("contract_name") || ledgerColumns.includes("contract_number");
  const firstIdentity = ledgerColumns.find(
    (column) => column === "contract_name" || column === "contract_number",
  );
  const hasName = ledgerColumns.includes("contract_name");
  const hasNumber = ledgerColumns.includes("contract_number");
  const showAmountWithCurrency =
    ledgerColumns.includes("amount") && ledgerColumns.includes("currency");
  const firstAmount = ledgerColumns.find((column) => column === "amount" || column === "currency");
  const columns: TableColumnsType<ContractLedgerItem> = ledgerColumns.flatMap(
    (column): TableColumnsType<ContractLedgerItem> => {
      if (column === "contract_name" || column === "contract_number") {
        if (column !== firstIdentity) return [];
        return [
          {
            key: column,
            title: hasName && hasNumber ? "合同名称与编号" : hasName ? "合同名称" : "合同编号",
            render: (_: unknown, item: ContractLedgerItem) => {
              const name = item.name?.trim() || "未命名合同";
              const label = hasName ? name : (item.number ?? "查看详情");
              return (
                <div className="contracts-ledger-identity">
                  <Button
                    type="link"
                    className="contracts-ledger-detail"
                    disabled={loading}
                    aria-label={`查看合同详情：${hasName ? name : (item.number ?? "未编号合同")}`}
                    onClick={() => void openContractDetail(item.contract_id)}
                  >
                    {label}
                  </Button>
                  {hasName && hasNumber && item.number ? (
                    <div className="meta">{item.number}</div>
                  ) : null}
                </div>
              );
            },
          },
        ];
      }
      if (showAmountWithCurrency && (column === "amount" || column === "currency")) {
        if (column !== firstAmount) return [];
        return [
          {
            key: column,
            title: "合同金额",
            width: 156,
            align: "right",
            className: "contracts-ledger-amount",
            render: (_: unknown, item: ContractLedgerItem) =>
              item.amount === null
                ? "—"
                : [item.currency, groupedLedgerAmount(item.amount)].filter(Boolean).join(" "),
          },
        ];
      }
      const title =
        column === "supplier_name"
          ? "对方主体"
          : column === "contract_state"
            ? "状态"
            : column === "workflow_state"
              ? "会签"
              : LEDGER_COLUMN_OPTIONS.find((option) => option.value === column)?.label;
      const width = column === "supplier_name" ? 220 : column === "updated_at" ? 132 : 122;
      return [
        {
          key: column,
          title,
          width,
          align: column === "amount" ? "right" : undefined,
          className: column === "amount" ? "contracts-ledger-amount" : undefined,
          render: (_: unknown, item: ContractLedgerItem) => ledgerCellValue(item, column),
        },
      ];
    },
  );
  if (!hasIdentity) {
    columns.push({
      key: "detail",
      title: "操作",
      width: 100,
      render: (_: unknown, item: ContractLedgerItem) => (
        <Button
          type="link"
          disabled={loading}
          onClick={() => void openContractDetail(item.contract_id)}
        >
          查看详情
        </Button>
      ),
    });
  }
  const activeLedgerFilters = Object.values(ledgerFilter).filter(
    (value) => value !== undefined && value !== "",
  ).length;

  const lifecycleOverview =
    contractID !== null && contractDetail !== null ? (
      <ContractLifecycleOverviewPanel
        key={`${contractID}-lifecycle-${currentActorScope}`}
        detail={contractDetail}
        actor={actor}
        onAccessDenied={() =>
          invalidateSourceAccess(contractDetail.summary.contract_id, currentActorScope)
        }
      />
    ) : null;

  return (
    <ListPage
      className="contracts-page"
      standaloneSurface={false}
      title="合同台账"
      beforeFilters={
        workspaceTab === "ledger" ? (
          <ContractReminderInbox
            actor={actor}
            contracts={ledgerItems}
            onOpenContract={openContractDetail}
          />
        ) : undefined
      }
      actions={
        <div className="contracts-page-actions">
          <Button onClick={() => setImportOpen(true)} disabled={actor === null}>
            导入存量合同
          </Button>
          <Button
            type={workspaceTab === "drafts" && canSave && dirty ? "default" : "primary"}
            onClick={() => void startNew()}
            disabled={actor === null}
          >
            新建合同草稿
          </Button>
        </div>
      }
    >
      <Tabs
        activeKey={workspaceTab}
        onChange={(key) => {
          if (key === "ledger" || key === "drafts") setWorkspaceTab(key);
        }}
        destroyOnHidden={false}
        classNames={{ header: "contracts-workspace-header", item: "contracts-workspace-tab" }}
        tabBarGutter={16}
        tabBarExtraContent={
          workspaceTab === "ledger" ? (
            <div className="contracts-ledger-toolbar" aria-label="合同台账工具">
              <Select<LedgerSearchField>
                aria-label="搜索范围"
                className="contracts-search-scope"
                value={searchField}
                onChange={setSearchField}
                options={LEDGER_SEARCH_FIELDS.map((option) => ({ ...option }))}
              />
              <Input.Search
                aria-label="搜索合同"
                placeholder={searchField === "text" ? "搜索名称或编号" : "搜索供应商"}
                value={ledgerForm[searchField] ?? ""}
                onChange={(event) => updateLedgerForm(searchField, event.target.value)}
                onSearch={applySearch}
                maxLength={200}
                allowClear
                className="contracts-ledger-search"
              />
              <LedgerTool
                label={activeLedgerFilters ? `筛选 (${activeLedgerFilters})` : "筛选"}
                accessibleName="合同台账筛选"
                disabled={actor === null}
              >
                {ledgerForm.text && ledgerForm.supplier_name ? (
                  <p className="meta">同时匹配名称或编号和供应商。</p>
                ) : null}
                <div className="contracts-ledger-filters">
                  <label className="field">
                    合同名称或编号
                    <Input
                      value={ledgerForm.text ?? ""}
                      maxLength={200}
                      onChange={(event) => updateLedgerForm("text", event.target.value)}
                      onPressEnter={applyLedgerForm}
                    />
                  </label>
                  <label className="field">
                    供应商
                    <Input
                      value={ledgerForm.supplier_name ?? ""}
                      maxLength={200}
                      onChange={(event) => updateLedgerForm("supplier_name", event.target.value)}
                      onPressEnter={applyLedgerForm}
                    />
                  </label>
                  <label className="field">
                    合同状态
                    <Select
                      value={ledgerForm.contract_state ?? undefined}
                      allowClear
                      placeholder="全部状态"
                      options={CONTRACT_STATE_OPTIONS}
                      onChange={(value) => updateLedgerForm("contract_state", value ?? "")}
                    />
                  </label>
                  <label className="field">
                    申请部门
                    <Input
                      value={ledgerForm.department_id ?? ""}
                      maxLength={100}
                      onChange={(event) => updateLedgerForm("department_id", event.target.value)}
                      onPressEnter={applyLedgerForm}
                    />
                  </label>
                  <label className="field">
                    会签状态
                    <Select
                      value={ledgerForm.workflow_state ?? undefined}
                      allowClear
                      placeholder="全部会签状态"
                      options={WORKFLOW_STATE_OPTIONS}
                      onChange={(value) => updateLedgerForm("workflow_state", value ?? "")}
                    />
                  </label>
                  <label className="field">
                    来源类型
                    <Select
                      value={ledgerForm.authority_mode ?? undefined}
                      allowClear
                      placeholder="全部来源类型"
                      options={AUTHORITY_MODE_OPTIONS}
                      onChange={(value) => updateLedgerForm("authority_mode", value ?? "")}
                    />
                  </label>
                </div>
                <details className="contracts-ledger-advanced">
                  <summary>更多条件</summary>
                  <div className="contracts-ledger-filters">
                    <label className="field">
                      有效性
                      <Select
                        value={ledgerForm.validity_state ?? undefined}
                        allowClear
                        placeholder="全部"
                        options={VALIDITY_STATE_OPTIONS}
                        onChange={(value) => updateLedgerForm("validity_state", value ?? "")}
                      />
                    </label>
                    <label className="field">
                      项目类型
                      <Input
                        value={ledgerForm.project_type ?? ""}
                        maxLength={100}
                        onChange={(event) => updateLedgerForm("project_type", event.target.value)}
                      />
                    </label>
                    <label className="field">
                      采购方式
                      <Input
                        value={ledgerForm.procurement_method ?? ""}
                        maxLength={100}
                        onChange={(event) =>
                          updateLedgerForm("procurement_method", event.target.value)
                        }
                      />
                    </label>
                    <label className="field">
                      金额下限
                      <Input
                        value={ledgerForm.amount_min ?? ""}
                        placeholder="0.00"
                        inputMode="decimal"
                        onChange={(event) => updateLedgerForm("amount_min", event.target.value)}
                      />
                    </label>
                    <label className="field">
                      金额上限
                      <Input
                        value={ledgerForm.amount_max ?? ""}
                        placeholder="0.00"
                        inputMode="decimal"
                        onChange={(event) => updateLedgerForm("amount_max", event.target.value)}
                      />
                    </label>
                    <label className="field">
                      签订日期从
                      <Input
                        type="date"
                        value={ledgerDateInput(ledgerForm.signing_date_from)}
                        onChange={(event) =>
                          updateLedgerForm("signing_date_from", event.target.value)
                        }
                      />
                    </label>
                    <label className="field">
                      签订日期至
                      <Input
                        type="date"
                        value={ledgerDateInput(ledgerForm.signing_date_to)}
                        onChange={(event) =>
                          updateLedgerForm("signing_date_to", event.target.value)
                        }
                      />
                    </label>
                    <label className="field">
                      创建日期从
                      <Input
                        type="date"
                        value={ledgerDateInput(ledgerForm.created_from)}
                        onChange={(event) =>
                          updateLedgerForm("created_from", ledgerDayToIso(event.target.value) ?? "")
                        }
                      />
                    </label>
                    <label className="field">
                      创建日期至
                      <Input
                        type="date"
                        value={ledgerDateInput(ledgerForm.created_to)}
                        onChange={(event) =>
                          updateLedgerForm("created_to", ledgerDayToIso(event.target.value) ?? "")
                        }
                      />
                    </label>
                  </div>
                </details>
                <div className="contracts-ledger-filter-actions">
                  <Button onClick={applyLedgerForm}>查询</Button>
                  <Button onClick={resetLedgerForm}>重置</Button>
                </div>
              </LedgerTool>
              <LedgerTool label="字段" accessibleName="显示字段" disabled={actor === null}>
                <div className="contracts-ledger-field-menu">
                  {LEDGER_COLUMN_OPTIONS.map(({ value, label }) => (
                    <Checkbox
                      key={value}
                      checked={ledgerColumns.includes(value)}
                      onChange={(event) =>
                        setLedgerColumns((current) =>
                          event.target.checked
                            ? [...current, value]
                            : current.filter((column) => column !== value),
                        )
                      }
                    >
                      {label}
                    </Checkbox>
                  ))}
                </div>
              </LedgerTool>
              <LedgerTool label="视图" accessibleName="已保存视图" disabled={actor === null}>
                <div className="contracts-ledger-view-menu">
                  <Select
                    value={selectedViewId ?? undefined}
                    allowClear
                    aria-label="应用已保存视图"
                    placeholder="应用已保存视图"
                    options={(savedViews.data ?? []).map((view) => ({
                      value: view.view_id,
                      label: view.name,
                    }))}
                    onChange={(value) => {
                      if (typeof value === "string") applySavedView(value);
                      else {
                        setSelectedViewId(null);
                        setSelectedViewVersion(null);
                        setViewName("");
                      }
                    }}
                    className="contracts-ledger-view-select"
                  />
                  <Input
                    value={viewName}
                    maxLength={60}
                    placeholder="视图名称（最多 60 字）"
                    onChange={(event) => setViewName(event.target.value)}
                    className="contracts-ledger-view-name"
                  />
                  <Button
                    onClick={() => void saveLedgerView()}
                    loading={viewSaving}
                    disabled={actor === null}
                  >
                    {selectedViewId === null ? "保存视图" : "更新视图"}
                  </Button>
                  <Button
                    danger
                    onClick={() => void deleteLedgerView()}
                    disabled={selectedViewId === null || selectedViewVersion === null}
                  >
                    删除视图
                  </Button>
                  {viewMessage !== null ? <p role="status">{viewMessage}</p> : null}
                </div>
              </LedgerTool>
              <Button
                onClick={() => {
                  setExportScope(currentActorScope);
                  setExportMode(ledgerColumns.length ? "visible" : "all");
                  setExportError(null);
                }}
                disabled={actor === null || exporting}
              >
                导出 CSV
              </Button>
            </div>
          ) : undefined
        }
        items={[
          {
            key: "ledger",
            label: "全部合同",
            forceRender: true,
            children: (
              <section
                className="contracts-ledger contracts-ledger--list page-pattern-surface"
                aria-label="合同台账"
              >
                {ledger.isError ? (
                  <Alert
                    type="error"
                    showIcon
                    title="合同台账没有加载"
                    description={errorMessage(ledger.error)}
                  />
                ) : null}

                <Table<ContractLedgerItem>
                  rowKey="contract_id"
                  columns={columns}
                  onRow={(item) => ({
                    className: loading ? undefined : "contracts-ledger-row",
                    onClick: (event) => {
                      if (
                        loading ||
                        !(event.target instanceof Element) ||
                        event.target.closest("a,button,input,select,textarea,summary,[role=button]")
                      )
                        return;
                      void openContractDetail(item.contract_id);
                    },
                  })}
                  dataSource={ledgerItems}
                  loading={ledger.isLoading}
                  pagination={false}
                  size="small"
                  tableLayout="fixed"
                  scroll={columns.length > 7 ? { x: columns.length * 156 } : undefined}
                  className="contracts-ledger-table"
                  classNames={{ header: { cell: "contracts-ledger-header-cell" } }}
                  locale={{ emptyText: <Empty description="当前条件下没有可见合同" /> }}
                />
                {ledger.hasNextPage ? (
                  <footer className="page-pattern-pagination">
                    <Button
                      onClick={() => void ledger.fetchNextPage()}
                      loading={ledger.isFetchingNextPage}
                    >
                      加载更多
                    </Button>
                  </footer>
                ) : null}
              </section>
            ),
          },
          {
            key: "drafts",
            label: "我的草稿",
            forceRender: true,
            children: (
              <>
                <div className="contracts-page-layout">
                  <aside className="contracts-page-list" aria-label="我的合同草稿">
                    <header className="contracts-draft-rail-head">
                      <h2>草稿列表</h2>
                      {drafts.isSuccess ? <span>{draftsData.length} 份</span> : null}
                    </header>
                    {drafts.isLoading ? (
                      <p role="status">正在读取草稿</p>
                    ) : drafts.isError ? (
                      <Alert
                        type="error"
                        showIcon
                        message="草稿列表没有加载"
                        description={errorMessage(drafts.error)}
                      />
                    ) : draftsData.length === 0 ? (
                      <Empty description="还没有草稿" />
                    ) : (
                      <ul>
                        {draftsData.map((item: ContractDraftSummary) => (
                          <li key={item.contract_id}>
                            <button
                              type="button"
                              className={item.contract_id === contractID ? "is-current" : undefined}
                              onClick={() => void openDraft(item.contract_id)}
                              disabled={loading}
                              aria-current={item.contract_id === contractID ? "true" : undefined}
                            >
                              <span className="contracts-page-list-name">
                                {item.name || "未命名合同"}
                              </span>
                              <span className="contracts-page-list-meta">
                                <span>
                                  {amountLabel(
                                    item.amount === null ? null : groupedLedgerAmount(item.amount),
                                    item.currency,
                                  )}
                                </span>
                                <span>{compactTime(item.updated_at ?? item.created_at)}</span>
                                {item.contract_state !== "draft" ? (
                                  <span>{stateLabel(item.contract_state)}</span>
                                ) : null}
                              </span>
                            </button>
                            {unknownEnumDetail(
                              item.contract_state,
                              CONTRACT_STATE_OPTIONS,
                              "合同状态技术详情",
                            )}
                          </li>
                        ))}
                      </ul>
                    )}
                  </aside>

                  <div className="contracts-page-editor">
                    {loading ? (
                      <PageStatus kind="loading" title="正在读取合同详情" />
                    ) : (
                      <>
                        {contractDetail !== null && detailActorScope !== currentActorScope ? (
                          <PageStatus kind="loading" title="登录身份已变化，正在清除旧合同详情" />
                        ) : contractDetail?.summary.authority_mode === "external" ? (
                          <ContractSourceCapabilityPanel
                            key={`${contractID}-source-${currentActorScope}`}
                            detail={contractDetail}
                            actor={actor}
                            onAccessInvalidated={invalidateSourceAccess}
                          />
                        ) : (
                          <>
                            {sourceLabel !== null ? (
                              <Alert
                                type="info"
                                showIcon
                                message="已签存量合同"
                                description={`来源：${sourceLabel}。按已有来源登记，不会补写会签或签名。`}
                              />
                            ) : null}
                            {warnings.includes("approval_history_unknown") ? (
                              <Alert
                                type="warning"
                                showIcon
                                message="未取得原会签记录"
                                description="历史会签状态未知，请单独核对。"
                              />
                            ) : null}
                            {message !== null ? (
                              <Alert
                                type={
                                  message.kind === "saved"
                                    ? "success"
                                    : message.kind === "conflict"
                                      ? "warning"
                                      : "error"
                                }
                                showIcon
                                message={message.text}
                                action={
                                  message.kind === "conflict" && contractID !== null ? (
                                    <Button size="small" onClick={() => void openDraft(contractID)}>
                                      刷新最新版本
                                    </Button>
                                  ) : undefined
                                }
                              />
                            ) : null}
                            {readOnly ? (
                              <Alert
                                type="info"
                                showIcon
                                message="当前只能查看"
                                description="没有编辑权限，敏感字段已隐藏。"
                              />
                            ) : null}
                            {readOnly ? lifecycleOverview : null}

                            <div className="contracts-draft-card">
                              <header className="contracts-draft-steps">
                                <nav className="contracts-form-sections" aria-label="合同登记分区">
                                  {CONTRACT_FORM_SECTIONS.map((item, index) => (
                                    <button
                                      id={`contract-draft-step-${item.key}`}
                                      key={item.key}
                                      type="button"
                                      aria-pressed={formSection === item.key}
                                      aria-current={formSection === item.key ? "step" : undefined}
                                      aria-controls={`contract-draft-panel-${item.key}`}
                                      data-error={errorSection === item.key ? "true" : undefined}
                                      onClick={() => setFormSection(item.key)}
                                    >
                                      <span className="contracts-step-number" aria-hidden="true">
                                        {index + 1}
                                      </span>
                                      {item.label}
                                      {errorSection === item.key ? (
                                        <span
                                          className="contracts-step-error"
                                          role="img"
                                          aria-label="此分区需核对"
                                        />
                                      ) : null}
                                    </button>
                                  ))}
                                </nav>
                                {rowVersion !== null && isEditableDraft ? (
                                  <Tag>草稿版本 v{rowVersion}</Tag>
                                ) : null}
                              </header>
                              {message?.kind === "error" ? (
                                <div
                                  ref={errorSummary}
                                  tabIndex={-1}
                                  className="contracts-form-error-summary"
                                  role="group"
                                  aria-label="错误定位"
                                >
                                  <strong>错误定位</strong>
                                  <span>
                                    {errorSection
                                      ? "已定位到相关分区，请检查该分区字段。"
                                      : "请选择需要检查的分区。"}
                                  </span>
                                  <div>
                                    {CONTRACT_FORM_SECTIONS.map((item) => (
                                      <button
                                        key={item.key}
                                        type="button"
                                        onClick={() => focusSection(item.key)}
                                      >
                                        {item.label}
                                      </button>
                                    ))}
                                  </div>
                                </div>
                              ) : null}
                              <div className="contracts-draft-content">
                                <fieldset
                                  className="contracts-page-section"
                                  disabled={readOnly}
                                  hidden={formSection !== "basic"}
                                  id="contract-draft-panel-basic"
                                  aria-labelledby="contract-draft-step-basic"
                                  tabIndex={-1}
                                >
                                  <div className="contracts-page-fields contracts-draft-basics">
                                    <label className="field contracts-draft-span-6">
                                      合同名称
                                      <Input
                                        ref={draftName}
                                        value={draft.contract.name ?? ""}
                                        maxLength={200}
                                        placeholder="例如：2026 年传输设备采购合同"
                                        onChange={(event) => update({ name: event.target.value })}
                                      />
                                    </label>
                                    <label className="field contracts-draft-span-3">
                                      合同编号
                                      <Input
                                        value={draft.contract.number ?? ""}
                                        maxLength={100}
                                        placeholder="可稍后填写"
                                        onChange={(event) =>
                                          update({ number: optionalText(event.target.value) })
                                        }
                                      />
                                    </label>
                                    <label className="field contracts-draft-span-3">
                                      项目号
                                      <Input
                                        value={draft.contract.project_number ?? ""}
                                        maxLength={100}
                                        onChange={(event) =>
                                          update({
                                            project_number: optionalText(event.target.value),
                                          })
                                        }
                                      />
                                    </label>
                                    <label className="field contracts-draft-span-4">
                                      合同分类
                                      <Select<string>
                                        aria-label="合同分类"
                                        disabled={readOnly}
                                        allowClear={{ label: "清除合同分类" }}
                                        value={draft.contract.classification || undefined}
                                        options={withLegacyOption(
                                          DRAFT_CLASSIFICATIONS,
                                          draft.contract.classification,
                                        )}
                                        onChange={(value) => update({ classification: value })}
                                      />
                                    </label>
                                    <label className="field contracts-draft-span-4">
                                      合同类别
                                      <Select<string>
                                        aria-label="合同类别"
                                        disabled={readOnly}
                                        allowClear={{ label: "清除合同类别" }}
                                        value={draft.contract.category || undefined}
                                        options={withLegacyOption(
                                          DRAFT_CATEGORIES,
                                          draft.contract.category,
                                        )}
                                        onChange={(value) => update({ category: value })}
                                      />
                                    </label>
                                    <label className="field contracts-draft-span-4">
                                      合同等级
                                      <Select<string>
                                        aria-label="合同等级"
                                        disabled={readOnly}
                                        allowClear={{ label: "清除合同等级" }}
                                        value={draft.contract.grade || undefined}
                                        options={withLegacyOption(
                                          DRAFT_GRADES,
                                          draft.contract.grade,
                                        )}
                                        onChange={(value) => update({ grade: value })}
                                      />
                                    </label>
                                    <label className="field contracts-draft-span-3">
                                      合同拟定方
                                      <Select
                                        allowClear
                                        value={draft.contract.drafting_party}
                                        options={DRAFTING_PARTIES}
                                        onChange={(value) => update({ drafting_party: value })}
                                        placeholder="选择拟定方"
                                      />
                                    </label>
                                    <label className="field contracts-draft-span-3">
                                      申请部门
                                      <Input
                                        value={draft.contract.department_id ?? ""}
                                        maxLength={100}
                                        onChange={(event) =>
                                          update({
                                            department_id: optionalText(event.target.value),
                                          })
                                        }
                                      />
                                    </label>
                                    <label className="field contracts-draft-span-3">
                                      部门经办人
                                      <Input
                                        value={draft.contract.handler_user_id ?? ""}
                                        maxLength={100}
                                        onChange={(event) =>
                                          update({
                                            handler_user_id: optionalText(event.target.value),
                                          })
                                        }
                                      />
                                    </label>
                                    <label className="field contracts-draft-span-3">
                                      经办人联系方式
                                      <Input
                                        value={draft.contract.handler_contact ?? ""}
                                        maxLength={100}
                                        onChange={(event) =>
                                          update({
                                            handler_contact: optionalText(event.target.value),
                                          })
                                        }
                                      />
                                    </label>
                                    <label className="field field-wide">
                                      备注
                                      <Input.TextArea
                                        value={draft.contract.remark ?? ""}
                                        maxLength={4000}
                                        autoSize={{ minRows: 2, maxRows: 4 }}
                                        onChange={(event) =>
                                          update({ remark: optionalText(event.target.value) })
                                        }
                                      />
                                    </label>
                                  </div>
                                </fieldset>

                                <fieldset
                                  className="contracts-page-section"
                                  disabled={readOnly}
                                  hidden={formSection !== "parties"}
                                  id="contract-draft-panel-parties"
                                  aria-labelledby="contract-draft-step-parties"
                                  tabIndex={-1}
                                >
                                  <div className="contracts-page-fields">
                                    <label className="field">
                                      供应商全称
                                      <Input
                                        value={draft.supplier?.name ?? ""}
                                        maxLength={200}
                                        onChange={(event) =>
                                          updateSupplier({ name: event.target.value })
                                        }
                                      />
                                    </label>
                                    <label className="field">
                                      社会信用代码
                                      <Input
                                        value={draft.supplier?.credit_code ?? ""}
                                        maxLength={100}
                                        onChange={(event) =>
                                          updateSupplier({ credit_code: event.target.value })
                                        }
                                      />
                                    </label>
                                    <label className="field">
                                      供应方联系人
                                      <Input
                                        value={draft.supplier?.contact_name ?? ""}
                                        maxLength={100}
                                        onChange={(event) =>
                                          updateSupplier({ contact_name: event.target.value })
                                        }
                                      />
                                    </label>
                                    <label className="field">
                                      供应方联系电话
                                      <Input
                                        value={draft.supplier?.contact_phone ?? ""}
                                        maxLength={100}
                                        onChange={(event) =>
                                          updateSupplier({ contact_phone: event.target.value })
                                        }
                                      />
                                    </label>
                                    <label className="field">
                                      收款方
                                      <Input
                                        value={draft.supplier?.payee_name ?? ""}
                                        maxLength={200}
                                        readOnly={isMaskedRestricted(draft.supplier?.payee_name)}
                                        onChange={(event) =>
                                          updateSupplier({ payee_name: event.target.value })
                                        }
                                      />
                                    </label>
                                    <label className="field">
                                      开户行
                                      <Input
                                        value={draft.supplier?.bank_name ?? ""}
                                        maxLength={200}
                                        readOnly={isMaskedRestricted(draft.supplier?.bank_name)}
                                        onChange={(event) =>
                                          updateSupplier({ bank_name: event.target.value })
                                        }
                                      />
                                    </label>
                                    <label className="field">
                                      账号
                                      <Input
                                        value={draft.supplier?.bank_account ?? ""}
                                        maxLength={64}
                                        readOnly={isMaskedRestricted(draft.supplier?.bank_account)}
                                        onChange={(event) =>
                                          updateSupplier({ bank_account: event.target.value })
                                        }
                                      />
                                    </label>
                                    <label className="field">
                                      纳税人识别号
                                      <Input
                                        value={draft.supplier?.tax_identifier ?? ""}
                                        maxLength={100}
                                        readOnly={isMaskedRestricted(
                                          draft.supplier?.tax_identifier,
                                        )}
                                        onChange={(event) =>
                                          updateSupplier({ tax_identifier: event.target.value })
                                        }
                                      />
                                    </label>
                                    <label className="field">
                                      合同金额
                                      <Input
                                        value={draft.contract.amount ?? ""}
                                        placeholder="例如 100000.00"
                                        onChange={(event) =>
                                          update({ amount: optionalText(event.target.value) })
                                        }
                                      />
                                    </label>
                                    <label className="field">
                                      币种
                                      <Input
                                        value={draft.contract.currency ?? ""}
                                        maxLength={3}
                                        placeholder="CNY"
                                        onChange={(event) =>
                                          update({
                                            currency: optionalText(
                                              event.target.value.toUpperCase(),
                                            ),
                                          })
                                        }
                                      />
                                    </label>
                                    <label className="field">
                                      结算模式
                                      <Select
                                        allowClear
                                        value={draft.contract.settlement_mode}
                                        options={SETTLEMENT_MODES}
                                        onChange={(value) => update({ settlement_mode: value })}
                                        placeholder="固定总价、框架或按量"
                                      />
                                    </label>
                                    <label className="field">
                                      单价是否含税
                                      <Select
                                        allowClear
                                        value={draft.contract.prices_include_tax}
                                        options={[
                                          { value: true, label: "含税" },
                                          { value: false, label: "不含税" },
                                        ]}
                                        onChange={(value) => update({ prices_include_tax: value })}
                                        placeholder="未知时留空"
                                      />
                                    </label>
                                  </div>

                                  <h3>商品或服务明细</h3>
                                  <Table<DraftItem>
                                    size="small"
                                    rowKey="item_id"
                                    dataSource={draft.items ?? []}
                                    pagination={false}
                                    className={
                                      draft.items?.length
                                        ? "contracts-draft-item-table contracts-draft-item-table-populated"
                                        : "contracts-draft-item-table"
                                    }
                                    tableLayout="fixed"
                                    locale={{ emptyText: "还没有明细行" }}
                                    columns={[
                                      {
                                        title: "名称",
                                        key: "name",
                                        render: (_, row, index) => (
                                          <Input
                                            value={row.name ?? ""}
                                            maxLength={200}
                                            aria-label={`第 ${index + 1} 行名称`}
                                            onChange={(event) =>
                                              patchItem(index, { name: event.target.value })
                                            }
                                          />
                                        ),
                                      },
                                      {
                                        title: "数量",
                                        key: "quantity",
                                        width: draft.items?.length ? 130 : undefined,
                                        render: (_, row, index) => (
                                          <Input
                                            value={row.quantity ?? ""}
                                            placeholder="10.000000"
                                            aria-label={`第 ${index + 1} 行数量`}
                                            onChange={(event) =>
                                              patchItem(index, {
                                                quantity: optionalText(event.target.value),
                                              })
                                            }
                                          />
                                        ),
                                      },
                                      {
                                        title: "单位",
                                        key: "unit",
                                        width: draft.items?.length ? 96 : undefined,
                                        render: (_, row, index) => (
                                          <Input
                                            value={row.unit ?? ""}
                                            maxLength={40}
                                            aria-label={`第 ${index + 1} 行单位`}
                                            onChange={(event) =>
                                              patchItem(index, {
                                                unit: optionalText(event.target.value),
                                              })
                                            }
                                          />
                                        ),
                                      },
                                      {
                                        title: "单价",
                                        key: "unit_price",
                                        width: draft.items?.length ? 150 : undefined,
                                        render: (_, row, index) => (
                                          <Input
                                            value={row.unit_price ?? ""}
                                            placeholder="10000.0000"
                                            aria-label={`第 ${index + 1} 行单价`}
                                            onChange={(event) =>
                                              patchItem(index, {
                                                unit_price: optionalText(event.target.value),
                                              })
                                            }
                                          />
                                        ),
                                      },
                                      {
                                        title: "明细金额",
                                        key: "line_amount",
                                        width: draft.items?.length ? 150 : undefined,
                                        render: (_, row, index) => (
                                          <Input
                                            value={row.line_amount ?? ""}
                                            placeholder="100000.00"
                                            aria-label={`第 ${index + 1} 行明细金额`}
                                            onChange={(event) =>
                                              patchItem(index, {
                                                line_amount: optionalText(event.target.value),
                                              })
                                            }
                                          />
                                        ),
                                      },
                                      {
                                        title: "",
                                        key: "remove",
                                        width: draft.items?.length ? 70 : undefined,
                                        render: (_, row) => (
                                          <Button
                                            type="link"
                                            size="small"
                                            aria-label={`删除第 ${(draft.items ?? []).indexOf(row) + 1} 行`}
                                            onClick={() => removeItem(row.item_id)}
                                          >
                                            删除
                                          </Button>
                                        ),
                                      },
                                    ]}
                                  />
                                  <Button
                                    type="dashed"
                                    size="small"
                                    onClick={() =>
                                      setDraft((current) => ({
                                        ...current,
                                        items: [...(current.items ?? []), emptyItem()],
                                      }))
                                    }
                                  >
                                    添加明细行
                                  </Button>
                                </fieldset>

                                <fieldset
                                  className="contracts-page-section"
                                  disabled={readOnly}
                                  hidden={formSection !== "funding"}
                                  id="contract-draft-panel-funding"
                                  aria-labelledby="contract-draft-step-funding"
                                  tabIndex={-1}
                                >
                                  <h3>资金来源</h3>
                                  {(draft.funding ?? []).length === 0 ? (
                                    <p className="meta">
                                      还没有资金来源。固定总价合同在提交时必须与合同金额一致。
                                    </p>
                                  ) : null}
                                  <div className="contracts-page-rows">
                                    {(draft.funding ?? []).map((row, index) => (
                                      <div className="contracts-page-row" key={`funding-${index}`}>
                                        <Input
                                          value={row.nature ?? ""}
                                          placeholder="资金性质"
                                          aria-label={`第 ${index + 1} 项资金性质`}
                                          onChange={(event) =>
                                            patchFunding(index, {
                                              nature: optionalText(event.target.value),
                                            })
                                          }
                                        />
                                        <Input
                                          value={row.channel ?? ""}
                                          placeholder="支付渠道"
                                          aria-label={`第 ${index + 1} 项支付渠道`}
                                          onChange={(event) =>
                                            patchFunding(index, {
                                              channel: optionalText(event.target.value),
                                            })
                                          }
                                        />
                                        <Input
                                          value={row.amount ?? ""}
                                          placeholder="金额 50000.00"
                                          aria-label={`第 ${index + 1} 项资金金额`}
                                          onChange={(event) =>
                                            patchFunding(index, {
                                              amount: optionalText(event.target.value),
                                            })
                                          }
                                        />
                                        <InputNumber
                                          value={row.funding_year ?? null}
                                          min={1900}
                                          max={2999}
                                          placeholder="年度"
                                          aria-label={`第 ${index + 1} 项资金年度`}
                                          onChange={(value) =>
                                            patchFunding(index, {
                                              funding_year: value ?? undefined,
                                            })
                                          }
                                        />
                                        <Input
                                          value={row.cost_center ?? ""}
                                          placeholder="成本中心"
                                          aria-label={`第 ${index + 1} 项成本中心`}
                                          onChange={(event) =>
                                            patchFunding(index, {
                                              cost_center: optionalText(event.target.value),
                                            })
                                          }
                                        />
                                        <Button
                                          type="link"
                                          size="small"
                                          onClick={() => removeFunding(index)}
                                        >
                                          删除
                                        </Button>
                                      </div>
                                    ))}
                                  </div>
                                  <Button
                                    type="dashed"
                                    size="small"
                                    onClick={() =>
                                      setDraft((current) => ({
                                        ...current,
                                        funding: [...(current.funding ?? []), emptyFunding()],
                                      }))
                                    }
                                  >
                                    添加资金来源
                                  </Button>

                                  <h3>付款期次</h3>
                                  <div className="contracts-page-rows">
                                    {(draft.payments ?? []).map((row, index) => (
                                      <div className="contracts-page-row" key={`payment-${index}`}>
                                        <InputNumber
                                          value={row.sequence}
                                          min={1}
                                          max={1000}
                                          aria-label={`第 ${index + 1} 期期次`}
                                          onChange={(value) =>
                                            patchPayment(index, { sequence: value ?? index + 1 })
                                          }
                                        />
                                        <Select
                                          value={row.is_advance ?? false}
                                          aria-label={`第 ${index + 1} 期是否预付`}
                                          options={[
                                            { value: false, label: "非预付" },
                                            { value: true, label: "预付款" },
                                          ]}
                                          onChange={(value) =>
                                            patchPayment(index, { is_advance: value })
                                          }
                                        />
                                        <Input
                                          value={row.amount ?? ""}
                                          placeholder="本期金额 80000.00"
                                          aria-label={`第 ${index + 1} 期金额`}
                                          onChange={(event) =>
                                            patchPayment(index, {
                                              amount: optionalText(event.target.value),
                                            })
                                          }
                                        />
                                        <Input
                                          value={row.advance_amount ?? ""}
                                          placeholder="预付款金额 0.00"
                                          aria-label={`第 ${index + 1} 期预付款金额`}
                                          onChange={(event) =>
                                            patchPayment(index, {
                                              advance_amount: optionalText(event.target.value),
                                            })
                                          }
                                        />
                                        <Input
                                          value={row.unit_amount ?? ""}
                                          placeholder="单位支付 80000.00"
                                          aria-label={`第 ${index + 1} 期单位支付金额`}
                                          onChange={(event) =>
                                            patchPayment(index, {
                                              unit_amount: optionalText(event.target.value),
                                            })
                                          }
                                        />
                                        <Input
                                          value={row.fiscal_amount ?? ""}
                                          placeholder="财政支付 0.00"
                                          aria-label={`第 ${index + 1} 期财政支付金额`}
                                          onChange={(event) =>
                                            patchPayment(index, {
                                              fiscal_amount: optionalText(event.target.value),
                                            })
                                          }
                                        />
                                        <Input
                                          value={row.ratio ?? ""}
                                          placeholder="比例 0.200000"
                                          aria-label={`第 ${index + 1} 期比例`}
                                          onChange={(event) =>
                                            patchPayment(index, {
                                              ratio: optionalText(event.target.value),
                                            })
                                          }
                                        />
                                        <Input
                                          value={row.ratio_base ?? ""}
                                          placeholder="比例基数说明"
                                          aria-label={`第 ${index + 1} 期比例基数`}
                                          onChange={(event) =>
                                            patchPayment(index, {
                                              ratio_base: optionalText(event.target.value),
                                            })
                                          }
                                        />
                                        <Button
                                          type="link"
                                          size="small"
                                          onClick={() => removePayment(index)}
                                        >
                                          删除
                                        </Button>
                                      </div>
                                    ))}
                                  </div>
                                  <Button
                                    type="dashed"
                                    size="small"
                                    onClick={() =>
                                      setDraft((current) => ({
                                        ...current,
                                        payments: [
                                          ...(current.payments ?? []),
                                          {
                                            sequence: (current.payments?.length ?? 0) + 1,
                                            is_advance: false,
                                          },
                                        ],
                                      }))
                                    }
                                  >
                                    添加付款期次
                                  </Button>
                                  <p className="meta">
                                    预付款是本期的分类值，不重复计入单位支付与财政支付合计；金额恒等式在提交时由服务端校验。
                                  </p>
                                </fieldset>

                                <fieldset
                                  className="contracts-page-section"
                                  disabled={readOnly}
                                  hidden={formSection !== "materials"}
                                  id="contract-draft-panel-materials"
                                  aria-labelledby="contract-draft-step-materials"
                                  tabIndex={-1}
                                >
                                  <p className="meta">
                                    这里保存登记信息。导入已签存量合同时，可关联来源案件的材料版本并核对摘要。
                                  </p>
                                  {(draft.materials ?? []).length === 0 ? (
                                    <p className="meta">尚未关联材料。</p>
                                  ) : (
                                    <ul className="contracts-page-materials">
                                      {(draft.materials ?? []).map((ref: MaterialRef) => (
                                        <li key={`${ref.material_id}-${ref.material_version_id}`}>
                                          <Tag>{ref.purpose}</Tag>
                                          <span>{ref.material_id}</span>
                                          <span className="contracts-page-hash">{ref.sha256}</span>
                                        </li>
                                      ))}
                                    </ul>
                                  )}
                                  <ContractReferencesPanel contractID={contractID} draft={draft} />
                                </fieldset>
                              </div>
                              <div className="contracts-page-savebar">
                                <span role="status">
                                  {dirty
                                    ? "有未保存的修改"
                                    : contractID === null
                                      ? "尚未创建草稿"
                                      : "与服务端一致"}
                                </span>
                                <div className="contracts-draft-footer-actions">
                                  {nextSection ? (
                                    <Button onClick={() => focusSection(nextSection.key)}>
                                      下一步：{nextSection.label}
                                    </Button>
                                  ) : null}
                                  <Button
                                    type="primary"
                                    loading={saving}
                                    disabled={!canSave || !dirty}
                                    onClick={() => void save()}
                                  >
                                    保存草稿
                                  </Button>
                                </div>
                              </div>
                            </div>

                            {readOnly ? null : lifecycleOverview}
                            {contractID !== null && contractDetail !== null ? (
                              <ContractSigningPanel
                                key={contractID}
                                detail={contractDetail}
                                actor={actor}
                                onRefresh={async () => resetEditor(await getContract(contractID))}
                                onOpenDraft={(id) => void openDraft(id)}
                              />
                            ) : null}
                            {contractID !== null && contractDetail !== null ? (
                              <ContractFulfillmentPanel
                                key={`${contractID}-fulfillment-${actor?.audience ?? "anonymous"}-${actor?.tenant_id ?? ""}-${actor?.org_id ?? ""}-${actor?.id ?? ""}-${actor?.role ?? ""}`}
                                detail={contractDetail}
                                actor={actor}
                                onRefresh={async () => resetEditor(await getContract(contractID))}
                              />
                            ) : null}
                            {contractID !== null && contractDetail !== null ? (
                              <ContractPaymentsPanel
                                key={`${contractID}-payments-${currentActorScope}`}
                                detail={contractDetail}
                                actor={actor}
                                canCheck={!dirty && !saving && !loading}
                                onRefresh={() =>
                                  refreshContractAfterFact(contractID, currentActorScope)
                                }
                              />
                            ) : null}
                            {contractID !== null && contractDetail !== null ? (
                              <ContractAssetsPanel
                                key={`${contractID}-assets-${currentActorScope}`}
                                detail={contractDetail}
                                actor={actor}
                                canManage={!dirty && !saving && !loading}
                                onRefresh={() =>
                                  refreshContractAfterFact(contractID, currentActorScope)
                                }
                              />
                            ) : null}
                          </>
                        )}
                      </>
                    )}
                  </div>
                </div>
              </>
            ),
          },
        ]}
        className="contracts-workspace-tabs"
      />

      <Modal
        title="导出合同台账"
        width={440}
        centered
        open={exportScope !== null && exportScope === currentActorScope}
        onCancel={() => setExportScope(null)}
        footer={[
          <Button key="cancel" onClick={() => setExportScope(null)}>
            取消
          </Button>,
          <Button
            key="download"
            type="primary"
            loading={exporting}
            aria-label="下载 CSV"
            disabled={exporting || (exportMode === "visible" && !ledgerColumns.length)}
            onClick={() => void exportLedger()}
          >
            下载 CSV
          </Button>,
        ]}
      >
        <div className="contracts-export-scope">
          <span>
            导出范围：<strong>当前筛选条件</strong>
          </span>
          <span>
            {ledger.isPending || ledger.isError
              ? "条数暂未确认"
              : ledger.hasNextPage
                ? `已列出 ${ledgerItems.length} 份`
                : `共 ${ledgerItems.length} 份合同`}
          </span>
        </div>
        <Radio.Group
          aria-label="导出字段"
          value={exportMode}
          onChange={(event) => setExportMode(event.target.value === "all" ? "all" : "visible")}
          className="contracts-export-options"
        >
          <Radio
            value="visible"
            disabled={!ledgerColumns.length}
            aria-label={`当前表格显示字段（${contractLedgerExportColumns(ledgerColumns).length} 列）`}
            aria-describedby="contract-export-visible-description"
          >
            当前表格显示字段（{contractLedgerExportColumns(ledgerColumns).length} 列）
            <span id="contract-export-visible-description" className="contracts-export-description">
              {CONTRACT_LEDGER_COLUMNS.filter(({ key }) => ledgerColumns.includes(key))
                .map(({ label }) => label)
                .join("、") || "请先选择要显示的字段"}
            </span>
          </Radio>
          <Radio
            value="all"
            aria-label={`全部台账标准字段（${ALL_LEDGER_EXPORT_COLUMNS.length} 列）`}
            aria-describedby="contract-export-all-description"
          >
            全部台账标准字段（{ALL_LEDGER_EXPORT_COLUMNS.length} 列）
            <span id="contract-export-all-description" className="contracts-export-description">
              含申请部门、采购方式、签订日期与来源信息，类型及状态附原始编码
            </span>
          </Radio>
        </Radio.Group>
        {exportError ? <Alert type="error" showIcon title={exportError} /> : null}
        {exportReceipt?.scope === currentActorScope ? (
          <Alert
            type="success"
            showIcon
            title={
              <span className="contracts-export-receipt">
                <span className="contracts-export-file" title={exportReceipt.fileName}>
                  {exportReceipt.fileName}
                </span>
                <span>已导出 {exportReceipt.rows} 行</span>
                <time dateTime={exportReceipt.at}>{compactTime(exportReceipt.at)}</time>
              </span>
            }
          />
        ) : null}
      </Modal>
      <LegacyImportDialog
        open={importOpen}
        onClose={() => setImportOpen(false)}
        snapshot={draft}
        actor={actor}
        onImported={(detail) => {
          resetEditor(detail);
          setImportOpen(false);
          setMessage({ kind: "saved", text: "已登记存量合同并保留历史未知" });
          void queryClient.invalidateQueries({ queryKey: queryKeys.contractDraftsPrefix });
        }}
      />
    </ListPage>
  );

  function patchItem(index: number, patch: Partial<DraftItem>) {
    setDraft((current) => {
      const items = [...(current.items ?? [])];
      items[index] = { ...items[index]!, ...patch };
      return { ...current, items };
    });
  }

  function removeItem(itemID: string) {
    setDraft((current) => ({
      ...current,
      items: (current.items ?? []).filter((item) => item.item_id !== itemID),
    }));
  }

  function patchFunding(index: number, patch: Partial<DraftFunding>) {
    setDraft((current) => {
      const funding = [...(current.funding ?? [])];
      funding[index] = { ...funding[index]!, ...patch };
      return { ...current, funding };
    });
  }

  function removeFunding(index: number) {
    setDraft((current) => ({
      ...current,
      funding: (current.funding ?? []).filter((_, position) => position !== index),
    }));
  }

  function patchPayment(
    index: number,
    patch: Partial<NonNullable<DraftContent["payments"]>[number]>,
  ) {
    setDraft((current) => {
      const payments = [...(current.payments ?? [])];
      payments[index] = { ...payments[index]!, ...patch };
      return { ...current, payments };
    });
  }

  function removePayment(index: number) {
    setDraft((current) => ({
      ...current,
      payments: (current.payments ?? []).filter((_, position) => position !== index),
    }));
  }
}

function LegacyImportDialog({
  open,
  onClose,
  snapshot,
  actor,
  onImported,
}: {
  open: boolean;
  onClose: () => void;
  snapshot: DraftContent;
  actor: Actor | null;
  onImported: (detail: ContractDetail) => void;
}) {
  const cases = useCases();
  const [caseID, setCaseID] = useState<string | null>(null);
  const caseVisible =
    !cases.isError && !!caseID && !!cases.data?.some((item) => item.id === caseID);
  const detail = useCaseDetail(caseVisible ? caseID! : "");
  const [materialVersionID, setMaterialVersionID] = useState<string | null>(null);
  const [reason, setReason] = useState("");
  const [sourceSystem, setSourceSystem] = useState("");
  const [sourceID, setSourceID] = useState("");
  const [sourceVersion, setSourceVersion] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (
      caseID &&
      (cases.isError || (cases.isSuccess && !cases.data.some((item) => item.id === caseID)))
    ) {
      setCaseID(null);
      setMaterialVersionID(null);
    }
  }, [caseID, cases.data, cases.isError, cases.isSuccess]);

  const materials = useMemo(() => {
    if (!caseVisible || detail.isError || detail.data === undefined) return [];
    const documents = new Map(detail.data.documents.map((document) => [document.id, document]));
    return (detail.data.material_versions ?? []).flatMap((version) => {
      const document = documents.get(version.document_id);
      if (document === undefined) return [];
      return [
        {
          value: version.document_id,
          label: `${document.filename} · v${version.version} · ${document.digest.slice(0, 12)}…`,
          ref: {
            material_id: version.material_id,
            material_version_id: version.document_id,
            sha256: document.digest,
            purpose: "signed_contract",
          } satisfies MaterialRef,
        },
      ];
    });
  }, [caseVisible, detail.data, detail.isError]);

  const selected = materials.find((item) => item.value === materialVersionID) ?? null;
  const ready =
    actor !== null &&
    caseID !== null &&
    selected !== null &&
    reason.trim() !== "" &&
    sourceSystem.trim() !== "" &&
    sourceID.trim() !== "" &&
    sourceVersion.trim() !== "";

  async function submit() {
    if (!ready || actor === null || selected === null || caseID === null) return;
    setBusy(true);
    setError(null);
    try {
      const input = {
        source_ref: {
          system: sourceSystem.trim(),
          id: sourceID.trim(),
          source_version: sourceVersion.trim(),
        },
        source_evidence: selected.ref,
        snapshot,
        approval_history_status: "unknown" as const,
        historical_approval_materials: [] as MaterialRef[],
        reason: reason.trim(),
      };
      const pending = await pendingMutationKey(
        "clm-legacy-import",
        idempotencyActorScope(actor),
        `${sourceSystem}:${sourceID}`,
        input,
      );
      const result = await importLegacyContract(input, pending.key);
      clearPendingMutationKey(pending.storageKey);
      onImported(result);
      setReason("");
    } catch (caught) {
      setError(errorMessage(caught));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal
      open={open}
      onCancel={onClose}
      title="导入存量合同"
      width={720}
      footer={[
        <Button key="cancel" onClick={onClose}>
          取消
        </Button>,
        <Button
          key="submit"
          type="primary"
          loading={busy}
          disabled={!ready}
          onClick={() => void submit()}
        >
          登记存量合同
        </Button>,
      ]}
    >
      <p className="meta">
        登记会保存第 1
        版并保留来源信息。历史会签无法取得时保持“未知”，不会生成会签轮次或签名；使用当前编辑区内容作为合同快照。
      </p>
      {error !== null ? <Alert type="error" showIcon message={error} /> : null}
      <div className="contracts-page-fields">
        <label className="field">
          来源系统
          <Input
            value={sourceSystem}
            maxLength={100}
            placeholder="例如 oa-contract"
            onChange={(event) => setSourceSystem(event.target.value)}
          />
        </label>
        <label className="field">
          来源合同 ID
          <Input
            value={sourceID}
            maxLength={200}
            onChange={(event) => setSourceID(event.target.value)}
          />
        </label>
        <label className="field">
          来源版本
          <Input
            value={sourceVersion}
            maxLength={100}
            onChange={(event) => setSourceVersion(event.target.value)}
          />
        </label>
        <label className="field">
          来源案件
          <Select
            {...caseSelectPresentation}
            showSearch={{
              filterOption: (query, option) =>
                Boolean(
                  option &&
                  [option.label, option.value].some((value) =>
                    value.toLocaleLowerCase().includes(query.toLocaleLowerCase()),
                  ),
                ),
            }}
            value={caseVisible ? caseID : undefined}
            placeholder="选择案件"
            loading={cases.isLoading}
            options={(cases.isError ? [] : (cases.data ?? [])).map((item) => ({
              value: item.id,
              label: [item.title, item.case_number?.trim()].filter(Boolean).join(" · "),
            }))}
            onChange={(value) => {
              setCaseID(value);
              setMaterialVersionID(null);
            }}
          />
        </label>
        <label className="field field-wide">
          签署件材料版本
          <Select
            showSearch
            optionFilterProp="label"
            value={materialVersionID}
            placeholder={caseID === null ? "先选择来源案件" : "选择真实材料版本"}
            loading={detail.isLoading}
            disabled={caseID === null}
            options={materials}
            onChange={(value) => setMaterialVersionID(value)}
          />
        </label>
        <label className="field field-wide">
          导入原因
          <Input.TextArea
            value={reason}
            maxLength={2000}
            autoSize={{ minRows: 2, maxRows: 4 }}
            placeholder="说明来源、历史缺口以及为何按存量登记"
            onChange={(event) => setReason(event.target.value)}
          />
        </label>
      </div>
      <p className="meta">
        合同快照名称：{snapshot.contract.name ?? "未填写"}；金额：
        {snapshot.contract.amount ?? "未知"} {snapshot.contract.currency ?? ""}
        。金额或币种缺失时按未知成对保存。
      </p>
    </Modal>
  );
}
