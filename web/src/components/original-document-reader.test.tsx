// File metadata (manifest mirror):
// Purpose: Checks frozen-text navigation when page geometry is unavailable and resets reader selection on document scope changes.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-12
// Updated: 2026-11-30
// Revision: r3
// Copyright: See LICENSE
// End file metadata.

import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { renderWithAntd as render } from "../test/antd";
import { OriginalDocumentReader } from "./original-document-reader";

vi.mock("./original-page-view", () => ({
  default: () => <div data-testid="mock-original-page-view" />,
}));

describe("original document reader", () => {
  it("passes only an explicit or unambiguous frozen range to editing", async () => {
    const user = userEvent.setup();
    const editDocument = vi.fn();
    const scope = {
      caseId: "case",
      contextKey: "actor",
      digests: new Map<string, string>(),
      editableDocumentIds: new Set(["doc"]),
      editDocument,
    };
    const props = {
      scope,
      documentId: "doc",
      filename: "contract.docx",
      digest: "digest",
      text: "😀甲乙甲",
      quotes: [
        { id: "1", quote: "甲", start: 1, end: 2, page: null },
        { id: "2", quote: "乙", start: 2, end: 3, page: null },
      ],
    };
    const view = render(
      <OriginalDocumentReader {...props}>
        <div />
      </OriginalDocumentReader>,
    );
    await user.click(screen.getByRole("button", { name: "编辑合同修改稿" }));
    expect(editDocument).toHaveBeenLastCalledWith("doc", undefined);
    view.rerender(
      <OriginalDocumentReader {...props} focusRange={{ start: 0, end: 2 }}>
        <div />
      </OriginalDocumentReader>,
    );
    await user.click(screen.getByRole("button", { name: "编辑合同修改稿" }));
    expect(editDocument).toHaveBeenLastCalledWith("doc", { start: 0, end: 2 });
    view.rerender(
      <OriginalDocumentReader {...props} quotes={[props.quotes[0]!]}>
        <div />
      </OriginalDocumentReader>,
    );
    await user.click(screen.getByRole("button", { name: "编辑合同修改稿" }));
    expect(editDocument).toHaveBeenLastCalledWith("doc", { start: 1, end: 2 });
    view.rerender(
      <OriginalDocumentReader
        {...props}
        quotes={[props.quotes[0]!, { ...props.quotes[0]!, id: "duplicate" }]}
      >
        <div />
      </OriginalDocumentReader>,
    );
    await user.click(screen.getByRole("button", { name: "编辑合同修改稿" }));
    expect(editDocument).toHaveBeenLastCalledWith("doc", { start: 1, end: 2 });
    view.rerender(
      <OriginalDocumentReader
        {...props}
        focusRange={{ start: 0, end: 2 }}
        keyClause={{
          id: "key",
          heading: "甲",
          sourceLabel: "正文",
          quote: "甲",
          page: null,
          range: { start: 3, end: 4 },
        }}
      >
        <div />
      </OriginalDocumentReader>,
    );
    await user.click(screen.getByRole("button", { name: "编辑合同修改稿" }));
    expect(editDocument).toHaveBeenLastCalledWith("doc", { start: 3, end: 4 });
  });

  it("opens frozen text when the citation has no recorded page", () => {
    render(
      <OriginalDocumentReader
        scope={{ caseId: "case", contextKey: "actor", digests: new Map() }}
        documentId="doc"
        filename="contract.pdf"
        digest="digest"
        text="合同条款"
        quotes={[{ id: "ev", quote: "合同条款", start: 0, end: 4, page: null }]}
      >
        <div data-active-source="true">
          <mark className="hit-evidence">合同条款</mark>
        </div>
      </OriginalDocumentReader>,
    );
    expect(screen.getByText(/引用未记录原件页码/)).toBeInTheDocument();
    expect(screen.getByText("合同条款")).toBeVisible();
    expect(screen.getByRole("button", { name: "文字原文" })).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    expect(screen.getByRole("button", { name: "原件标注" })).toBeEnabled();
  });

  it("scrolls the page to a selected clause when the document pane does not scroll", () => {
    const scroll = vi.spyOn(HTMLElement.prototype, "scrollIntoView").mockImplementation(() => {});
    render(
      <div className="col-doc">
        <OriginalDocumentReader
          scope={{ caseId: "case", contextKey: "actor", digests: new Map() }}
          documentId="doc"
          filename="contract.pdf"
          digest="digest"
          text="付款条款。"
          quotes={[]}
          keyClause={{
            id: "key",
            heading: "付款",
            sourceLabel: "正文片段",
            quote: "付款条款。",
            range: { start: 0, end: 5 },
            page: null,
          }}
        >
          <div data-active-source="true">
            <mark data-selected-key-clause="true">付款条款。</mark>
          </div>
        </OriginalDocumentReader>
      </div>,
    );
    expect(scroll).toHaveBeenCalledWith({ block: "center" });
    scroll.mockRestore();
  });

  it("keeps an unpaged selected key clause on frozen text until the selection is cleared", async () => {
    const user = userEvent.setup();
    const onClearKeyClause = vi.fn();
    const props = {
      scope: { caseId: "case", contextKey: "actor", digests: new Map<string, string>() },
      documentId: "doc",
      filename: "contract.pdf",
      digest: "digest",
      text: "第一条 付款条款。",
      quotes: [],
      keyClause: {
        id: "key-1",
        heading: "付款条款",
        sourceLabel: "正文片段/标题未识别",
        quote: "第一条 付款条款。",
        range: { start: 0, end: 9 },
        page: null,
      },
      onClearKeyClause,
    };
    const view = render(
      <OriginalDocumentReader {...props}>
        <div data-active-source="true">
          <mark className="hit-key-clause" data-selected-key-clause="true">
            第一条 付款条款。
          </mark>
        </div>
      </OriginalDocumentReader>,
    );

    expect(screen.getByText(/未记录页码/)).toBeInTheDocument();
    expect(view.container.querySelector("mark.hit-key-clause")).toBeVisible();
    expect(screen.queryByTestId("mock-original-page-view")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "原件标注" }));
    expect(onClearKeyClause).toHaveBeenCalledOnce();
    view.rerender(
      <OriginalDocumentReader {...props} keyClause={null}>
        <div data-active-source="true">
          <mark className="hit-key-clause">第一条 付款条款。</mark>
        </div>
      </OriginalDocumentReader>,
    );
    expect(await screen.findByTestId("mock-original-page-view")).toBeInTheDocument();
  });
});
