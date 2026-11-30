// File metadata (manifest mirror):
// Purpose: Checks application bootstrap and browser history recovery when a route fails without relying on the failed component library.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-12
// Updated: 2026-11-28
// Revision: r2
// Copyright: See LICENSE
// End file metadata.

import { act, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient } from "@tanstack/react-query";
import * as client from "react-dom/client";
import { Link, Route, Routes, useNavigate } from "react-router";
import { afterEach, expect, it, vi } from "vitest";
import type { ReactNode } from "react";
import * as sessionIdentity from "./api/http";
import * as decisionDrafts from "./hooks/decision-drafts";
import * as evidenceDrafts from "./features/review/evidence-request-drafts";
import { mountApplication } from "./bootstrap";

// Keep real React, the renderer, router and bootstrap; theme setup is outside
// the navigation/recovery contract and CSS variables are absent in this DOM.
vi.mock("antd", () => ({
  ConfigProvider: ({ children }: { children: ReactNode }) => children,
  App: ({ children }: { children: ReactNode }) => children,
}));
vi.mock("@ant-design/cssinjs", () => ({
  StyleProvider: ({ children }: { children: ReactNode }) => children,
}));
vi.mock("react-dom/client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("react-dom/client")>();
  return { ...actual, createRoot: vi.fn(actual.createRoot) };
});

let root: client.Root | undefined;

afterEach(async () => {
  if (root) await act(async () => root?.unmount());
  root = undefined;
  document.getElementById("root")?.remove();
  window.history.replaceState(null, "", "/");
  vi.unstubAllGlobals();
});

it("recovers a render failure after browser Back with a reload of the same evidence address", async () => {
  vi.spyOn(console, "error").mockImplementation(() => undefined);
  vi.stubGlobal(
    "matchMedia",
    vi.fn(() => ({ matches: false })),
  );
  const createRoot = vi.mocked(client.createRoot);
  const reload = vi.spyOn(window.location, "reload").mockImplementation(() => undefined);
  const evidenceAddress = "/workbench/evidence?case_id=case_fixture&tab=citations#source";
  window.history.replaceState(null, "", evidenceAddress);
  document.body.insertAdjacentHTML("beforeend", '<div id="root"></div>');
  let failOnReturn = false;

  function Evidence() {
    if (failOnReturn) throw new TypeError("Cannot read properties of null (reading 'useContext')");
    return <Link to="/subjects">查看主体台账</Link>;
  }
  function Subjects() {
    const navigate = useNavigate();
    return <button onClick={() => navigate(-1)}>返回上一页</button>;
  }

  await act(async () => {
    mountApplication(
      <Routes>
        <Route path="/workbench/evidence" element={<Evidence />} />
        <Route path="/subjects" element={<Subjects />} />
      </Routes>,
    );
  });
  root = createRoot.mock.results[0]?.value;
  const user = userEvent.setup();
  await user.click(await screen.findByRole("link", { name: "查看主体台账" }));
  failOnReturn = true;
  await user.click(await screen.findByRole("button", { name: "返回上一页" }));

  expect(await screen.findByRole("heading", { name: "页面暂时无法显示" })).toBeVisible();
  expect(screen.getByRole("alert")).not.toHaveTextContent("useContext");
  expect(screen.queryByText("Unexpected Application Error!")).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "重新加载当前页面" }));
  await waitFor(() => expect(reload).toHaveBeenCalledOnce());
  expect(window.location.pathname + window.location.search + window.location.hash).toBe(
    evidenceAddress,
  );
});

it("clears session state in order when another tab changes context", () => {
  const clearDecision = vi.spyOn(decisionDrafts, "clearAllDecisionDrafts");
  const invalidate = vi.spyOn(sessionIdentity, "invalidateSessionIdentity");
  const clearEvidence = vi.spyOn(evidenceDrafts, "clearAllEvidenceDrafts");
  const cancel = vi.spyOn(QueryClient.prototype, "cancelQueries");
  const remove = vi.spyOn(QueryClient.prototype, "removeQueries");
  const reset = vi.spyOn(QueryClient.prototype, "resetQueries");
  const signal = "caw:session-context-invalidated";

  window.dispatchEvent(new StorageEvent("storage", { key: "unrelated", newValue: "signal" }));
  expect(reset).not.toHaveBeenCalled();

  window.dispatchEvent(new StorageEvent("storage", { key: signal, newValue: "signal" }));
  window.dispatchEvent(new StorageEvent("storage", { key: signal, oldValue: "signal" }));

  expect(clearDecision).toHaveBeenCalledOnce();
  expect(invalidate).toHaveBeenCalledOnce();
  expect(clearEvidence).toHaveBeenCalledOnce();
  expect(cancel).toHaveBeenCalled();
  expect(remove).toHaveBeenCalled();
  expect(reset).toHaveBeenCalledExactlyOnceWith({ queryKey: ["session"] });
  expect(clearDecision).toHaveBeenCalledBefore(invalidate);
  expect(invalidate).toHaveBeenCalledBefore(clearEvidence);
  expect(clearEvidence).toHaveBeenCalledBefore(cancel);
  expect(cancel).toHaveBeenCalledBefore(remove);
  expect(remove).toHaveBeenCalledBefore(reset);
});
