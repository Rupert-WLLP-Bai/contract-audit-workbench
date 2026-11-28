// File metadata (manifest mirror):
// Purpose: Owns the Ant Design task and knowledge creation forms, including field validation and capture of authorized write inputs.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-28
// Updated: 2026-11-28
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

import { Button, Form, Input, Select } from "antd";
import { useRef, type ComponentRef } from "react";
import { captureCommandContextIfAvailable, sessionIdentityFor } from "../../api/http";
import { useCreateKnowledge, useCreateWorkbenchTask } from "../../api/workbench-queries";
import type { Actor, KnowledgeInput, WorkbenchSnapshot } from "../../api/types";
import { caseSelectPresentation } from "../../components/case-select-presentation";
import { ErrorNotice } from "../../components/error-notice";
import { businessSourceTypeLabel } from "../../domain/business-labels";
import { caseOptionLabel } from "../../domain/case-identity";

type TaskFormValues = {
  caseId: string;
  title: string;
  assigneeId: string;
  dueDate?: string;
};

function formCommandContext(actor: Actor) {
  const context = captureCommandContextIfAvailable();
  return context?.identity === sessionIdentityFor(actor) ? context : null;
}

export function TaskCreateForm({
  actor,
  snapshot,
  onCreated,
  canCreateTask,
}: {
  actor: Actor;
  snapshot: Pick<WorkbenchSnapshot, "cases" | "members">;
  onCreated: () => void;
  canCreateTask: boolean;
}) {
  const [form] = Form.useForm<TaskFormValues>();
  const mountedForm = useRef<ComponentRef<typeof Form<TaskFormValues>>>(null);
  const selectedCaseId = Form.useWatch("caseId", form) ?? "";
  const selectedAssigneeId = Form.useWatch("assigneeId", form) ?? "";
  const create = useCreateWorkbenchTask();
  const submitting = useRef(false);
  const creatableCases = snapshot.cases.filter((item) => item.can_create_task === true);
  function mayAssign(caseId: string, assigneeId: string) {
    return (
      canCreateTask &&
      creatableCases.some((item) => item.id === caseId) &&
      snapshot.members.some((item) => item.id === assigneeId)
    );
  }

  function submit({ caseId, title, assigneeId, dueDate }: TaskFormValues) {
    if (!mountedForm.current || submitting.current || !mayAssign(caseId, assigneeId)) return;
    const context = formCommandContext(actor);
    if (!context) return;
    submitting.current = true;
    create.mutate(
      {
        caseId,
        context,
        input: {
          title: title.trim(),
          kind: "general",
          assignee_id: assigneeId,
          due_at: dueDate ? `${dueDate}T23:59:59+08:00` : null,
          status: "open",
          priority: "medium",
          finding_id: null,
        },
      },
      {
        onSuccess: onCreated,
        onSettled: () => {
          submitting.current = false;
        },
      },
    );
  }

  return (
    <Form<TaskFormValues>
      name="workbench-task"
      className="module-create-form"
      form={form}
      ref={mountedForm}
      layout="vertical"
      initialValues={{ caseId: "", assigneeId: "" }}
      scrollToFirstError={{ focus: true }}
      validateTrigger={[]}
      onFinish={submit}
    >
      <h2>新建任务</h2>
      <Form.Item
        className="module-form-field"
        name="caseId"
        label="关联案件"
        rules={[{ required: true, message: "请选择关联案件。" }]}
      >
        <Select<string>
          {...caseSelectPresentation}
          showSearch={{ optionFilterProp: "label" }}
          options={[
            { value: "", label: "选择案件" },
            ...creatableCases.map((item) => ({
              value: item.id,
              label: caseOptionLabel(item, snapshot.members),
            })),
          ]}
        />
      </Form.Item>
      <Form.Item
        className="module-form-field"
        name="title"
        label="任务名称"
        rules={[{ required: true, message: "请输入任务名称。" }]}
      >
        <Input maxLength={240} />
      </Form.Item>
      <Form.Item
        className="module-form-field"
        name="assigneeId"
        label="责任人"
        rules={[{ required: true, message: "请选择责任人。" }]}
      >
        <Select<string>
          options={[
            { value: "", label: "选择责任人" },
            ...snapshot.members.map((item) => ({
              value: item.id,
              label: `${item.display_name}，${item.role}`,
            })),
          ]}
        />
      </Form.Item>
      <Form.Item className="module-form-field" name="dueDate" label="截止日期">
        <Input type="date" />
      </Form.Item>
      <ErrorNotice error={create.error} />
      {canCreateTask ? (
        <Button
          type="primary"
          htmlType="submit"
          disabled={create.isPending || !mayAssign(selectedCaseId, selectedAssigneeId)}
        >
          {create.isPending ? "正在保存" : "保存任务"}
        </Button>
      ) : null}
    </Form>
  );
}

type KnowledgeFormValues = {
  id?: string;
  title: string;
  version: string;
  sourceType: KnowledgeInput["source_type"];
  effectiveAt?: string;
  body: string;
};

const invalidEffectiveTime = "请输入有效的生效时间。";

function knowledgeEffectiveTime(value: string | undefined): string | null | undefined {
  if (!value) return null;
  const date = new Date(value);
  return Number.isFinite(date.getTime()) ? date.toISOString() : undefined;
}

export function KnowledgeCreateForm({
  actor,
  canSubmit,
  onClose,
}: {
  actor: Actor;
  canSubmit: boolean;
  onClose: () => void;
}) {
  const [form] = Form.useForm<KnowledgeFormValues>();
  const mountedForm = useRef<ComponentRef<typeof Form<KnowledgeFormValues>>>(null);
  const hasContent = Form.useWatch(
    ({ title, body }: Partial<KnowledgeFormValues>) => Boolean(title?.trim() && body?.trim()),
    form,
  );
  const create = useCreateKnowledge();
  const submitting = useRef(false);

  function submit({ id, title, version, sourceType, effectiveAt, body }: KnowledgeFormValues) {
    if (!mountedForm.current || !canSubmit || submitting.current) return;
    const context = formCommandContext(actor);
    if (!context) return;
    const effectiveTime = knowledgeEffectiveTime(effectiveAt);
    if (effectiveTime === undefined) {
      form.setFields([{ name: "effectiveAt", errors: [invalidEffectiveTime] }]);
      form.scrollToField("effectiveAt", { focus: true });
      return;
    }
    const input: KnowledgeInput = {
      id: id?.trim() || undefined,
      title: title.trim(),
      version: version.trim(),
      body: body.trim(),
      source_type: sourceType,
      effective_at: effectiveTime,
    };
    submitting.current = true;
    create.mutate(
      { input, context },
      {
        onSuccess: onClose,
        onSettled: () => {
          submitting.current = false;
        },
      },
    );
  }

  return (
    <Form<KnowledgeFormValues>
      name="workbench-knowledge"
      className="module-create-form"
      form={form}
      ref={mountedForm}
      layout="vertical"
      initialValues={{ version: "1.0.0", sourceType: "synthetic_policy" }}
      scrollToFirstError={{ focus: true }}
      validateTrigger={[]}
      onFinish={submit}
    >
      <h2>新增知识条目</h2>
      <Form.Item className="module-form-field" name="id" label="稳定 ID（可选）">
        <Input />
      </Form.Item>
      <Form.Item
        className="module-form-field"
        name="title"
        label="标题"
        rules={[{ required: true, whitespace: true, message: "请输入标题。" }]}
      >
        <Input />
      </Form.Item>
      <Form.Item
        className="module-form-field"
        name="version"
        label="版本"
        rules={[{ required: true, message: "请输入版本。" }]}
      >
        <Input />
      </Form.Item>
      <Form.Item className="module-form-field" name="sourceType" label="来源类型">
        <Select<KnowledgeFormValues["sourceType"]>
          options={[
            { value: "synthetic_policy", label: businessSourceTypeLabel("synthetic_policy") },
            { value: "reference", label: businessSourceTypeLabel("reference") },
          ]}
        />
      </Form.Item>
      <Form.Item
        className="module-form-field"
        name="effectiveAt"
        label="生效时间"
        validateTrigger="onChange"
        rules={[
          {
            validator: async (_, value?: string) => {
              if (knowledgeEffectiveTime(value) === undefined)
                throw new Error(invalidEffectiveTime);
            },
          },
        ]}
      >
        <Input type="datetime-local" />
      </Form.Item>
      <Form.Item
        className="module-form-field module-form-wide"
        name="body"
        label="全文"
        rules={[{ required: true, whitespace: true, message: "请输入全文。" }]}
      >
        <Input.TextArea rows={7} />
      </Form.Item>
      <ErrorNotice error={create.error} />
      <div className="module-form-actions">
        <Button htmlType="button" onClick={onClose}>
          取消
        </Button>
        <Button
          type="primary"
          htmlType="submit"
          disabled={!canSubmit || create.isPending || !hasContent}
        >
          {create.isPending ? "正在保存" : "保存知识条目"}
        </Button>
      </div>
    </Form>
  );
}
