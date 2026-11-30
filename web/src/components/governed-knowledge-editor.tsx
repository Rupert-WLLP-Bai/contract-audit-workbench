// File metadata (manifest mirror):
// Purpose: Edits governed knowledge content and bounded contract-template fields with type-specific validation, exact source bindings and accessible form feedback.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-28
// Updated: 2026-11-28
// Revision: r7
// Copyright: See LICENSE
// End file metadata.

import { Alert, Button, Input, Select } from "antd";
import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { ApiError, errorMessage, statusLabel } from "../api/http";
import {
  getGovernedKnowledge,
  listGovernedKnowledge,
  type KnowledgeCondition,
  type KnowledgeContent,
  type KnowledgeKind,
  type KnowledgePlaybookClause,
  type KnowledgeRef,
  type KnowledgeSpan,
  type KnowledgeSummary,
  type PlaybookTemplateRef,
  type KnowledgeTemplateField,
  type KnowledgeTemplateFieldType,
} from "../api/governed-knowledge";
import { listTemplates } from "../api/endpoints";
import { useSession } from "../api/queries";
import { useRulePack, useRulePacks } from "../api/rulepack-queries";
import type { RulePackSummary } from "../api/rulepacks";
import { actorReadContextKey } from "../domain/actor-read-context";
import {
  businessCapabilityLabel,
  businessScopeLabel,
  businessSourceTypeLabel,
} from "../domain/business-labels";
import { contractTypeLabel } from "../domain/review";
import { toLocalInputValue, toUtcInstant } from "./local-datetime";
import { TechnicalDetail } from "./technical-detail";

export interface KnowledgeFormIssue {
  id: string;
  message: string;
}
const kinds: { value: KnowledgeKind; label: string }[] = [
  { value: "policy", label: "政策制度" },
  { value: "guidance", label: "操作指引" },
  { value: "exception", label: "例外" },
  { value: "experience", label: "审查经验" },
  { value: "template", label: "合同模板" },
  { value: "playbook", label: "审查手册" },
];
const conditionFields = [
  { value: "org_id", label: "组织 ID" },
  { value: "case_id", label: "案件 ID" },
  { value: "business_line", label: "业务线" },
  { value: "scenario", label: "业务场景" },
  { value: "contract_type", label: "合同类型" },
  { value: "business_status", label: "业务状态" },
];

export function emptyKnowledgeContent(): KnowledgeContent {
  return {
    knowledge_id: "",
    version: "",
    kind: "policy",
    title: "",
    body: "",
    summary: "",
    source_type: "reference",
    source_reference: "",
    scope: { business_line: "", scenario: "", contract_type: "" },
    valid_from: "",
    valid_until: "",
    applicability: [],
    exclusions: [],
    binding: {
      pack_id: "",
      pack_version: "",
      pack_content_hash: "",
      pack_snapshot_digest: "",
      compiler_ref: "governed-rulepack/v1",
      rule_ids: [],
      source_spans: [],
      candidate_diff: "",
      validation_evidence: "",
    },
  };
}

function lines(value: string): string[] {
  return value.split("\n");
}
function textOrEmpty(value: string | undefined): string {
  return value ?? "";
}
function linesOrEmpty(value: string[] | undefined): string {
  return (value ?? []).join("\n");
}
function lookupError(error: unknown): string {
  if (!(error instanceof ApiError)) return errorMessage(error);
  const status = statusLabel(error.status);
  const details =
    error.details == null
      ? ""
      : `；${typeof error.details === "string" ? error.details : JSON.stringify(error.details)}`;
  return `${error.message}（${error.code}；${status}）${details}`;
}
function Field({
  id,
  label,
  issues,
  children,
}: {
  id: string;
  label: string;
  issues: KnowledgeFormIssue[];
  children: ReactNode;
}) {
  const issue = issues.find((entry) => entry.id === id);
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      {children}
      {issue && (
        <span id={`${id}-error`} className="workflow-error">
          {issue.message}
        </span>
      )}
    </div>
  );
}
function errorProps(id: string, issues: KnowledgeFormIssue[]) {
  return issues.some((issue) => issue.id === id)
    ? { "aria-invalid": true as const, "aria-describedby": `${id}-error` }
    : {};
}

function requiredIssue(
  issues: KnowledgeFormIssue[],
  id: string,
  label: string,
  text: string | undefined,
): void {
  if (!text?.trim()) issues.push({ id, message: `请填写${label}` });
}

function validateRequiredFields(issues: KnowledgeFormIssue[], value: KnowledgeContent): void {
  requiredIssue(issues, "knowledge-id", "知识 ID", value.knowledge_id);
  requiredIssue(issues, "knowledge-version", "新版本号", value.version);
  requiredIssue(issues, "knowledge-title", "标题", value.title);
  requiredIssue(issues, "knowledge-summary", "摘要", value.summary);
  requiredIssue(issues, "knowledge-body", "正文", value.body);
  requiredIssue(issues, "knowledge-source-reference", "来源说明", value.source_reference);
  requiredIssue(issues, "knowledge-line", "业务线", value.scope.business_line);
  requiredIssue(issues, "knowledge-scenario", "业务场景", value.scope.scenario);
  requiredIssue(issues, "knowledge-contract", "合同类型", value.scope.contract_type);
  requiredIssue(issues, "knowledge-from", "生效时间", value.valid_from);
  requiredIssue(issues, "knowledge-until", "失效时间", value.valid_until);
}

function validateWindow(issues: KnowledgeFormIssue[], value: KnowledgeContent): void {
  if (
    value.valid_from &&
    value.valid_until &&
    Date.parse(value.valid_until) <= Date.parse(value.valid_from)
  )
    issues.push({ id: "knowledge-until", message: "失效时间必须晚于生效时间" });
}

function validateScope(issues: KnowledgeFormIssue[], value: KnowledgeContent): void {
  if (value.scope.case_id && !value.scope.org_id)
    issues.push({ id: "knowledge-org", message: "限定案件时需要填写所属组织 ID" });
  if (
    value.source_case_id &&
    value.kind !== "experience" &&
    value.scope.case_id !== value.source_case_id
  )
    issues.push({ id: "knowledge-source-case", message: "案件来源的非经验内容必须限定同一个案件" });
}

function validateBinding(issues: KnowledgeFormIssue[], value: KnowledgeContent): void {
  if (!value.binding.pack_id)
    issues.push({ id: "knowledge-pack", message: "请选择已发布的活动规则包" });
  requiredIssue(issues, "knowledge-diff", "候选规则差异", value.binding.candidate_diff);
  requiredIssue(issues, "knowledge-evidence", "验证依据", value.binding.validation_evidence);
  if (!value.binding.source_spans?.length)
    issues.push({ id: "knowledge-spans", message: "至少添加一条规则及对应正文引用" });
}

function validateSpans(issues: KnowledgeFormIssue[], value: KnowledgeContent): void {
  (value.binding.source_spans ?? []).forEach((span, index) => {
    if (!span.rule_id) issues.push({ id: `span-rule-${index}`, message: "请选择规则" });
    if (
      !span.quote ||
      !Number.isInteger(span.start) ||
      span.start < 0 ||
      Array.from(value.body).slice(span.start, span.end).join("") !== span.quote
    )
      issues.push({ id: `span-quote-${index}`, message: "引用文字和起始位置必须与正文一致" });
  });
}

function validateConditions(issues: KnowledgeFormIssue[], value: KnowledgeContent): void {
  for (const group of ["applicability", "exclusions"] as const) {
    (value[group] ?? []).forEach((item, index) => {
      if (!item.equals.trim())
        issues.push({ id: `${group}-value-${index}`, message: "请填写条件值" });
    });
  }
}

function validateException(issues: KnowledgeFormIssue[], value: KnowledgeContent): void {
  if (value.kind !== "exception") return;
  requiredIssue(issues, "knowledge-exception", "例外批准依据", value.exception_basis);
  requiredIssue(issues, "knowledge-org", "限定组织 ID", value.scope.org_id);
}

function validateExperience(issues: KnowledgeFormIssue[], value: KnowledgeContent): void {
  if (value.kind !== "experience") return;
  requiredIssue(issues, "knowledge-source-case", "来源案件 ID", value.source_case_id);
  requiredIssue(issues, "knowledge-candidate", "候选 ID", value.candidate_id);
  requiredIssue(issues, "knowledge-candidate-version", "候选版本 ID", value.candidate_version_id);
  requiredIssue(issues, "knowledge-candidate-hash", "候选内容摘要", value.candidate_content_sha256);
  requiredIssue(issues, "knowledge-review-diff", "候选审阅差异", value.candidate_review_diff);
  if (!value.reviewed_applicability?.some((item) => item.trim()))
    issues.push({ id: "knowledge-reviewed-applicability", message: "请填写审阅后的适用条件" });
  if (!value.reviewed_exclusions?.some((item) => item.trim()))
    issues.push({ id: "knowledge-reviewed-exclusions", message: "请填写审阅后的排除条件" });
  requiredIssue(issues, "knowledge-check-action", "检查动作", value.check_action);
  requiredIssue(issues, "knowledge-minimum-evidence", "最低证据", value.minimum_evidence);
  if (!value.counterexamples?.some((item) => item.trim()))
    issues.push({ id: "knowledge-counterexamples", message: "请填写反例" });
}

function validatePolicyRefs(issues: KnowledgeFormIssue[], value: KnowledgeContent): void {
  if ((value.kind === "experience" || value.kind === "exception") && !value.policy_refs?.length)
    issues.push({ id: "knowledge-policy-refs", message: "请添加政策依赖" });
  (value.policy_refs ?? []).forEach((item, index) => {
    if (!item.knowledge_id || !item.version_id || !item.content_sha256)
      issues.push({
        id: `policy-ref-${index}`,
        message: "请完整填写政策 ID、精确版本 ID 和内容摘要",
      });
  });
}

function validateTemplate(issues: KnowledgeFormIssue[], value: KnowledgeContent): void {
  if (value.kind !== "template") return;
  const template = value.template;
  if (!template) {
    issues.push({ id: "knowledge-template-fields", message: "请填写模板正文和字段" });
    return;
  }
  if (template.body !== value.body)
    issues.push({ id: "knowledge-body", message: "模板正文需要与内容正文一致" });
  if (Array.from(template.body).length > 30000)
    issues.push({ id: "knowledge-body", message: "模板正文不能超过 30000 个字符" });
  if (template.fields.length === 0)
    issues.push({ id: "knowledge-template-fields", message: "至少添加一个模板字段" });
  if (template.fields.length > 32)
    issues.push({ id: "knowledge-template-fields", message: "模板最多支持 32 个字段" });

  const fields = new Set<string>();
  template.fields.forEach((field, index) => {
    if (!/^[a-z][a-z0-9_]{0,63}$/.test(field.key)) {
      issues.push({
        id: `template-field-key-${index}`,
        message: "字段键须以小写字母开头，仅含小写字母、数字和下划线",
      });
    }
    if (fields.has(field.key))
      issues.push({ id: `template-field-key-${index}`, message: "字段键不能重复" });
    fields.add(field.key);
    if (!field.label.trim() || Array.from(field.label).length > 100) {
      issues.push({
        id: `template-field-label-${index}`,
        message: "字段名称不能为空且不能超过 100 个字符",
      });
    }
  });

  const used = new Set<string>();
  const tokens = template.body.match(/{{[^{}]*}}/g) ?? [];
  for (const token of tokens) {
    const key = token.slice(2, -2);
    if (!fields.has(key))
      issues.push({ id: "knowledge-body", message: `正文占位符 ${token} 没有对应字段` });
    used.add(key);
  }
  const stripped = template.body.replace(/{{[^{}]*}}/g, "");
  if (stripped.includes("{{") || stripped.includes("}}"))
    issues.push({ id: "knowledge-body", message: "正文包含未闭合或嵌套的占位符" });
  template.fields.forEach((field, index) => {
    if (!used.has(field.key))
      issues.push({ id: `template-field-key-${index}`, message: "每个字段都必须在正文中使用" });
  });
  if (
    value.playbook ||
    value.binding.pack_id ||
    value.binding.pack_version ||
    value.binding.pack_content_hash ||
    value.binding.pack_snapshot_digest ||
    value.binding.compiler_ref ||
    value.binding.extraction_compiler_ref ||
    value.binding.rule_ids !== null ||
    value.binding.source_spans !== null ||
    value.binding.candidate_diff ||
    value.binding.validation_evidence
  ) {
    issues.push({
      id: "knowledge-template-fields",
      message: "模板不能携带规则包或正文引用，请重新选择模板类型并检查字段",
    });
  }
  if (
    value.applicability !== null ||
    value.exclusions !== null ||
    value.check_action ||
    value.minimum_evidence ||
    value.counterexamples?.length ||
    value.policy_refs?.length ||
    value.exception_basis
  ) {
    issues.push({
      id: "knowledge-template-fields",
      message: "模板不能保留政策、适用条件或例外字段，请重新选择模板类型",
    });
  }
}

function validatePlaybook(issues: KnowledgeFormIssue[], value: KnowledgeContent): void {
  if (value.kind !== "playbook") return;
  const playbook = value.playbook;
  if (!playbook) {
    issues.push({ id: "knowledge-playbook-clauses", message: "请填写手册规则并选择精确模板版本" });
    return;
  }
  const template = playbook.template;
  if (!template.template_id || !template.template_version || !template.template_digest)
    issues.push({ id: "knowledge-playbook-template", message: "请选择一个可用的精确模板版本" });
  if (value.template)
    issues.push({ id: "knowledge-playbook-template", message: "审查手册不能同时携带内嵌模板内容" });
  if (playbook.clauses.length < 1 || playbook.clauses.length > 32)
    issues.push({ id: "knowledge-playbook-clauses", message: "审查手册需要 1 至 32 条规则指导" });

  const boundRules = new Set(value.binding.rule_ids ?? []);
  const sourceRules = new Set((value.binding.source_spans ?? []).map((span) => span.rule_id));
  const seen = new Set<string>();
  playbook.clauses.forEach((clause, index) => {
    if (!clause.rule_id)
      issues.push({ id: `playbook-rule-${index}`, message: "请选择已绑定规则及其来源引用" });
    if (seen.has(clause.rule_id))
      issues.push({ id: `playbook-rule-${index}`, message: "同一规则只能出现一次" });
    seen.add(clause.rule_id);
    if (clause.rule_id && (!boundRules.has(clause.rule_id) || !sourceRules.has(clause.rule_id)))
      issues.push({
        id: `playbook-rule-${index}`,
        message: "规则必须同时存在于规则包绑定和正文引用中",
      });
    const fields: [keyof KnowledgePlaybookClause, string][] = [
      ["standard_clause", "标准条款"],
      ["acceptable_deviation", "可接受偏差"],
      ["hard_constraint", "不可突破的底线"],
      ["proposed_wording", "建议措辞"],
      ["escalation_condition", "升级条件"],
    ];
    for (const [key, label] of fields) {
      const text = clause[key];
      if (!text.trim()) issues.push({ id: `playbook-${key}-${index}`, message: `请填写${label}` });
      else if (Array.from(text).length > 2000)
        issues.push({ id: `playbook-${key}-${index}`, message: `${label}不能超过 2000 个字符` });
    }
  });
}

export function validateKnowledgeDraft(value: KnowledgeContent): KnowledgeFormIssue[] {
  const issues: KnowledgeFormIssue[] = [];
  validateRequiredFields(issues, value);
  validateWindow(issues, value);
  validateScope(issues, value);
  if (value.kind === "template") {
    validateTemplate(issues, value);
  } else if (value.kind !== "legal") {
    validateBinding(issues, value);
    validateSpans(issues, value);
  }
  validatePlaybook(issues, value);
  validateConditions(issues, value);
  validateException(issues, value);
  validateExperience(issues, value);
  validatePolicyRefs(issues, value);
  return issues;
}

function withField<K extends keyof KnowledgeContent>(
  value: KnowledgeContent,
  key: K,
  next: KnowledgeContent[K],
): KnowledgeContent {
  return { ...value, [key]: next };
}

function withSection<K extends "scope" | "binding">(
  value: KnowledgeContent,
  key: K,
  patch: Partial<KnowledgeContent[K]>,
): KnowledgeContent {
  return { ...value, [key]: { ...value[key], ...patch } };
}

function withSpans(value: KnowledgeContent, spans: KnowledgeSpan[]): KnowledgeContent {
  return withSection(value, "binding", {
    source_spans: spans,
    rule_ids: [...new Set(spans.map((span) => span.rule_id).filter(Boolean))],
  });
}

function forKind(value: KnowledgeContent, kind: KnowledgeKind): KnowledgeContent {
  if (kind === "playbook")
    return {
      ...value,
      kind,
      template: undefined,
      exception_basis: undefined,
      check_action: undefined,
      minimum_evidence: undefined,
      counterexamples: undefined,
      policy_refs: undefined,
      reviewed_applicability: undefined,
      reviewed_exclusions: undefined,
      candidate_id: undefined,
      candidate_version_id: undefined,
      candidate_content_sha256: undefined,
      candidate_review_diff: undefined,
      legal_metadata: undefined,
      playbook: value.playbook ?? {
        template: { template_id: "", template_version: "", template_digest: "" },
        clauses: [],
      },
    };
  if (kind !== "template") return { ...value, kind, template: undefined, playbook: undefined };
  return {
    ...value,
    kind,
    applicability: null,
    exclusions: null,
    binding: {
      pack_id: "",
      pack_version: "",
      pack_content_hash: "",
      pack_snapshot_digest: "",
      compiler_ref: "",
      rule_ids: null,
      source_spans: null,
      candidate_diff: "",
      validation_evidence: "",
    },
    template: { body: value.body, fields: [] },
    playbook: undefined,
    exception_basis: undefined,
    check_action: undefined,
    minimum_evidence: undefined,
    counterexamples: undefined,
    policy_refs: undefined,
    reviewed_applicability: undefined,
    reviewed_exclusions: undefined,
    candidate_id: undefined,
    candidate_version_id: undefined,
    candidate_content_sha256: undefined,
    candidate_review_diff: undefined,
    legal_metadata: undefined,
  };
}

function replaceAt<T>(items: readonly T[], index: number, patch: Partial<T>): T[] {
  return items.map((item, i) => (i === index ? { ...item, ...patch } : item));
}

function removeAt<T>(items: readonly T[], index: number): T[] {
  return items.filter((_, i) => i !== index);
}

function publishedPacks(items: RulePackSummary[]): RulePackSummary[] {
  return items.filter((pack) => pack.status === "published" && pack.is_active);
}

function packOptions(
  activePacks: RulePackSummary[],
  binding: KnowledgeContent["binding"],
): { currentKey: string | undefined; options: { value: string; label: string }[] } {
  const options = activePacks.map((pack) => ({
    value: JSON.stringify([pack.id, pack.version]),
    label: `${pack.id} · ${pack.version}`,
  }));
  const currentKey = binding.pack_id
    ? JSON.stringify([binding.pack_id, binding.pack_version])
    : undefined;
  if (currentKey && !options.some((option) => option.value === currentKey))
    options.push({
      value: currentKey,
      label: `${binding.pack_id} · ${binding.pack_version}（原绑定）`,
    });
  return { currentKey, options };
}

function ruleOptions(
  rules:
    | {
        rule_id: string;
        capability_id: string;
        business_scope: { business_line: string; scenario: string; contract_type: string };
      }[]
    | undefined,
  spans: KnowledgeSpan[] | null | undefined,
): { value: string; label: string; searchText: string }[] {
  const options = (rules ?? []).map((rule) => {
    const label = `${businessCapabilityLabel(rule.capability_id)} · ${businessScopeLabel(rule.business_scope.business_line, rule.business_scope.scenario)} / ${contractTypeLabel(rule.business_scope.contract_type)} · 规则标识 ${rule.rule_id}`;
    return {
      value: rule.rule_id,
      label,
      searchText: `${label} ${rule.capability_id} ${rule.business_scope.business_line} ${rule.business_scope.scenario} ${rule.business_scope.contract_type}`,
    };
  });
  for (const span of spans ?? []) {
    if (span.rule_id && !options.some((rule) => rule.value === span.rule_id))
      options.push({
        value: span.rule_id,
        label: `审查项目待核对 · 规则标识 ${span.rule_id}（原绑定）`,
        searchText: span.rule_id,
      });
  }
  return options;
}

function placeQuote(
  body: string,
  quote: string,
  fallbackStart: number,
): Pick<KnowledgeSpan, "quote" | "start" | "end"> {
  const found = body.indexOf(quote);
  const start = quote && found >= 0 ? Array.from(body.slice(0, found)).length : fallbackStart;
  return { quote, start, end: start + Array.from(quote).length };
}

function QueryFailure({
  label,
  error,
  onRetry,
}: {
  label: string;
  error: unknown;
  onRetry: () => void;
}) {
  return (
    <p role="alert" className="workflow-error">
      {label}：{lookupError(error)}{" "}
      <Button htmlType="button" onClick={onRetry}>
        重试
      </Button>
    </p>
  );
}

function SectionIssue({ id, issues }: { id: string; issues: KnowledgeFormIssue[] }) {
  const issue = issues.find((entry) => entry.id === id);
  return (
    <div id={id} tabIndex={-1}>
      {issue && (
        <p role="alert" className="workflow-error">
          {issue.message}
        </p>
      )}
    </div>
  );
}

interface SectionProps {
  value: KnowledgeContent;
  onChange: (value: KnowledgeContent) => void;
  issues: KnowledgeFormIssue[];
  disabled: boolean;
}

type BasicSectionMode = "all" | "source" | "content";

function BasicSection({
  value,
  onChange,
  issues,
  disabled,
  lockedIdentity,
  mode = "all",
}: SectionProps & { lockedIdentity: boolean; mode?: BasicSectionMode }) {
  const set = (patch: Partial<KnowledgeContent>) => onChange({ ...value, ...patch });
  const showSource = mode !== "content";
  const showContent = mode !== "source";
  const kindSourceType = (kind: KnowledgeKind) =>
    kind === "experience"
      ? "human_feedback"
      : value.source_type === "human_feedback"
        ? "reference"
        : value.source_type;
  return (
    <section className="rulepack-editor-section" aria-labelledby="knowledge-basic-heading">
      <h2 id="knowledge-basic-heading">
        {mode === "source"
          ? "依据来源与标识"
          : mode === "content"
            ? "摘要与正文"
            : "知识内容与来源"}
      </h2>
      {showSource && (
        <div className="rulepack-fields">
          <Field id="knowledge-id" label="知识 ID" issues={issues}>
            <Input
              id="knowledge-id"
              {...errorProps("knowledge-id", issues)}
              value={value.knowledge_id}
              readOnly={lockedIdentity}
              disabled={disabled}
              onChange={(event) => set({ knowledge_id: event.target.value })}
            />
          </Field>
          <Field id="knowledge-version" label="版本号" issues={issues}>
            <Input
              id="knowledge-version"
              {...errorProps("knowledge-version", issues)}
              value={value.version}
              disabled={disabled}
              onChange={(event) => set({ version: event.target.value })}
            />
          </Field>
          <Field id="knowledge-kind" label="知识类型" issues={issues}>
            <Select
              id="knowledge-kind"
              style={{ width: "100%" }}
              value={value.kind}
              options={kinds}
              disabled={disabled || lockedIdentity}
              onChange={(kind: KnowledgeKind) =>
                onChange({ ...forKind(value, kind), source_type: kindSourceType(kind) })
              }
            />
          </Field>
          <Field id="knowledge-title" label="标题" issues={issues}>
            <Input
              id="knowledge-title"
              {...errorProps("knowledge-title", issues)}
              value={value.title}
              disabled={disabled}
              onChange={(event) => set({ title: event.target.value })}
            />
          </Field>
          <Field id="knowledge-source-type" label="来源类型" issues={issues}>
            <Select
              id="knowledge-source-type"
              style={{ width: "100%" }}
              value={value.source_type}
              disabled={disabled || value.kind === "experience"}
              options={[
                { value: "reference", label: businessSourceTypeLabel("reference") },
                { value: "synthetic_policy", label: businessSourceTypeLabel("synthetic_policy") },
                ...(value.kind === "experience"
                  ? [{ value: "human_feedback", label: businessSourceTypeLabel("human_feedback") }]
                  : []),
              ]}
              onChange={(source_type: string) => set({ source_type })}
            />
          </Field>
          <Field id="knowledge-source-reference" label="来源说明" issues={issues}>
            <Input
              id="knowledge-source-reference"
              {...errorProps("knowledge-source-reference", issues)}
              value={value.source_reference}
              disabled={disabled}
              onChange={(event) => set({ source_reference: event.target.value })}
            />
          </Field>
          <Field id="knowledge-source-case" label="来源案件 ID（如有）" issues={issues}>
            <Input
              id="knowledge-source-case"
              {...errorProps("knowledge-source-case", issues)}
              value={value.source_case_id ?? ""}
              disabled={disabled}
              onChange={(event) => set({ source_case_id: event.target.value })}
            />
          </Field>
        </div>
      )}
      {showSource && (
        <p className="meta">
          案件来源需由当前管理员具有来源案件访问权限；来源组织及反馈由服务端确认。
        </p>
      )}
      {mode === "content" && value.kind === "experience" && (
        <Field id="knowledge-source-case" label="来源案件 ID（如有）" issues={issues}>
          <Input
            id="knowledge-source-case"
            {...errorProps("knowledge-source-case", issues)}
            value={value.source_case_id ?? ""}
            disabled={disabled}
            onChange={(event) => set({ source_case_id: event.target.value })}
          />
        </Field>
      )}
      {showContent && (
        <Field id="knowledge-summary" label="摘要" issues={issues}>
          <Input.TextArea
            id="knowledge-summary"
            {...errorProps("knowledge-summary", issues)}
            value={value.summary}
            rows={2}
            disabled={disabled}
            onChange={(event) => set({ summary: event.target.value })}
          />
        </Field>
      )}
      {showContent && value.kind !== "template" && (
        <Field id="knowledge-body" label="正文" issues={issues}>
          <Input.TextArea
            id="knowledge-body"
            {...errorProps("knowledge-body", issues)}
            value={value.body}
            rows={6}
            disabled={disabled}
            onChange={(event) => set({ body: event.target.value })}
          />
        </Field>
      )}
    </section>
  );
}

function TemplateSection({ value, onChange, issues, disabled }: SectionProps) {
  const template = value.template ?? { body: value.body, fields: [] };
  const update = (body: string, fields = template.fields) =>
    onChange({ ...value, body, template: { body, fields } });
  const updateField = (index: number, patch: Partial<KnowledgeTemplateField>) =>
    update(template.body, replaceAt(template.fields, index, patch));
  const removeField = (index: number) => update(template.body, removeAt(template.fields, index));
  const addField = () =>
    update(template.body, [
      ...template.fields,
      { key: "", label: "", type: "string", required: true },
    ]);
  const fieldTypeOptions: { value: KnowledgeTemplateFieldType; label: string }[] = [
    { value: "string", label: "文本" },
    { value: "decimal", label: "数字" },
    { value: "date", label: "日期" },
  ];
  return (
    <section className="rulepack-editor-section" aria-labelledby="knowledge-template-heading">
      <h2 id="knowledge-template-heading">模板正文与字段</h2>
      <p className="meta">
        正文仅支持 {"{{field_key}}"}{" "}
        占位符，不会执行表达式。字段键以小写字母开头；每个字段都须在正文中使用。
      </p>
      <Field id="knowledge-body" label="模板正文" issues={issues}>
        <Input.TextArea
          id="knowledge-body"
          {...errorProps("knowledge-body", issues)}
          value={template.body}
          rows={8}
          maxLength={30000}
          showCount
          disabled={disabled}
          onChange={(event) => update(event.target.value)}
        />
      </Field>
      <h3>字段定义（全部必填，最多 32 项）</h3>
      {template.fields.map((field, index) => (
        <div className="rulepack-fields" key={`template-field-${index}`}>
          <Field id={`template-field-key-${index}`} label={`字段键 ${index + 1}`} issues={issues}>
            <Input
              id={`template-field-key-${index}`}
              {...errorProps(`template-field-key-${index}`, issues)}
              value={field.key}
              maxLength={64}
              disabled={disabled}
              onChange={(event) => updateField(index, { key: event.target.value })}
            />
          </Field>
          <Field id={`template-field-label-${index}`} label="显示名称" issues={issues}>
            <Input
              id={`template-field-label-${index}`}
              {...errorProps(`template-field-label-${index}`, issues)}
              value={field.label}
              maxLength={100}
              disabled={disabled}
              onChange={(event) => updateField(index, { label: event.target.value })}
            />
          </Field>
          <Field id={`template-field-type-${index}`} label="字段类型" issues={issues}>
            <Select
              id={`template-field-type-${index}`}
              style={{ width: "100%" }}
              value={field.type}
              options={fieldTypeOptions}
              disabled={disabled}
              onChange={(type: KnowledgeTemplateFieldType) => updateField(index, { type })}
            />
          </Field>
          <span className="meta">必填</span>
          <Button htmlType="button" disabled={disabled} onClick={() => removeField(index)}>
            删除字段 {index + 1}
          </Button>
        </div>
      ))}
      <SectionIssue id="knowledge-template-fields" issues={issues} />
      <Button
        htmlType="button"
        disabled={disabled || template.fields.length >= 32}
        onClick={addField}
      >
        添加字段
      </Button>
    </section>
  );
}

function ConditionSection({
  group,
  value,
  onChange,
  issues,
  disabled,
}: SectionProps & { group: "applicability" | "exclusions" }) {
  const items = value[group] ?? [];
  const setItems = (next: KnowledgeCondition[]) => onChange(withField(value, group, next));
  return (
    <div>
      <h3>{group === "applicability" ? "适用条件（全部满足）" : "排除条件（任一满足即排除）"}</h3>
      {items.map((item, index) => (
        <div className="rulepack-fields" key={index}>
          <Field id={`${group}-field-${index}`} label={`条件 ${index + 1} 字段`} issues={issues}>
            <Select
              id={`${group}-field-${index}`}
              style={{ width: "100%" }}
              value={item.field}
              options={conditionFields}
              disabled={disabled}
              onChange={(field: string) => setItems(replaceAt(items, index, { field }))}
            />
          </Field>
          <Field id={`${group}-value-${index}`} label="等于" issues={issues}>
            <Input
              id={`${group}-value-${index}`}
              {...errorProps(`${group}-value-${index}`, issues)}
              value={item.equals}
              disabled={disabled}
              onChange={(event) =>
                setItems(replaceAt(items, index, { equals: event.target.value }))
              }
            />
          </Field>
          <Button
            htmlType="button"
            disabled={disabled}
            onClick={() => setItems(removeAt(items, index))}
          >
            删除条件 {index + 1}
          </Button>
        </div>
      ))}
      <Button
        htmlType="button"
        disabled={disabled}
        onClick={() => setItems([...items, { field: "business_status", equals: "" }])}
      >
        添加{group === "applicability" ? "适用" : "排除"}条件
      </Button>
    </div>
  );
}

type ScopeSectionMode = "all" | "scope" | "conditions";

function ScopeSection({
  value,
  onChange,
  issues,
  disabled,
  mode = "all",
}: SectionProps & { mode?: ScopeSectionMode }) {
  const setScope = (patch: Partial<KnowledgeContent["scope"]>) =>
    onChange(withSection(value, "scope", patch));
  const showScope = mode !== "conditions";
  const showConditions = mode !== "scope";
  return (
    <section className="rulepack-editor-section" aria-labelledby="knowledge-scope-heading">
      <h2 id="knowledge-scope-heading">
        {mode === "conditions" ? "适用与排除条件" : "适用范围与有效期"}
      </h2>
      {showScope && (
        <div className="rulepack-fields">
          <Field id="knowledge-line" label="业务线" issues={issues}>
            <Input
              id="knowledge-line"
              {...errorProps("knowledge-line", issues)}
              value={value.scope.business_line}
              disabled={disabled}
              onChange={(event) => setScope({ business_line: event.target.value })}
            />
          </Field>
          <Field id="knowledge-scenario" label="业务场景" issues={issues}>
            <Input
              id="knowledge-scenario"
              {...errorProps("knowledge-scenario", issues)}
              value={value.scope.scenario}
              disabled={disabled}
              onChange={(event) => setScope({ scenario: event.target.value })}
            />
          </Field>
          <Field id="knowledge-contract" label="合同类型" issues={issues}>
            <Input
              id="knowledge-contract"
              {...errorProps("knowledge-contract", issues)}
              value={value.scope.contract_type}
              disabled={disabled}
              onChange={(event) => setScope({ contract_type: event.target.value })}
            />
          </Field>
          <Field id="knowledge-org" label="限定组织 ID（可选）" issues={issues}>
            <Input
              id="knowledge-org"
              {...errorProps("knowledge-org", issues)}
              value={value.scope.org_id ?? ""}
              disabled={disabled}
              onChange={(event) => setScope({ org_id: event.target.value })}
            />
          </Field>
          <Field id="knowledge-case" label="限定案件 ID（可选）" issues={issues}>
            <Input
              id="knowledge-case"
              value={value.scope.case_id ?? ""}
              disabled={disabled}
              onChange={(event) => setScope({ case_id: event.target.value })}
            />
          </Field>
          <Field id="knowledge-from" label="生效时间（本地时间）" issues={issues}>
            <Input
              id="knowledge-from"
              {...errorProps("knowledge-from", issues)}
              type="datetime-local"
              step="0.001"
              value={toLocalInputValue(value.valid_from, "millisecond")}
              disabled={disabled}
              onChange={(event) =>
                onChange({ ...value, valid_from: toUtcInstant(event.target.value) })
              }
            />
          </Field>
          <Field id="knowledge-until" label="失效时间（不含，本地时间）" issues={issues}>
            <Input
              id="knowledge-until"
              {...errorProps("knowledge-until", issues)}
              type="datetime-local"
              step="0.001"
              value={toLocalInputValue(value.valid_until, "millisecond")}
              disabled={disabled}
              onChange={(event) =>
                onChange({ ...value, valid_until: toUtcInstant(event.target.value) })
              }
            />
          </Field>
        </div>
      )}
      {showConditions && (
        <ConditionSection
          group="applicability"
          value={value}
          onChange={onChange}
          issues={issues}
          disabled={disabled}
        />
      )}
      {showConditions && (
        <ConditionSection
          group="exclusions"
          value={value}
          onChange={onChange}
          issues={issues}
          disabled={disabled}
        />
      )}
    </section>
  );
}

function SpanSection({
  value,
  onChange,
  issues,
  disabled,
  ruleOptions: options,
}: SectionProps & { ruleOptions: { value: string; label: string; searchText: string }[] }) {
  const spans = value.binding.source_spans ?? [];
  const setSpans = (next: KnowledgeSpan[]) => onChange(withSpans(value, next));
  const changeSpan = (index: number, patch: Partial<KnowledgeSpan>) =>
    setSpans(replaceAt(spans, index, patch));
  return (
    <>
      {spans.map((span, index) => (
        <div className="rulepack-fields" key={index}>
          <Field id={`span-rule-${index}`} label={`引用 ${index + 1} 的规则`} issues={issues}>
            <Select
              id={`span-rule-${index}`}
              {...errorProps(`span-rule-${index}`, issues)}
              style={{ width: "100%" }}
              value={span.rule_id || undefined}
              options={options}
              showSearch={{ optionFilterProp: "searchText" }}
              disabled={disabled}
              onChange={(rule_id: string) => changeSpan(index, { rule_id })}
            />
          </Field>
          <Field id={`span-quote-${index}`} label="正文中的原文" issues={issues}>
            <Input
              id={`span-quote-${index}`}
              {...errorProps(`span-quote-${index}`, issues)}
              value={span.quote}
              disabled={disabled}
              onChange={(event) =>
                changeSpan(index, placeQuote(value.body, event.target.value, span.start))
              }
            />
          </Field>
          <Field id={`span-start-${index}`} label="起始字符位置（从 0 开始）" issues={issues}>
            <Input
              id={`span-start-${index}`}
              type="number"
              min={0}
              value={span.start}
              disabled={disabled}
              onChange={(event) => {
                const start = Number(event.target.value);
                changeSpan(index, { start, end: start + Array.from(span.quote).length });
              }}
            />
          </Field>
          <Button
            htmlType="button"
            disabled={disabled}
            onClick={() => setSpans(removeAt(spans, index))}
          >
            删除引用 {index + 1}
          </Button>
        </div>
      ))}
      <Button
        htmlType="button"
        disabled={disabled}
        onClick={() => setSpans([...spans, { rule_id: "", start: 0, end: 0, quote: "" }])}
      >
        添加规则引用
      </Button>
    </>
  );
}

function BindingSection({ value, onChange, issues, disabled }: SectionProps) {
  const packs = useRulePacks();
  const selectedPack = useRulePack(value.binding.pack_id, value.binding.pack_version);
  const activePacks = publishedPacks(packs.data ?? []);
  const { currentKey, options } = packOptions(activePacks, value.binding);
  const options2 = ruleOptions(selectedPack.data?.manifest.rules, value.binding.source_spans);
  const setBinding = (patch: Partial<KnowledgeContent["binding"]>) =>
    onChange(withSection(value, "binding", patch));
  const selectPack = (key: string) => {
    const pack = activePacks.find((entry) => JSON.stringify([entry.id, entry.version]) === key);
    if (pack)
      setBinding({
        pack_id: pack.id,
        pack_version: pack.version,
        pack_content_hash: pack.content_hash,
        pack_snapshot_digest: pack.snapshot_sha256,
        compiler_ref: "governed-rulepack/v1",
        rule_ids: [],
        source_spans: [],
      });
  };
  return (
    <section className="rulepack-editor-section" aria-labelledby="knowledge-binding-heading">
      <h2 id="knowledge-binding-heading">规则包绑定与正文依据</h2>
      <p>
        选择当前生效规则包，为每条引用规则标明正文原文。校验与发布时服务端会重新核验规则包、范围及有效期。
      </p>
      {packs.isError && (
        <QueryFailure label="规则包列表" error={packs.error} onRetry={() => void packs.refetch()} />
      )}
      {selectedPack.isError && (
        <QueryFailure
          label="规则包详情"
          error={selectedPack.error}
          onRetry={() => void selectedPack.refetch()}
        />
      )}
      <Field id="knowledge-pack" label="已发布并生效的规则包" issues={issues}>
        <Select
          id="knowledge-pack"
          {...errorProps("knowledge-pack", issues)}
          style={{ width: "100%" }}
          value={currentKey}
          options={options}
          loading={packs.isLoading}
          disabled={disabled}
          onChange={selectPack}
        />
      </Field>
      {selectedPack.data && (
        <p className="meta">
          规则包有效期：{selectedPack.data.pack.effective_from} 至{" "}
          {selectedPack.data.pack.effective_until}；内容摘要 {selectedPack.data.pack.content_hash}
        </p>
      )}
      <SectionIssue id="knowledge-spans" issues={issues} />
      <SpanSection
        value={value}
        onChange={onChange}
        issues={issues}
        disabled={disabled}
        ruleOptions={options2}
      />
      <TechnicalDetail
        label="所选规则来源"
        value={
          value.binding.source_spans?.length
            ? JSON.stringify(
                (selectedPack.data?.manifest.rules ?? []).filter((rule) =>
                  (value.binding.rule_ids ?? []).includes(rule.rule_id),
                ),
              )
            : null
        }
      />
      <p className="meta">
        输入原文后会定位首次出现的位置；若原文出现多次，可修改起始字符位置。位置按 Unicode
        字符计算。
      </p>
      <Field id="knowledge-diff" label="候选规则差异说明" issues={issues}>
        <Input.TextArea
          id="knowledge-diff"
          {...errorProps("knowledge-diff", issues)}
          value={value.binding.candidate_diff}
          rows={2}
          disabled={disabled}
          onChange={(event) => setBinding({ candidate_diff: event.target.value })}
        />
      </Field>
      <Field id="knowledge-evidence" label="验证依据" issues={issues}>
        <Input.TextArea
          id="knowledge-evidence"
          {...errorProps("knowledge-evidence", issues)}
          value={value.binding.validation_evidence}
          rows={2}
          disabled={disabled}
          onChange={(event) => setBinding({ validation_evidence: event.target.value })}
        />
      </Field>
    </section>
  );
}

function ExceptionSection({ value, onChange, issues, disabled }: SectionProps) {
  return (
    <section className="rulepack-editor-section">
      <h2>例外批准依据</h2>
      <Field id="knowledge-exception" label="批准依据" issues={issues}>
        <Input.TextArea
          id="knowledge-exception"
          {...errorProps("knowledge-exception", issues)}
          value={value.exception_basis ?? ""}
          rows={3}
          disabled={disabled}
          onChange={(event) => onChange({ ...value, exception_basis: event.target.value })}
        />
      </Field>
    </section>
  );
}

function ExperienceSection({ value, onChange, issues, disabled }: SectionProps) {
  const set = (patch: Partial<KnowledgeContent>) => onChange({ ...value, ...patch });
  return (
    <section className="rulepack-editor-section">
      <h2>经验候选与人工审阅</h2>
      <p>
        填写案件中已生成的精确候选身份，并对内容、范围、反例和依赖进行人工审阅。有效期和政策依赖必须与候选约束一致。
      </p>
      <div className="rulepack-fields">
        <Field id="knowledge-candidate" label="候选 ID" issues={issues}>
          <Input
            id="knowledge-candidate"
            {...errorProps("knowledge-candidate", issues)}
            value={textOrEmpty(value.candidate_id)}
            disabled={disabled}
            onChange={(event) => set({ candidate_id: event.target.value })}
          />
        </Field>
        <Field id="knowledge-candidate-version" label="候选版本 ID" issues={issues}>
          <Input
            id="knowledge-candidate-version"
            {...errorProps("knowledge-candidate-version", issues)}
            value={textOrEmpty(value.candidate_version_id)}
            disabled={disabled}
            onChange={(event) => set({ candidate_version_id: event.target.value })}
          />
        </Field>
        <Field id="knowledge-candidate-hash" label="候选内容 SHA-256" issues={issues}>
          <Input
            id="knowledge-candidate-hash"
            {...errorProps("knowledge-candidate-hash", issues)}
            value={textOrEmpty(value.candidate_content_sha256)}
            disabled={disabled}
            onChange={(event) => set({ candidate_content_sha256: event.target.value })}
          />
        </Field>
      </div>
      <Field id="knowledge-review-diff" label="候选审阅差异" issues={issues}>
        <Input.TextArea
          id="knowledge-review-diff"
          {...errorProps("knowledge-review-diff", issues)}
          rows={3}
          value={textOrEmpty(value.candidate_review_diff)}
          disabled={disabled}
          onChange={(event) => set({ candidate_review_diff: event.target.value })}
        />
      </Field>
      <Field
        id="knowledge-reviewed-applicability"
        label="审阅后的适用条件（每行一项）"
        issues={issues}
      >
        <Input.TextArea
          id="knowledge-reviewed-applicability"
          {...errorProps("knowledge-reviewed-applicability", issues)}
          rows={3}
          value={linesOrEmpty(value.reviewed_applicability)}
          disabled={disabled}
          onChange={(event) => set({ reviewed_applicability: lines(event.target.value) })}
        />
      </Field>
      <Field
        id="knowledge-reviewed-exclusions"
        label="审阅后的排除条件（每行一项）"
        issues={issues}
      >
        <Input.TextArea
          id="knowledge-reviewed-exclusions"
          {...errorProps("knowledge-reviewed-exclusions", issues)}
          rows={3}
          value={linesOrEmpty(value.reviewed_exclusions)}
          disabled={disabled}
          onChange={(event) => set({ reviewed_exclusions: lines(event.target.value) })}
        />
      </Field>
      <Field id="knowledge-check-action" label="检查动作" issues={issues}>
        <Input.TextArea
          id="knowledge-check-action"
          {...errorProps("knowledge-check-action", issues)}
          rows={2}
          value={textOrEmpty(value.check_action)}
          disabled={disabled}
          onChange={(event) => set({ check_action: event.target.value })}
        />
      </Field>
      <Field id="knowledge-minimum-evidence" label="最低证据" issues={issues}>
        <Input.TextArea
          id="knowledge-minimum-evidence"
          {...errorProps("knowledge-minimum-evidence", issues)}
          rows={2}
          value={textOrEmpty(value.minimum_evidence)}
          disabled={disabled}
          onChange={(event) => set({ minimum_evidence: event.target.value })}
        />
      </Field>
      <Field id="knowledge-counterexamples" label="反例（每行一项）" issues={issues}>
        <Input.TextArea
          id="knowledge-counterexamples"
          {...errorProps("knowledge-counterexamples", issues)}
          rows={3}
          value={linesOrEmpty(value.counterexamples)}
          disabled={disabled}
          onChange={(event) => set({ counterexamples: lines(event.target.value) })}
        />
      </Field>
    </section>
  );
}

function policyOptions(items: KnowledgeSummary[]): { value: string; label: string }[] {
  return items
    .filter((item) => item.kind === "policy" && item.active)
    .map((item) => ({
      value: JSON.stringify(item.ref),
      label: `${item.title} · ${item.ref.knowledge_id} v${item.version}`,
    }));
}

function withPolicyRef(refs: KnowledgeRef[] | undefined, item: KnowledgeRef): KnowledgeRef[] {
  const current = refs ?? [];
  return current.some(
    (entry) => entry.knowledge_id === item.knowledge_id && entry.version_id === item.version_id,
  )
    ? current
    : [...current, item];
}

function PolicyPicker({ value, onChange, issues, disabled }: SectionProps) {
  const policies = useQuery({
    queryKey: ["admin", "governed-knowledge", "list"],
    queryFn: ({ signal }) => listGovernedKnowledge(signal),
    retry: false,
  });
  const setRefs = (next: KnowledgeRef[]) => onChange(withField(value, "policy_refs", next));
  const addPolicy = (key: string) => {
    const item = (policies.data ?? []).find((entry) => JSON.stringify(entry.ref) === key);
    if (item) setRefs(withPolicyRef(value.policy_refs, item.ref));
  };
  return (
    <>
      {policies.isError && (
        <QueryFailure
          label="政策列表"
          error={policies.error}
          onRetry={() => void policies.refetch()}
        />
      )}
      <label className="field" htmlFor="knowledge-policy-select">
        从可访问的生效政策添加
        <Select
          id="knowledge-policy-select"
          style={{ width: "100%" }}
          value={undefined}
          placeholder="选择政策版本"
          disabled={disabled}
          options={policyOptions(policies.data ?? [])}
          onChange={addPolicy}
        />
      </label>
      <SectionIssue id="knowledge-policy-refs" issues={issues} />
    </>
  );
}

function PolicyRefsSection({ value, onChange, issues, disabled }: SectionProps) {
  const refs = value.policy_refs ?? [];
  const setRefs = (next: KnowledgeRef[]) => onChange(withField(value, "policy_refs", next));
  return (
    <section className="rulepack-editor-section" aria-labelledby="knowledge-policy-refs-heading">
      <h2 id="knowledge-policy-refs-heading">政策依赖</h2>
      <p>例外和经验需要精确的政策版本。经验的依赖必须与候选记录一致。</p>
      <PolicyPicker value={value} onChange={onChange} issues={issues} disabled={disabled} />
      {refs.map((item, index) => (
        <div className="rulepack-fields" key={index}>
          <Field id={`policy-ref-${index}`} label={`政策 ${index + 1} ID`} issues={issues}>
            <Input
              id={`policy-ref-${index}`}
              {...errorProps(`policy-ref-${index}`, issues)}
              value={item.knowledge_id}
              disabled={disabled}
              onChange={(event) =>
                setRefs(replaceAt(refs, index, { knowledge_id: event.target.value }))
              }
            />
          </Field>
          <Field id={`policy-ref-version-${index}`} label="精确版本 ID" issues={issues}>
            <Input
              id={`policy-ref-version-${index}`}
              value={item.version_id}
              disabled={disabled}
              onChange={(event) =>
                setRefs(replaceAt(refs, index, { version_id: event.target.value }))
              }
            />
          </Field>
          <Field id={`policy-ref-hash-${index}`} label="内容 SHA-256" issues={issues}>
            <Input
              id={`policy-ref-hash-${index}`}
              value={item.content_sha256}
              disabled={disabled}
              onChange={(event) =>
                setRefs(replaceAt(refs, index, { content_sha256: event.target.value }))
              }
            />
          </Field>
          <Button
            htmlType="button"
            disabled={disabled}
            onClick={() => setRefs(removeAt(refs, index))}
          >
            删除政策 {index + 1}
          </Button>
        </div>
      ))}
      <Button
        htmlType="button"
        disabled={disabled}
        onClick={() => setRefs([...refs, { knowledge_id: "", version_id: "", content_sha256: "" }])}
      >
        手动添加政策依赖
      </Button>
    </section>
  );
}

interface PlaybookTemplateOption {
  ref: PlaybookTemplateRef;
  name: string;
  source: "builtin" | "tenant";
  scope?: KnowledgeContent["scope"];
}

function playbookTemplateKey(ref: PlaybookTemplateRef): string {
  return JSON.stringify([ref.template_id, ref.template_version, ref.template_digest]);
}

function templateScopeMatches(
  candidate: KnowledgeContent["scope"] | undefined,
  scope: KnowledgeContent["scope"],
): boolean {
  if (!candidate) return true;
  return (
    (!candidate.org_id || candidate.org_id === scope.org_id) &&
    (!candidate.case_id || candidate.case_id === scope.case_id) &&
    candidate.business_line === scope.business_line &&
    candidate.scenario === scope.scenario &&
    candidate.contract_type === scope.contract_type
  );
}

async function playbookTemplateCatalog(
  scope: KnowledgeContent["scope"],
  signal: AbortSignal,
): Promise<PlaybookTemplateOption[]> {
  const listedTemplates = await listTemplates(scope.case_id, signal);
  const options: PlaybookTemplateOption[] = listedTemplates.map((item) => ({
    ref: {
      template_id: item.id,
      template_version: item.version,
      template_digest: item.digest,
    },
    name: item.name,
    source: item.source === "tenant" ? "tenant" : "builtin",
  }));
  if (scope.case_id) return options;

  const summaries = await listGovernedKnowledge(signal);
  const eligible = summaries.filter(
    (item) =>
      item.kind === "template" &&
      item.status === "published" &&
      item.active &&
      templateScopeMatches(item.scope, scope),
  );
  const versions = await Promise.all(
    eligible.map((item) =>
      getGovernedKnowledge(item.ref.knowledge_id, item.ref.version_id, signal),
    ),
  );
  for (const version of versions) {
    if (
      version.status !== "published" ||
      !version.active ||
      version.content.kind !== "template" ||
      !version.content.template ||
      !templateScopeMatches(version.content.scope, scope)
    )
      continue;
    options.push({
      ref: {
        template_id: version.ref.knowledge_id,
        template_version: version.ref.version_id,
        template_digest: version.ref.content_sha256,
      },
      name: version.content.title,
      source: "tenant",
      scope: version.content.scope,
    });
  }
  return options;
}

function PlaybookSection({ value, onChange, issues, disabled }: SectionProps) {
  const session = useSession("admin");
  const actorScope = actorReadContextKey(session.data ?? null);
  const playbook = value.playbook ?? {
    template: { template_id: "", template_version: "", template_digest: "" },
    clauses: [],
  };
  const templateQuery = useQuery({
    queryKey: [
      "admin",
      "governed-playbook-templates",
      actorScope,
      value.scope.org_id ?? "",
      value.scope.case_id ?? "",
      value.scope.business_line,
      value.scope.scenario,
      value.scope.contract_type,
    ],
    queryFn: ({ signal }) => playbookTemplateCatalog(value.scope, signal),
    enabled: session.isSuccess && session.data !== null,
    retry: false,
  });
  const currentTemplateKey = playbookTemplateKey(playbook.template);
  const selectedTemplate = templateQuery.data?.find(
    (candidate) => playbookTemplateKey(candidate.ref) === currentTemplateKey,
  );
  const validRuleIDs = [...new Set(value.binding.rule_ids ?? [])].filter((ruleID) =>
    value.binding.source_spans?.some((span) => span.rule_id === ruleID),
  );
  const updatePlaybook = (patch: Partial<typeof playbook>) =>
    onChange({ ...value, playbook: { ...playbook, ...patch } });
  const changeClause = (index: number, patch: Partial<KnowledgePlaybookClause>) =>
    updatePlaybook({ clauses: replaceAt(playbook.clauses, index, patch) });

  return (
    <section className="rulepack-editor-section" aria-labelledby="knowledge-playbook-heading">
      <h2 id="knowledge-playbook-heading">审查手册与精确模板版本</h2>
      <p className="meta">
        手册逐条引用已绑定规则和正文来源。内容是审查建议，不会自动确认规则满足、接受偏差或形成法律结论。
      </p>
      {templateQuery.isError ? (
        <Alert
          type="error"
          showIcon
          title="模板目录没有加载"
          description={lookupError(templateQuery.error)}
        />
      ) : null}
      {playbook.template.template_id && templateQuery.isSuccess && !selectedTemplate ? (
        <Alert
          type="warning"
          showIcon
          title="所选模板版本已不在当前可用目录"
          description="系统保留了原精确版本，没有改成同名的新版本。请重新选择后再提交。"
        />
      ) : null}
      <Field id="knowledge-playbook-template" label="治理模板" issues={issues}>
        <Select
          id="knowledge-playbook-template"
          aria-label="审查手册使用的治理模板"
          style={{ width: "100%" }}
          showSearch={{ optionFilterProp: "label" }}
          placeholder="选择平台模板或当前范围已发布的租户模板"
          value={playbook.template.template_id ? currentTemplateKey : undefined}
          loading={session.isLoading || templateQuery.isLoading}
          disabled={disabled || templateQuery.isError || !session.isSuccess}
          allowClear
          options={[
            ...(templateQuery.data ?? []).map((candidate) => ({
              value: playbookTemplateKey(candidate.ref),
              label: `${candidate.name} · ${candidate.source === "tenant" ? "租户" : "平台"}`,
            })),
            ...(playbook.template.template_id && !selectedTemplate
              ? [
                  {
                    value: currentTemplateKey,
                    label: "原选版本已不可用（需重新选择）",
                    disabled: true,
                  },
                ]
              : []),
          ]}
          onChange={(key?: string) => {
            const candidate = templateQuery.data?.find(
              (item) => playbookTemplateKey(item.ref) === key,
            );
            updatePlaybook({
              template: candidate?.ref ?? {
                template_id: "",
                template_version: "",
                template_digest: "",
              },
            });
          }}
        />
      </Field>
      <TechnicalDetail
        label="模板精确版本身份"
        value={playbook.template.template_id ? JSON.stringify(playbook.template) : null}
      />
      {templateQuery.isLoading ? <p role="status">正在读取当前范围可用的模板…</p> : null}
      <p className="meta">
        规则必须同时出现在所选规则包和正文引用中；不要求手册覆盖规则包内的每一条规则。
      </p>
      <SectionIssue id="knowledge-playbook-clauses" issues={issues} />
      {playbook.clauses.map((clause, index) => {
        const selectedRuleStillPresent = validRuleIDs.includes(clause.rule_id);
        const usedElsewhere = new Set(
          playbook.clauses
            .filter((_, itemIndex) => itemIndex !== index)
            .map((item) => item.rule_id),
        );
        const options = validRuleIDs
          .filter((ruleID) => !usedElsewhere.has(ruleID) || ruleID === clause.rule_id)
          .map((ruleID) => ({ value: ruleID, label: ruleID }));
        if (clause.rule_id && !selectedRuleStillPresent)
          options.push({ value: clause.rule_id, label: `${clause.rule_id}（当前绑定中不存在）` });
        return (
          <section className="rulepack-editor-section" key={`playbook-clause-${index}`}>
            <h3>规则指导 {index + 1}</h3>
            <Field id={`playbook-rule-${index}`} label="绑定规则" issues={issues}>
              <Select
                id={`playbook-rule-${index}`}
                aria-label={`规则指导 ${index + 1} 的绑定规则`}
                style={{ width: "100%" }}
                placeholder="选择同时具备规则包绑定和正文引用的规则"
                value={clause.rule_id || undefined}
                options={options}
                disabled={disabled}
                onChange={(rule_id: string) => changeClause(index, { rule_id })}
              />
            </Field>
            {(
              [
                ["standard_clause", "标准条款"],
                ["acceptable_deviation", "可接受偏差"],
                ["hard_constraint", "不可突破的底线"],
                ["proposed_wording", "建议措辞"],
                ["escalation_condition", "升级条件"],
              ] as const
            ).map(([key, label]) => (
              <Field
                key={key}
                id={`playbook-${key}-${index}`}
                label={`${label}（最多 2000 个字符）`}
                issues={issues}
              >
                <Input.TextArea
                  id={`playbook-${key}-${index}`}
                  {...errorProps(`playbook-${key}-${index}`, issues)}
                  value={clause[key]}
                  rows={3}
                  disabled={disabled}
                  onChange={(event) => changeClause(index, { [key]: event.target.value })}
                />
              </Field>
            ))}
            <Button
              htmlType="button"
              disabled={disabled}
              onClick={() => updatePlaybook({ clauses: removeAt(playbook.clauses, index) })}
            >
              删除规则指导 {index + 1}
            </Button>
          </section>
        );
      })}
      <Button
        htmlType="button"
        disabled={disabled || playbook.clauses.length >= 32}
        onClick={() =>
          updatePlaybook({
            clauses: [
              ...playbook.clauses,
              {
                rule_id: "",
                standard_clause: "",
                acceptable_deviation: "",
                hard_constraint: "",
                proposed_wording: "",
                escalation_condition: "",
              },
            ],
          })
        }
      >
        添加规则指导
      </Button>
    </section>
  );
}

export type KnowledgeEditorStep = "source" | "content" | "submit";

export function KnowledgeEditor({
  value,
  onChange,
  issues,
  lockedIdentity,
  disabled,
  step,
}: {
  value: KnowledgeContent;
  onChange: (value: KnowledgeContent) => void;
  issues: KnowledgeFormIssue[];
  lockedIdentity: boolean;
  disabled: boolean;
  step?: KnowledgeEditorStep;
}) {
  if (step === "submit") return null;
  if (step === "source")
    return (
      <div className="rulepack-editor">
        <BasicSection
          value={value}
          onChange={onChange}
          issues={issues}
          lockedIdentity={lockedIdentity}
          disabled={disabled}
          mode="source"
        />
        <ScopeSection
          value={value}
          onChange={onChange}
          issues={issues}
          disabled={disabled}
          mode="scope"
        />
      </div>
    );
  if (step === "content")
    return (
      <div className="rulepack-editor">
        <BasicSection
          value={value}
          onChange={onChange}
          issues={issues}
          lockedIdentity={lockedIdentity}
          disabled={disabled}
          mode="content"
        />
        {value.kind === "template" ? (
          <TemplateSection value={value} onChange={onChange} issues={issues} disabled={disabled} />
        ) : (
          <>
            <ScopeSection
              value={value}
              onChange={onChange}
              issues={issues}
              disabled={disabled}
              mode="conditions"
            />
            <BindingSection value={value} onChange={onChange} issues={issues} disabled={disabled} />
            {value.kind === "playbook" ? (
              <PlaybookSection
                value={value}
                onChange={onChange}
                issues={issues}
                disabled={disabled}
              />
            ) : null}
          </>
        )}
        {value.kind === "exception" && (
          <ExceptionSection value={value} onChange={onChange} issues={issues} disabled={disabled} />
        )}
        {value.kind === "experience" && (
          <ExperienceSection
            value={value}
            onChange={onChange}
            issues={issues}
            disabled={disabled}
          />
        )}
        {value.kind !== "template" && value.kind !== "playbook" && (
          <PolicyRefsSection
            value={value}
            onChange={onChange}
            issues={issues}
            disabled={disabled}
          />
        )}
      </div>
    );
  return (
    <div className="rulepack-editor">
      <BasicSection
        value={value}
        onChange={onChange}
        issues={issues}
        lockedIdentity={lockedIdentity}
        disabled={disabled}
      />
      {value.kind === "template" ? (
        <TemplateSection value={value} onChange={onChange} issues={issues} disabled={disabled} />
      ) : (
        <>
          <ScopeSection value={value} onChange={onChange} issues={issues} disabled={disabled} />
          <BindingSection value={value} onChange={onChange} issues={issues} disabled={disabled} />
          {value.kind === "playbook" ? (
            <PlaybookSection
              value={value}
              onChange={onChange}
              issues={issues}
              disabled={disabled}
            />
          ) : null}
        </>
      )}
      {value.kind === "exception" && (
        <ExceptionSection value={value} onChange={onChange} issues={issues} disabled={disabled} />
      )}
      {value.kind === "experience" && (
        <ExperienceSection value={value} onChange={onChange} issues={issues} disabled={disabled} />
      )}
      {value.kind !== "template" && value.kind !== "playbook" && (
        <PolicyRefsSection value={value} onChange={onChange} issues={issues} disabled={disabled} />
      )}
    </div>
  );
}
