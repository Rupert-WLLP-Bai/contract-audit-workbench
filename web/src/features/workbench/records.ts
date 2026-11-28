// File metadata (manifest mirror):
// Purpose: Projects authorized workbench snapshots into ordered records, searchable details, status labels, and module-specific filters without depending on React or remote state.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-28
// Updated: 2026-11-28
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

import { paths } from "../../api/paths";
import type { Knowledge, WorkbenchSnapshot } from "../../api/types";
import {
  businessActionLabel,
  businessSourceTypeLabel,
  remediationStatusLabel,
  suppliedBusinessName,
} from "../../domain/business-labels";
import { knownOrganizationName, presentOrganizationMembers } from "../../domain/organization";
import {
  actorRoleLabel,
  caseHref,
  parseLabel,
  parseTone,
  roleLabel,
  runLabel,
  runTone,
  taskKindLabel,
  type StatusTone,
} from "../../domain/review";
import { formatDateTime } from "../../domain/time";

export const WORKBENCH_MODULES = {
  tasks: {
    title: "审查任务",
    tabs: ["我的待办", "我发起的", "已完成"],
    details: ["任务详情", "处理记录", "关联材料", "协作成员"],
  },
  remediation: {
    title: "整改",
    tabs: ["待整改", "待复核", "已关闭"],
    details: ["整改详情", "材料与版本", "复核记录", "操作历史"],
  },
  reports: {
    title: "报告",
    tabs: ["审查报告"],
    details: ["报告预览", "发现与决定", "版本与来源", "导出记录"],
  },
  evidence: {
    title: "证据中心",
    tabs: ["证据材料", "引用片段", "完整性校验"],
    details: ["原文预览", "引用片段", "来源与身份", "使用记录"],
  },
  executions: {
    title: "执行轨迹",
    // Model-call usage belongs to each run's detail tabs; platform model
    // configuration lives in settings, not this projection.
    tabs: ["运行记录"],
    details: ["运行概览", "调用时间轴", "输入与输出", "执行日志"],
  },
  knowledge: {
    title: "知识库",
    tabs: ["文档库", "知识条目", "检索测试"],
    details: ["文档内容", "条目与引用", "适用范围", "版本记录"],
  },
  organization: {
    title: "组织与权限",
    tabs: ["成员管理", "组织架构", "角色权限"],
    details: ["成员信息", "角色与权限", "案件授权", "活动记录"],
  },
  templates: {
    title: "合同模板",
    tabs: ["模板库", "字段配置", "生成记录"],
    details: ["模板预览", "字段定义", "使用记录", "版本记录"],
  },
  tools: {
    title: "工具网关",
    tabs: ["工具目录", "调用记录", "权限策略"],
    details: ["工具信息", "输入与输出", "权限与预算", "调用记录"],
  },

  audit: {
    title: "审计日志",
    tabs: ["业务审计", "操作日志", "访问记录"],
    details: ["事件详情", "变更内容", "来源上下文", "关联事件"],
  },
} as const;

export type WorkbenchModuleKey = keyof typeof WORKBENCH_MODULES;

type DetailField = { label: string; value: string; technical?: boolean };
type DetailPanel = {
  fields: DetailField[];
  body: string | null;
  links: { label: string; href: string }[];
};
export type WorkbenchRecord = {
  id: string;
  reference?: string;
  knowledgeId?: string;
  knowledgeVersion?: string;
  title: string;
  subtitle: string;
  statusDisplay: { label: string; tone: StatusTone };
  updatedAt: string | null;
  caseId: string | null;
  href: string | null;
  panels: Record<string, DetailPanel>;
  task: WorkbenchSnapshot["tasks"][number] | null;
  assignment?: { assignee: string; dueAt: string | null };
  auditActor?: string;
  mediaType?: string;
  templateFields?: { key: string; label: string; typeLabel: string; requirementLabel: string }[];
};

type RecordInput = Omit<WorkbenchRecord, "statusDisplay"> & {
  status: string;
  statusLabel: string;
  runId: string | null;
  actorId?: string;
};

type SearchableRecord = WorkbenchRecord & {
  status: string;
  actorId?: string;
  searchText: string;
};

const TASK_STATUS_LABELS = {
  open: "待处理",
  in_progress: "处理中",
  completed: "已完成",
} satisfies Record<WorkbenchSnapshot["tasks"][number]["status"], string>;

const TOOL_STATUS_LABELS: Record<string, string> = {
  reserved: "调用已预留",
  completed: "调用完成",
  failed: "调用失败",
  cancelled: "调用已取消",
};
const TEMPLATE_FIELD_TYPES: Record<string, string> = {
  string: "文本",
  decimal: "小数",
  enum: "选项",
};
const FILE_TYPES: Record<string, string> = {
  "application/pdf": "PDF 文档",
  "image/png": "PNG 图片",
  "image/jpeg": "JPEG 图片",
  "text/plain": "纯文本文档",
  "text/markdown": "Markdown 文档",
  "application/vnd.openxmlformats-officedocument.wordprocessingml.document": "Word 文档",
};
const TASK_PRIORITIES: Record<string, string> = {
  high: "高优先级",
  medium: "中优先级",
  low: "低优先级",
};

function toolStatusLabel(status: string | null): string {
  if (!status) return "状态未报告";
  return Object.hasOwn(TOOL_STATUS_LABELS, status) ? TOOL_STATUS_LABELS[status]! : "状态待核对";
}

function templateFieldTypeLabel(type: string): string {
  return Object.hasOwn(TEMPLATE_FIELD_TYPES, type) ? TEMPLATE_FIELD_TYPES[type]! : "类型待核对";
}

function fileTypeLabel(type: string): string {
  if (!type.trim()) return "文件类型未提供";
  return Object.hasOwn(FILE_TYPES, type) ? FILE_TYPES[type]! : "文件类型待核对";
}

function taskPriorityLabel(priority: string): string {
  return Object.hasOwn(TASK_PRIORITIES, priority) ? TASK_PRIORITIES[priority]! : "优先级待核对";
}

function auditCaseName(item: WorkbenchSnapshot["audit"][number]): string {
  return item.case_id === null
    ? "平台级事件"
    : suppliedBusinessName(item.case_title, "案件名称未提供");
}

function toolName(item: WorkbenchSnapshot["tools"][number]): string {
  // The current ledger projection repeats the capability as its name; it has
  // no independently supplied display name (workbenchTools on the server).
  if (
    item.description === "持久工具调用账本中的实际能力" &&
    item.name === item.id &&
    item.capabilities.length === 1 &&
    item.capabilities[0] === item.id
  )
    return "工具名称未提供";
  return suppliedBusinessName(item.name, "工具名称未提供");
}

function field(label: string, value: string | number | null): DetailField {
  return {
    label,
    value: value === null || value === "" ? "未报告" : String(value),
  };
}

/** Machine IDs and digests stay available for audit, but the primary detail
 *  view shows a human label until the reader explicitly opens the value. */
function technicalField(label: string, value: string | number | null): DetailField {
  return { label, value: value === null ? "" : String(value), technical: true };
}

function memberName(members: Map<string, string>, id: string): string {
  return suppliedBusinessName(members.get(id), "姓名未提供");
}

function shownOrganization(orgId: string): string {
  return knownOrganizationName(orgId) ?? "组织名称未提供";
}

function auditFields(entries: WorkbenchSnapshot["audit"], memberView = false): DetailField[] {
  return entries.flatMap((entry, index) => [
    memberView
      ? field(
          `${businessActionLabel(entry.action)}，${formatDateTime(entry.at)}`,
          `${auditCaseName(entry)}，${entry.summary}`,
        )
      : field(
          `${suppliedBusinessName(entry.actor_name, "操作人姓名未提供")}，${businessActionLabel(entry.action)}`,
          `${formatDateTime(entry.at)}，${entry.summary}`,
        ),
    technicalField(`事件 ${index + 1} 操作编码`, entry.action),
    technicalField(`事件 ${index + 1} 标识`, entry.id),
    ...(entry.case_id === null
      ? []
      : [technicalField(`事件 ${index + 1} 案件标识`, entry.case_id)]),
  ]);
}

function panel(
  fields: DetailField[],
  body: string | null = null,
  links: { label: string; href: string }[] = [],
): DetailPanel {
  return { fields, body, links };
}

function emptyPanel(note: string): DetailPanel {
  return panel([], note);
}

function knowledgePanels(
  item: Knowledge,
  memberById: Map<string, string>,
): Record<string, DetailPanel> {
  return {
    文档内容: panel(
      [
        technicalField("知识条目标识", item.id),
        field("版本", item.version),
        field("来源", businessSourceTypeLabel(item.source_type)),
        technicalField("来源类型编码", item.source_type),
        field("生效时间", item.effective_at),
        field("维护人", memberName(memberById, item.created_by)),
        technicalField("维护人标识", item.created_by),
      ],
      item.body,
    ),
    条目与引用: panel(
      [
        technicalField("条目 ID", item.id),
        field("版本", item.version),
        field("来源类型", businessSourceTypeLabel(item.source_type)),
        technicalField("来源类型编码", item.source_type),
      ],
      item.body,
    ),
    适用范围: panel(
      [
        field("来源类型", businessSourceTypeLabel(item.source_type)),
        technicalField("来源类型编码", item.source_type),
        field("生效时间", item.effective_at),
      ],
      "没有获取到其他适用范围信息。",
    ),
    版本记录: panel(
      [
        field("当前版本", item.version),
        field("创建时间", item.created_at),
        field("创建者", memberName(memberById, item.created_by)),
        technicalField("创建者标识", item.created_by),
      ],
      "同一知识条目的不可覆盖与版本引用由服务端维护。",
    ),
  };
}

function buildRecords(
  snapshot: WorkbenchSnapshot,
  module: WorkbenchModuleKey,
  memberById: Map<string, string>,
): SearchableRecord[] {
  const caseById = new Map(snapshot.cases.map((item) => [item.id, item]));
  const auditByCase = new Map<string, typeof snapshot.audit>();
  const auditByActor = new Map<string, typeof snapshot.audit>();
  const needsAudit =
    module === "tasks" ||
    module === "remediation" ||
    module === "audit" ||
    module === "organization";
  if (needsAudit) {
    for (const item of snapshot.audit) {
      if (item.case_id !== null) {
        const caseEvents = auditByCase.get(item.case_id);
        if (caseEvents) caseEvents.push(item);
        else auditByCase.set(item.case_id, [item]);
      }
      const actorEvents = auditByActor.get(item.actor_id);
      if (actorEvents) actorEvents.push(item);
      else auditByActor.set(item.actor_id, [item]);
    }
  }
  const documentsByCase = new Map<string, typeof snapshot.documents>();
  if (module === "tasks" || module === "remediation") {
    for (const document of snapshot.documents) {
      const caseDocuments = documentsByCase.get(document.case_id);
      if (caseDocuments) caseDocuments.push(document);
      else documentsByCase.set(document.case_id, [document]);
    }
  }
  const make = ({ runId, statusLabel, ...values }: RecordInput): SearchableRecord => ({
    ...values,
    statusDisplay: { label: statusLabel, tone: statusTone(values.status, module) },
    searchText:
      `${values.id} ${values.caseId ?? ""} ${runId ?? ""} ${values.title} ${values.subtitle} ${values.status} ${Object.values(
        values.panels,
      )
        .flatMap((item) => [
          item.body ?? "",
          ...item.fields.map(
            (entry) => `${entry.label} ${entry.value || (entry.technical ? "未报告" : "")}`,
          ),
        ])
        .join(" ")}`.toLocaleLowerCase("zh-CN"),
  });

  if (module === "tasks")
    return snapshot.tasks.map((task) => {
      const relatedCase = caseById.get(task.case_id);
      const caseAudit = auditByCase.get(task.case_id) ?? [];
      const documents = documentsByCase.get(task.case_id) ?? [];
      const label = TASK_STATUS_LABELS[task.status];
      const assignee = memberName(memberById, task.assignee_id);
      const panels: Record<string, DetailPanel> = {
        任务详情: panel([
          technicalField("任务 ID", task.id),
          technicalField("案件标识", task.case_id),
          field("任务类型", taskKindLabel(task.kind)),
          technicalField("任务类型编码", task.kind),
          field("优先级", taskPriorityLabel(task.priority)),
          technicalField("优先级编码", task.priority),
          field("状态", label),
          technicalField("状态编码", task.status),
          field("责任人", assignee),
          technicalField("责任人标识", task.assignee_id),
          field("截止时间", task.due_at),
          field("版本", task.version),
        ]),
        处理记录: caseAudit.length
          ? panel(auditFields(caseAudit.slice(0, 8)))
          : emptyPanel("没有获取到相关案件的业务审计记录。"),
        关联材料: documents.length
          ? panel(
              documents.flatMap((item, index) => [
                field(item.filename, `${roleLabel(item.role)}，${parseLabel(item.parse_status)}`),
                technicalField(`材料 ${index + 1} 标识`, item.id),
                technicalField(`材料 ${index + 1} 角色编码`, item.role),
                technicalField(`材料 ${index + 1} 解析状态编码`, item.parse_status),
              ]),
              null,
              documents.map((item) => ({
                label: `读取 ${item.filename}`,
                href: paths.documentOriginal(item.case_id, item.id),
              })),
            )
          : emptyPanel("没有获取到案件材料。"),
        协作成员: panel([
          field("当前责任人", assignee),
          technicalField("当前责任人标识", task.assignee_id),
          field(
            "案件负责人",
            relatedCase?.profile?.owner_id
              ? memberName(memberById, relatedCase.profile.owner_id)
              : null,
          ),
          technicalField("案件负责人标识", relatedCase?.profile?.owner_id ?? null),
        ]),
      };
      return make({
        id: task.id,
        title: task.title,
        subtitle: suppliedBusinessName(relatedCase?.title, "案件名称未提供"),
        status: task.status,
        updatedAt: task.updated_at,
        caseId: task.case_id,
        runId: relatedCase?.latest_run?.id ?? null,
        href: caseHref(task.case_id, relatedCase?.latest_run?.id ?? null),
        panels,
        task,
        assignment: { assignee, dueAt: task.due_at || null },
        statusLabel: label,
      });
    });

  if (module === "remediation")
    return snapshot.remediations.map((item) => {
      const documentIds = new Set(item.document_ids);
      const documents = (documentsByCase.get(item.case_id) ?? []).filter((document) =>
        documentIds.has(document.id),
      );
      const caseAudit = auditByCase.get(item.case_id) ?? [];
      const label = remediationStatusLabel(item.status);
      const assignee = memberName(memberById, item.assignee_id);
      const panels: Record<string, DetailPanel> = {
        整改详情: panel([
          technicalField("整改 ID", item.id),
          technicalField("案件标识", item.case_id),
          field("状态", label),
          technicalField("状态编码", item.status),
          field("责任人", assignee),
          technicalField("责任人标识", item.assignee_id),
          field("截止时间", item.due_at),
          field("整改措施", item.measure),
          field("最近理由", item.reason),
          field("版本", item.version),
        ]),
        材料与版本: documents.length
          ? panel(
              documents.flatMap((document, index) => [
                field(
                  document.filename,
                  `${roleLabel(document.role)}，${parseLabel(document.parse_status)}`,
                ),
                technicalField(`材料 ${index + 1} 标识`, document.id),
                technicalField(`材料 ${index + 1} 角色编码`, document.role),
                technicalField(`材料 ${index + 1} 解析状态编码`, document.parse_status),
                technicalField(`材料 ${index + 1} 摘要`, document.digest),
              ]),
              null,
              documents.map((document) => ({
                label: `读取 ${document.filename}`,
                href: paths.documentOriginal(document.case_id, document.id),
              })),
            )
          : emptyPanel("暂无关联材料。"),
        复核记录: panel(
          [
            technicalField("复核运行", item.verification_run_id),
            technicalField("复核尝试", item.verification_attempt_id),
            technicalField("原始运行", item.run_id),
            technicalField("原始尝试", item.attempt_id),
          ],
          null,
          [
            {
              label: "打开原始审查",
              href: caseHref(item.case_id, item.run_id),
            },
            ...(item.verification_run_id
              ? [
                  {
                    label: "打开复核审查",
                    href: caseHref(item.case_id, item.verification_run_id),
                  },
                ]
              : []),
          ],
        ),
        操作历史: caseAudit.length
          ? panel(auditFields(caseAudit.slice(0, 8)))
          : emptyPanel("没有获取到相关案件的审计历史。"),
      };
      return make({
        id: item.id,
        title: item.measure,
        subtitle: suppliedBusinessName(item.case_title, "案件名称未提供"),
        status: item.status,
        updatedAt: item.updated_at,
        caseId: item.case_id,
        runId: item.run_id,
        href: caseHref(item.case_id, item.run_id),
        panels,
        task: null,
        assignment: { assignee, dueAt: item.due_at },
        statusLabel: label,
      });
    });

  if (module === "reports")
    return snapshot.reports.map((item) => {
      const status = "已生成";
      const links = [
        {
          label: "查看 HTML 报告",
          href: paths.report(item.case_id, item.id, "html"),
        },
        {
          label: "查看 JSON 报告",
          href: paths.report(item.case_id, item.id, "json"),
        },
      ];
      const panels: Record<string, DetailPanel> = {
        报告预览: panel(
          [
            field("案件", suppliedBusinessName(item.case_title, "案件名称未提供")),
            technicalField("案件标识", item.case_id),
            field("报告版本", item.version),
            field("生成时间", item.created_at),
          ],
          "报告显示生成时保存的内容，不会随材料更新而改变。",
          links,
        ),
        发现与决定: panel([], "查看报告正文中的发现和审查判断，请打开 HTML 或 JSON 报告。", links),
        版本与来源: panel(
          [field("报告版本", item.version), field("报告状态", status)],
          "报告正文保留了用于校验完整性的摘要，业务视图不显示该摘要。",
        ),
        导出记录: panel([field("生成时间", item.created_at)], null, links),
      };
      return make({
        id: item.id,
        reference: `审查报告 v${item.version}`,
        title: `${suppliedBusinessName(item.case_title, "案件名称未提供")}，审查报告 v${item.version}`,
        subtitle: suppliedBusinessName(item.case_title, "案件名称未提供"),
        status,
        updatedAt: item.created_at,
        caseId: item.case_id,
        runId: item.run_id,
        href: paths.report(item.case_id, item.id, "html"),
        panels,
        task: null,
        statusLabel: status,
      });
    });

  if (module === "evidence")
    return snapshot.documents.map((item) => {
      const parsed = item.parsed_document;
      const label = parseLabel(item.parse_status);
      const integrity =
        parsed === null
          ? "尚未生成解析结果"
          : parsed.original_digest === item.digest
            ? "原件摘要与解析来源一致"
            : "原件摘要与解析来源不一致";
      const links = [
        {
          label: "读取原件",
          href: paths.documentOriginal(item.case_id, item.id),
        },
      ];
      const relatedCase = caseById.get(item.case_id);
      const panels: Record<string, DetailPanel> = {
        原文预览: panel(
          [
            field("文件名", item.filename),
            field("已记录文件类型", fileTypeLabel(item.media_type)),
            technicalField("文件类型标识", item.media_type),
            field("字节数", item.size),
            field("解析状态", label),
            technicalField("解析状态编码", item.parse_status),
          ],
          "原件按案件权限实时读取；PDF 页数及未返回的页面信息不作估算。",
          links,
        ),
        引用片段: panel(
          [
            field("案件", suppliedBusinessName(item.case_title, "案件名称未提供")),
            technicalField("案件标识", item.case_id),
            technicalField("解析产物", parsed?.id ?? null),
          ],
          "原文引用属于具体的审查记录。请打开审查工作区查看被引用的内容。",
          relatedCase?.latest_run
            ? [
                {
                  label: "查看审查引用",
                  href: caseHref(item.case_id, relatedCase.latest_run.id),
                },
              ]
            : links,
        ),
        来源与身份: panel([
          technicalField("材料 ID", item.id),
          field("角色", roleLabel(item.role)),
          technicalField("角色编码", item.role),
          technicalField("原件摘要", item.digest),
          field("上传时间", item.created_at),
          technicalField("解析器标识", parsed?.parser_id ?? null),
          technicalField("解析版本", parsed?.parser_version ?? null),
        ]),
        使用记录: relatedCase?.latest_run
          ? panel(
              [
                technicalField("最新运行", relatedCase.latest_run.id),
                field("最新状态", runLabel(relatedCase.latest_run.state)),
                technicalField("最新状态编码", relatedCase.latest_run.state),
                field("更新时间", relatedCase.latest_run.updated_at),
              ],
              "查看完整的历史引用，请打开各次审查的工作区。",
              [
                {
                  label: "打开最近审查",
                  href: caseHref(item.case_id, relatedCase.latest_run.id),
                },
              ],
            )
          : emptyPanel("此案件暂无审查记录。"),
        完整性校验: panel(
          [
            technicalField("材料 ID", item.id),
            technicalField("解析产物 ID", parsed?.id ?? null),
            technicalField("原件摘要", item.digest),
            technicalField("解析来源原件摘要", parsed?.original_digest ?? null),
            technicalField("归一化内容摘要", parsed?.normalized_digest ?? null),
            field("校验结果", integrity),
          ],
          "这里比较原件摘要与已保存的解析来源摘要。解析结果编号和正文摘要也来自已保存的材料版本；没有解析结果时，状态为未校验。",
        ),
      };
      return make({
        id: item.id,
        title: item.filename,
        subtitle: suppliedBusinessName(item.case_title, "案件名称未提供"),
        status: item.parse_status,
        updatedAt: item.created_at,
        caseId: item.case_id,
        runId: relatedCase?.latest_run?.id ?? null,
        href: links[0]?.href ?? null,
        panels,
        task: null,
        mediaType: item.media_type,
        statusLabel: label,
      });
    });

  if (module === "executions")
    return snapshot.runs.map((item) => {
      const usage = item.usage;
      const label = runLabel(item.state);
      const panels: Record<string, DetailPanel> = {
        运行概览: panel(
          [
            field("案件", suppliedBusinessName(item.case_title, "案件名称未提供")),
            technicalField("案件标识", item.case_id),
            field("运行状态", label),
            technicalField("运行状态编码", item.state),
            field("开始时间", item.started_at),
            field("结束时间", item.finished_at),
            field("创建时间", item.created_at),
            field("更新时间", item.updated_at),
          ],
          null,
          [
            {
              label: "打开完整执行工作区",
              href: caseHref(item.case_id, item.id),
            },
          ],
        ),
        调用时间轴: panel(
          [
            field("实际调用数", usage?.calls ?? null),
            field("用量未知调用数", usage?.unknown_calls ?? null),
            field("已记录来源", usage ? `${usage.sources.length} 项` : null),
            ...(usage?.sources.map((source, index) =>
              technicalField(`来源 ${index + 1} 标识`, source),
            ) ?? []),
          ],
          "可在审查工作区查看已保存的执行事件。",
          [{ label: "查看执行事件", href: caseHref(item.case_id, item.id) }],
        ),
        输入与输出: panel(
          [
            field("输入 tokens", usage?.input_tokens ?? null),
            field("输出 tokens", usage?.output_tokens ?? null),
            field("总 tokens", usage?.total_tokens ?? null),
            field("成本", usage?.cost === null || usage === null ? null : usage.cost),
          ],
          "没有返回的用量保持未知，不会推算。",
        ),
        执行日志: panel(
          [
            field("状态", label),
            technicalField("状态编码", item.state),
            field("开始时间", item.started_at),
            field("结束时间", item.finished_at),
          ],
          "打开审查工作区，查看这次审查保存的执行事件。",
          [{ label: "查看运行记录", href: caseHref(item.case_id, item.id) }],
        ),
      };
      return make({
        id: item.id,
        title: suppliedBusinessName(item.case_title, "案件名称未提供"),
        subtitle:
          item.updated_at != null ? `更新于 ${formatDateTime(item.updated_at)}` : "审查记录",
        status: item.state,
        updatedAt: item.updated_at,
        caseId: item.case_id,
        runId: item.id,
        href: caseHref(item.case_id, item.id),
        panels,
        task: null,
        statusLabel: label,
      });
    });

  if (module === "knowledge")
    return snapshot.knowledge.map((item) => {
      const panels = knowledgePanels(item, memberById);
      const label = businessSourceTypeLabel(item.source_type);
      return make({
        id: item.version_id,
        knowledgeId: item.id,
        knowledgeVersion: item.version,
        title: item.title,
        subtitle: `${label}，${item.version}`,
        status: item.source_type,
        updatedAt: item.created_at,
        caseId: null,
        runId: null,
        href: null,
        panels,
        task: null,
        statusLabel: label,
      });
    });

  if (module === "organization")
    return presentOrganizationMembers(snapshot.members).map((item) => {
      const fields = [
        technicalField("身份 ID", item.id),
        field("显示姓名", suppliedBusinessName(item.display_name, "姓名未提供")),
        field("角色", actorRoleLabel(item.role)),
        technicalField("角色编码", item.role),
        field("租户", "租户名称未提供"),
        technicalField("租户 ID", item.tenant_id),
        field("组织", shownOrganization(item.org_id)),
        technicalField("组织 ID", item.org_id),
      ];
      const roleAndOrganization = `${actorRoleLabel(item.role)}，${shownOrganization(item.org_id)}`;
      const memberEvents = [...(auditByActor.get(item.id) ?? [])]
        .sort((left, right) => right.at.localeCompare(left.at))
        .slice(0, 8);
      const panels: Record<string, DetailPanel> = {
        成员信息: panel(fields),
        角色与权限: panel(
          [
            field("角色", actorRoleLabel(item.role)),
            technicalField("角色编码", item.role),
            field("租户", "租户名称未提供"),
            technicalField("租户 ID", item.tenant_id),
            field("组织", shownOrganization(item.org_id)),
            technicalField("组织 ID", item.org_id),
          ],
          "这些信息来自公开成员目录。访问案件时，系统仍会逐次检查权限。",
        ),
        案件授权: panel(
          [
            technicalField("身份 ID", item.id),
            field("角色", actorRoleLabel(item.role)),
            technicalField("角色编码", item.role),
            field("租户", "租户名称未提供"),
            technicalField("租户 ID", item.tenant_id),
            field("组织", shownOrganization(item.org_id)),
            technicalField("组织 ID", item.org_id),
          ],
          "成员信息不含每个案件的授权明细；具体可查看范围以服务端授权为准。",
        ),
        活动记录: memberEvents.length
          ? panel(
              auditFields(memberEvents, true),
              "以下是工作台中与该成员关联的业务审计记录，不包含登录或 HTTP 访问日志。",
              [{ label: "查看审计事件", href: "/workbench/audit" }],
            )
          : emptyPanel("没有获取到与该成员关联的业务审计记录。"),
      };
      return make({
        id: item.id,
        title: suppliedBusinessName(item.display_name, "姓名未提供"),
        subtitle: roleAndOrganization,
        status: "",
        updatedAt: null,
        caseId: null,
        runId: null,
        href: null,
        panels,
        task: null,
        statusLabel: roleAndOrganization,
      });
    });

  if (module === "templates")
    return snapshot.templates.map((item) => {
      const fields = item.fields.map((entry) => ({
        key: entry.key,
        label: suppliedBusinessName(entry.label, "字段名称未提供"),
        typeLabel: templateFieldTypeLabel(entry.type),
        requirementLabel: entry.required ? "必填" : "选填",
        typeCode: entry.type,
      }));
      const fieldRows = fields.flatMap((entry, index) => [
        field(entry.label, `${entry.typeLabel}，${entry.requirementLabel}`),
        technicalField(`字段 ${index + 1} 标识`, entry.key),
        technicalField(`字段 ${index + 1} 类型编码`, entry.typeCode),
      ]);
      const panels: Record<string, DetailPanel> = {
        模板预览: panel([
          field("模板", item.name),
          technicalField("ID", item.id),
          field("版本", item.version),
          technicalField("摘要", item.digest),
        ]),
        字段定义: panel(fieldRows),
        使用记录: panel([], "可在案件详情中查看该案件保存的生成记录。", [
          { label: "打开案件中心查看生成记录", href: "/cases" },
        ]),
        版本记录: panel(
          [field("当前版本", item.version), technicalField("内容摘要", item.digest)],
          "",
        ),
      };
      return make({
        id: item.id,
        title: item.name,
        subtitle: `版本 ${item.version}`,
        status: "状态未提供",
        updatedAt: null,
        caseId: null,
        runId: null,
        href: null,
        panels,
        task: null,
        templateFields: fields,
        statusLabel: item.version || "版本未提供",
      });
    });

  if (module === "tools")
    return snapshot.tools.map((item) => {
      const name = toolName(item);
      const label = toolStatusLabel(item.last_status);
      const capabilityFields = item.capabilities.map((capability, index) =>
        technicalField(`能力 ${index + 1} 标识`, capability),
      );
      const panels: Record<string, DetailPanel> = {
        工具信息: panel([
          technicalField("工具 ID", item.id),
          field("名称", name),
          technicalField("来源名称原值", item.name),
          field("说明", item.description),
          field("最近状态", label),
          technicalField("最近状态编码", item.last_status),
        ]),
        输入与输出: panel(
          [field("能力", `${item.capabilities.length} 项`), ...capabilityFields],
          "暂无单次调用的输入和输出正文。",
        ),
        权限与预算: panel(
          [field("登记能力", `${item.capabilities.length} 项`), ...capabilityFields],
          "公开的工具信息不包含权限与预算。",
        ),
        调用记录: panel(
          [
            field("已统计调用", item.calls),
            field("最近状态", label),
            technicalField("最近状态编码", item.last_status),
          ],
          "请打开相关审查查看已保存的执行事件。",
        ),
      };
      return make({
        id: item.id,
        title: name,
        subtitle: item.description,
        status: item.last_status ?? "未报告",
        updatedAt: null,
        caseId: null,
        runId: null,
        href: null,
        panels,
        task: null,
        statusLabel: label,
      });
    });

  return snapshot.audit.map((item) => {
    const caseLabel = auditCaseName(item);
    const action = businessActionLabel(item.action);
    const actor = suppliedBusinessName(item.actor_name, "操作人姓名未提供");
    const status = "已记录";
    const relatedAudit = item.case_id === null ? [] : (auditByCase.get(item.case_id) ?? []);
    const panels: Record<string, DetailPanel> = {
      事件详情: panel([
        technicalField("事件标识", item.id),
        field("资源范围", caseLabel),
        technicalField("案件标识", item.case_id),
        field("操作", action),
        technicalField("操作编码", item.action),
        field("操作人", actor),
        field("时间", item.at),
        field("摘要", item.summary),
      ]),
      变更内容: panel(
        [
          field("操作", action),
          technicalField("操作编码", item.action),
          field("摘要", item.summary),
        ],
        "只呈现服务端保存的审计摘要。",
      ),
      来源上下文: panel([
        field("资源范围", caseLabel),
        technicalField("案件标识", item.case_id),
        technicalField("操作人标识", item.actor_id),
        technicalField("操作编码", item.action),
      ]),
      关联事件:
        item.case_id === null
          ? emptyPanel("平台级事件没有案件关联。")
          : relatedAudit.length > 1
            ? panel(auditFields(relatedAudit.slice(0, 12)))
            : emptyPanel("没有获取到该案件的其他审计记录。"),
    };
    return make({
      id: item.id,
      title: action,
      actorId: item.actor_id,
      auditActor: actor,
      subtitle: caseLabel,
      status,
      updatedAt: item.at,
      caseId: item.case_id,
      runId: null,
      href: item.case_id === null ? null : caseHref(item.case_id, null),
      panels,
      task: null,
      statusLabel: status,
    });
  });
}

function tabNotice(module: WorkbenchModuleKey, tab: string): string | null {
  if (module === "tasks" && tab === "我发起的")
    return "这里显示你发起的任务。早期任务可能没有创建人记录。";
  if (module === "evidence" && tab === "引用片段")
    return "原文引用属于具体的审查和执行记录。请从材料详情进入对应的审查工作区。";
  if (module === "organization" && tab === "组织架构") return "成员按所属组织列出。";
  if (module === "organization" && tab === "角色权限") return "成员的角色和组织。";
  if (module === "audit" && tab === "操作日志")
    return "这里显示与当前用户有关的业务审计记录，不是 HTTP 访问日志。";
  if (module === "audit" && tab === "访问记录") return "工作台的业务审计记录不包含 HTTP 访问日志。";

  return null;
}

function tabMatches(
  module: WorkbenchModuleKey,
  tab: string,
  record: SearchableRecord,
  actorId: string | undefined,
): boolean {
  if (module === "tasks") {
    if (tab === "我的待办")
      return (
        record.task !== null &&
        record.task.assignee_id === actorId &&
        record.task.status !== "completed"
      );
    if (tab === "已完成") return record.task?.status === "completed";
    if (tab === "我发起的") return record.task?.created_by === actorId;
  }
  if (module === "remediation") {
    if (tab === "待整改") return record.status === "open" || record.status === "reopened";
    if (tab === "待复核") return record.status === "submitted";
    if (tab === "已关闭") return record.status === "closed";
  }
  if (module === "audit" && tab === "操作日志") {
    return actorId !== undefined && record.actorId === actorId;
  }

  if (module === "audit" && tab === "访问记录") return false;
  return true;
}

function statusTone(status: string, module: WorkbenchModuleKey): StatusTone {
  if (module === "knowledge") return "neutral";
  if (module === "evidence") return parseTone(status);
  if (module === "executions") return runTone(status);
  if (module === "tools") {
    if (status === "completed") return "good";
    if (status === "failed") return "bad";
    return "neutral";
  }
  if (status === "ready" || status === "closed" || status === "completed") return "good";
  if (status === "unavailable" || status === "failed" || status === "high") return "bad";
  if (status === "unknown" || status === "submitted" || status === "open" || status === "reopened")
    return "attention";
  return "neutral";
}

function emptyMessageFor(module: WorkbenchModuleKey, tab: string): string {
  if (module === "remediation") {
    if (tab === "待整改") return "当前没有待整改事项";
    if (tab === "待复核") return "当前没有待复核事项";
    return "暂无已关闭的整改事项";
  }
  if (module === "reports") return "暂无审查报告";
  if (module === "knowledge") return "暂无知识条目";
  if (module === "templates") return "暂无合同模板";
  if (module === "tasks") return "当前没有任务";
  return "暂无记录";
}

type RecordProjection = {
  allRecords: readonly WorkbenchRecord[];
  list(input: { tab: string; search: string; actorId: string | undefined }): {
    records: WorkbenchRecord[];
    notice: string | null;
    emptyMessage: string;
  };
  knowledgeDetails(knowledge: Knowledge): Record<string, DetailPanel>;
};

export function projectWorkbenchRecords(
  module: WorkbenchModuleKey,
  snapshot: WorkbenchSnapshot | undefined,
): RecordProjection {
  const memberById = new Map(snapshot?.members.map((item) => [item.id, item.display_name]));
  const allRecords = snapshot ? buildRecords(snapshot, module, memberById) : [];

  return {
    allRecords,
    list({ tab, search, actorId }) {
      const queryText = search.trim().toLocaleLowerCase("zh-CN");
      if (module === "knowledge" && tab === "检索测试" && queryText === "") {
        const prompt = "输入关键词检索制度标题与正文。";
        return { records: [], notice: prompt, emptyMessage: prompt };
      }
      return {
        records: allRecords.filter(
          (record) =>
            tabMatches(module, tab, record, actorId) && record.searchText.includes(queryText),
        ),
        notice: module === "knowledge" && queryText ? null : tabNotice(module, tab),
        emptyMessage: queryText ? "没有匹配的记录。" : emptyMessageFor(module, tab),
      };
    },
    knowledgeDetails(knowledge) {
      return knowledgePanels(knowledge, memberById);
    },
  };
}
