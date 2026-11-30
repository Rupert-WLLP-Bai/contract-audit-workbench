// File metadata (manifest mirror):
// Purpose: Checks authorized DOCX loading and append-only version saves, and denies saving after the source or authorization changes.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-19
// Updated: 2026-11-30
// Revision: r2
// Copyright: See LICENSE
// End file metadata.

import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { forwardRef, useImperativeHandle } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import DocxWorkspace from "./docx-workspace";
import { OriginalReadError } from "../features/review/original-source";

const mocks = vi.hoisted(() => ({
  upload: vi.fn(),
  read: vi.fn(),
  verify: vi.fn(),
  bind: vi.fn(),
  paragraphs: vi.fn(),
  highlight: vi.fn(),
  clear: vi.fn(),
  scroll: vi.fn(),
}));
vi.mock("@docx-editor.dev/react", () => ({
  DocxEditor: forwardRef(function Editor(
    props: { onChange: (change: { revision: number }) => void; onReady: (editor: unknown) => void },
    ref,
  ) {
    const instance = {
      getParagraphs: mocks.paragraphs,
      setHighlights: mocks.highlight,
      clearHighlights: mocks.clear,
      scrollToBlock: mocks.scroll,
    };
    useImperativeHandle(ref, () => ({
      save: async () => new Uint8Array([1, 2, 3]).buffer,
      getEditor: () => instance,
    }));
    return (
      <>
        <button onClick={() => props.onReady(instance)}>编辑器就绪</button>
        <button onClick={() => props.onChange({ revision: 1 })}>修改正文</button>
      </>
    );
  }),
}));
vi.mock("../api/http", () => ({
  captureCommandContext: () => ({ identity: "actor" }),
  assertCommandContextCurrent: vi.fn(),
  bindIdempotencyCommandContext: mocks.bind,
  errorMessage: () => "请求没有完成",
  requestBytes: mocks.read,
}));
vi.mock("../api/idempotency", () => ({ newIdempotencyKey: () => "retry-key" }));
vi.mock("../api/queries", () => ({ useUploadDocument: () => ({ mutateAsync: mocks.upload }) }));
vi.mock("../features/review/original-source", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../features/review/original-source")>()),
  verifyOriginalDigest: mocks.verify,
}));
const material = {
  current_document_id: "doc-1",
  current_version: 1,
  legacy_selected: false,
  legacy_status: "native" as const,
  material_id: "mat-1",
  purpose: "primary_contract" as const,
  role: "draft_contract" as const,
  selected: true,
};
const noop = () => {};
function open(canSave = true, quote?: string) {
  return render(
    <DocxWorkspace
      caseId="case-1"
      documentId="doc-1"
      filename="合成.docx"
      digest="a"
      material={material}
      canSave={canSave}
      quote={quote}
      onDirty={noop}
      onClose={noop}
    />,
  );
}
beforeEach(() => {
  vi.clearAllMocks();
  mocks.read.mockResolvedValue(new Uint8Array([1]));
  mocks.verify.mockResolvedValue(undefined);
  mocks.upload.mockResolvedValue({ id: "doc-2" });
  mocks.paragraphs.mockReturnValue([]);
  mocks.highlight.mockReturnValue({ applied: 1, unavailable: 0 });
  mocks.scroll.mockReturnValue(true);
});
describe("DOCX workspace", () => {
  it("explains a digest mismatch without mounting or enabling the editor", async () => {
    mocks.verify.mockRejectedValue(
      new OriginalReadError("读取的原件与本次审查材料不一致，未显示标注"),
    );
    open(true, "合同");
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "读取的原件与本次审查材料不一致，未显示标注",
    );
    expect(screen.queryByRole("button", { name: "编辑器就绪" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "下载原件" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "下载修改稿" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "保存为新版本" })).toBeDisabled();
    expect(mocks.upload).not.toHaveBeenCalled();
    expect(mocks.highlight).not.toHaveBeenCalled();
  });
  it("keeps unknown loading failures generic", async () => {
    mocks.verify.mockRejectedValue(new Error("内部细节"));
    open();
    expect(await screen.findByRole("alert")).toHaveTextContent("请求没有完成");
  });
  it("locates a unique accepted Unicode quote once without dirtying, then clears it on editing", async () => {
    const user = userEvent.setup();
    mocks.paragraphs.mockReturnValue([
      {
        blockId: "p1",
        text: "😀合同",
        acceptedText: "😀合同",
        acceptedSpans: [{ start: 0, acceptedStart: 0, length: 4 }],
      },
    ]);
    open(true, "😀合同");
    expect(await screen.findByRole("button", { name: "编辑器就绪" })).toBeInTheDocument();
    expect(mocks.paragraphs).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "编辑器就绪" }));
    expect(mocks.highlight).toHaveBeenCalledWith(
      "review-frozen-quote",
      [expect.objectContaining({ blockId: "p1", start: 0, length: 4, expectedText: "😀合同" })],
      { activeIndex: 0 },
    );
    expect(mocks.scroll).toHaveBeenCalledWith("p1");
    expect(screen.getByRole("button", { name: "保存为新版本" })).toBeDisabled();
    await user.click(screen.getByRole("button", { name: "编辑器就绪" }));
    expect(mocks.highlight).toHaveBeenCalledTimes(1);
    await user.click(screen.getByRole("button", { name: "修改正文" }));
    expect(mocks.clear).toHaveBeenCalledWith("review-frozen-quote");
    await user.click(screen.getByRole("button", { name: "修改正文" }));
    expect(mocks.clear).toHaveBeenCalledTimes(1);
    expect(screen.queryByText(/已定位原文引文/)).not.toBeInTheDocument();
    expect(mocks.upload).not.toHaveBeenCalled();
  });
  it.each([
    ["overlapping", "aaa", "aa", "出现多次"],
    ["missing", "其他", "合同", "未找到"],
    ["hidden gap", "甲隐藏乙", "甲乙", "无法完整标记"],
  ])("does not guess for %s", async (kind, text, quote, message) => {
    const user = userEvent.setup();
    const acceptedText = kind === "hidden gap" ? "甲乙" : text;
    const acceptedSpans =
      kind === "hidden gap"
        ? [
            { start: 0, acceptedStart: 0, length: 1 },
            { start: 3, acceptedStart: 1, length: 1 },
          ]
        : [{ start: 0, acceptedStart: 0, length: text.length }];
    mocks.paragraphs.mockReturnValue([{ blockId: "p1", text, acceptedText, acceptedSpans }]);
    open(true, quote);
    await user.click(await screen.findByRole("button", { name: "编辑器就绪" }));
    expect(screen.getByText(new RegExp(message))).toBeInTheDocument();
    expect(mocks.highlight).not.toHaveBeenCalled();
    expect(mocks.scroll).not.toHaveBeenCalled();
    expect(screen.getByText(quote)).toBeInTheDocument();
  });
  it("stops scanning paragraphs after the second occurrence", async () => {
    const user = userEvent.setup();
    const unread = {
      get acceptedText(): string {
        throw new Error("scanned past duplicate");
      },
    };
    mocks.paragraphs.mockReturnValue([{ acceptedText: "合同" }, { acceptedText: "合同" }, unread]);
    open(true, "合同");
    await user.click(await screen.findByRole("button", { name: "编辑器就绪" }));
    expect(screen.getByText(/引文出现多次/)).toBeInTheDocument();
    expect(mocks.highlight).not.toHaveBeenCalled();
  });
  it("reports a failed scroll and removes the mark", async () => {
    const user = userEvent.setup();
    mocks.paragraphs.mockReturnValue([
      {
        blockId: "p1",
        text: "合同",
        acceptedText: "合同",
        acceptedSpans: [{ start: 0, acceptedStart: 0, length: 2 }],
      },
    ]);
    mocks.scroll.mockReturnValue(false);
    open(true, "合同");
    await user.click(await screen.findByRole("button", { name: "编辑器就绪" }));
    expect(screen.getByText(/无法显示或跳转/)).toBeInTheDocument();
    expect(mocks.clear).toHaveBeenCalledWith("review-frozen-quote");
  });
  it("does not search or show a quote status on ordinary open", async () => {
    const user = userEvent.setup();
    open();
    await user.click(await screen.findByRole("button", { name: "编辑器就绪" }));
    expect(mocks.paragraphs).not.toHaveBeenCalled();
    expect(screen.queryByText(/原文引文/)).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "修改正文" }));
    expect(mocks.clear).not.toHaveBeenCalled();
  });

  it("reads the authorized original and saves edits as a new version of the same material", async () => {
    const user = userEvent.setup();
    open();
    await user.click(await screen.findByRole("button", { name: "修改正文" }));
    await user.click(screen.getByRole("button", { name: "保存为新版本" }));
    await waitFor(() => expect(mocks.upload).toHaveBeenCalledTimes(1));
    expect(mocks.read.mock.calls[0]?.[0]).toBe("/api/cases/case-1/documents/doc-1/original");
    expect(mocks.verify).toHaveBeenCalled();
    expect(mocks.upload.mock.calls[0]?.[0]).toMatchObject({
      role: "draft_contract",
      intent: "replace",
      material_id: "mat-1",
      replaces_document_id: "doc-1",
      idempotency_key: "retry-key",
    });
    expect(await screen.findByText(/新版本已保存/)).toBeInTheDocument();
  });
  it("does not allow saving when authorization or the current version is no longer valid", async () => {
    const user = userEvent.setup();
    open(false);
    await user.click(await screen.findByRole("button", { name: "修改正文" }));
    expect(screen.getByRole("button", { name: "保存为新版本" })).toBeDisabled();
    expect(mocks.upload).not.toHaveBeenCalled();
  });
});
