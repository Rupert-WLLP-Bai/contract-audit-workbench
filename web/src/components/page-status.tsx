// File metadata (manifest mirror):
// Purpose: Renders PageStatus, the page status workbench UI, from the selected case/workspace projection and the module’s query/state inputs; it displays server-derived state and does not establish business authorization or evidence validity.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-28
// Revision: r3
// Copyright: See LICENSE
// End file metadata.

import type { ReactNode } from "react";
import { Empty, Result, Spin } from "antd";

export function PageStatus({
  kind,
  title,
  detail,
  action,
}: {
  kind:
    "loading" | "empty" | "error" | "denied" | "not-found" | "unknown" | "unavailable" | "stale";
  title: string;
  detail?: string;
  action?: ReactNode;
}) {
  if (kind === "loading")
    return (
      <section className="page-status page-status-loading" role="status">
        <Spin />
        <h1>{title}</h1>
      </section>
    );
  if (kind === "empty")
    return (
      <section className="page-status page-status-empty" role="status">
        <Empty
          description={
            <>
              <h2>{title}</h2>
              {detail ? <div>{detail}</div> : null}
            </>
          }
        >
          {action}
        </Empty>
      </section>
    );
  const isAlert = kind === "error" || kind === "denied";
  const status = {
    error: "error",
    denied: "403",
    "not-found": "404",
    unknown: "warning",
    unavailable: "warning",
    stale: "warning",
  } as const;
  return (
    <section role={kind === "not-found" ? undefined : isAlert ? "alert" : "status"}>
      <Result
        className={`page-status page-status-${kind}`}
        status={status[kind]}
        title={<h1>{title}</h1>}
        subTitle={detail}
        extra={action}
      />
    </section>
  );
}
