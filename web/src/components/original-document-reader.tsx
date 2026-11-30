// File metadata (manifest mirror):
// Purpose: Presents an authorized source file in its supported original view, preserving integrity verification and original-file controls within the review workspace.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-04
// Updated: 2026-11-20
// Revision: r7
// Copyright: See LICENSE
// End file metadata.

import { createContext, lazy, Suspense, useEffect, useRef, useState, type ReactNode } from "react";
import { Button } from "antd";
import type { SourceQuote } from "../domain/source-annotation";
import { sliceByCodePoints } from "../domain/text";
import "./original-document-reader.css";

export interface OriginalReadScope {
  caseId: string;
  contextKey: string;
  digests: ReadonlyMap<string, string>;
  editableDocumentIds?: ReadonlySet<string>;
  editDocument?: (documentId: string, range?: { start: number; end: number }) => void;
}

export const OriginalSourceContext = createContext<OriginalReadScope | null>(null);
export const OpenOriginalContext = createContext<(() => void) | null>(null);

export function supportsOriginalPreview(filename: string): boolean {
  return /\.(?:pdf|png|jpe?g|docx)$/i.test(filename);
}

const OriginalPageView = lazy(() => import("./original-page-view"));

export function OriginalDocumentReader({
  scope,
  documentId,
  filename,
  digest,
  text,
  quotes,
  hasKeyClauses = false,
  keyClause = null,
  focusRange = null,
  onClearKeyClause,
  immersive = false,
  children,
}: {
  scope: OriginalReadScope;
  documentId: string;
  filename: string;
  digest: string;
  text: string;
  quotes: readonly SourceQuote[];
  hasKeyClauses?: boolean;
  keyClause?: {
    id: string;
    heading: string;
    sourceLabel: string;
    quote: string;
    page: number | null;
    range: { start: number; end: number };
  } | null;
  focusRange?: { start: number; end: number } | null;
  onClearKeyClause?: () => void;
  immersive?: boolean;
  children: ReactNode;
}) {
  const noPage = quotes.length > 0 && quotes.every((quote) => quote.page === null);
  const quoteIdentity = quotes.map((quote) => quote.id).join("\u0000");
  const [mode, setMode] = useState<"original" | "text">(() =>
    noPage || (hasKeyClauses && quotes.length === 0) ? "text" : "original",
  );
  const reader = useRef<HTMLElement>(null);
  const initialKeyClausesShown = useRef(hasKeyClauses);
  useEffect(() => {
    if (hasKeyClauses && !initialKeyClausesShown.current && quotes.length === 0) setMode("text");
    if (hasKeyClauses) initialKeyClausesShown.current = true;
  }, [hasKeyClauses, quotes.length]);
  const keyClauseId = keyClause?.id;
  const effectiveMode = keyClause ? "text" : mode;
  useEffect(() => {
    if (noPage) setMode("text");
  }, [quoteIdentity, noPage]);
  useEffect(() => {
    if (focusRange) setMode("text");
  }, [focusRange?.start, focusRange?.end]);
  useEffect(() => {
    if (effectiveMode !== "text") return;
    const mark = focusRange
      ? reader.current?.querySelector<HTMLElement>(
          `[data-active-source='true'] [data-offset='${focusRange.start}']`,
        )
      : (reader.current?.querySelector<HTMLElement>(
          "[data-active-source='true'] [data-selected-key-clause='true']",
        ) ??
        reader.current?.querySelector<HTMLElement>("[data-active-source='true'] .hit-evidence"));
    const pane = mark?.closest<HTMLElement>(".col-doc");
    if (mark && pane && pane.scrollHeight > pane.clientHeight) {
      pane.scrollTop +=
        mark.getBoundingClientRect().top - pane.getBoundingClientRect().top - pane.clientHeight / 2;
    } else if (mark && (keyClauseId || focusRange) && typeof mark.scrollIntoView === "function") {
      mark.scrollIntoView({ block: "center" });
    }
  }, [effectiveMode, focusRange?.start, keyClauseId, quoteIdentity]);
  const candidateRanges = keyClause ? [keyClause.range] : focusRange ? [focusRange] : quotes;
  const uniqueRanges = candidateRanges.filter(
    (range, index) =>
      candidateRanges.findIndex(
        (other) => other.start === range.start && other.end === range.end,
      ) === index,
  );
  const candidate = uniqueRanges.length === 1 ? uniqueRanges[0] : undefined;
  const editRange =
    candidate && sliceByCodePoints(text, candidate.start, candidate.end)
      ? { start: candidate.start, end: candidate.end }
      : undefined;
  return (
    <section
      ref={reader}
      className="original-document-reader"
      aria-label={`${filename}原件与文字对照`}
    >
      <div className="original-reader-modes" role="group" aria-label="原文显示方式">
        {scope.editableDocumentIds?.has(documentId) && (
          <Button onClick={() => scope.editDocument?.(documentId, editRange)}>
            编辑合同修改稿
          </Button>
        )}
        <Button
          aria-pressed={effectiveMode === "original"}
          disabled={Boolean(keyClause && !onClearKeyClause)}
          onClick={() => {
            if (keyClause) onClearKeyClause?.();
            setMode("original");
          }}
        >
          {immersive ? "原件" : "原件标注"}
        </Button>
        <Button aria-pressed={effectiveMode === "text"} onClick={() => setMode("text")}>
          {immersive ? "文字" : "文字原文"}
        </Button>
      </div>
      {keyClause ? (
        <div className="original-reader-key-clause" aria-label="关键条款原文位置">
          <p role="status">
            已定位“{keyClause.heading}”的原文。
            {keyClause.page === null ? "未记录页码。" : `起始页：第 ${keyClause.page} 页。`}
          </p>
          <blockquote>{keyClause.quote}</blockquote>
        </div>
      ) : null}
      {focusRange && effectiveMode === "text" && !keyClause ? (
        <p className="meta" role="status">
          已按引用位置打开原文；请结合上下文核对这条事实建议。
        </p>
      ) : null}
      {effectiveMode === "text" && keyClause === null && noPage && !immersive ? (
        <p className="meta">引用未记录原件页码，已显示原文中的位置；可切换原件自行核对页码。</p>
      ) : null}
      {effectiveMode === "text" ? (
        <OpenOriginalContext.Provider
          value={
            keyClause && !onClearKeyClause
              ? null
              : () => {
                  if (keyClause) onClearKeyClause?.();
                  setMode("original");
                }
          }
        >
          {children}
        </OpenOriginalContext.Provider>
      ) : (
        <Suspense fallback={<p role="status">正在加载原件阅读器…</p>}>
          <OriginalPageView
            key={`${scope.contextKey}:${scope.caseId}:${documentId}:${digest}`}
            scope={scope}
            documentId={documentId}
            filename={filename}
            digest={digest}
            text={text}
            quotes={quotes}
          />
        </Suspense>
      )}
    </section>
  );
}
