// File metadata (manifest mirror):
// Purpose: Loads evidence requests across authorized cases and presents receipt status and due/overdue timing from the server projection; it does not infer that unreceived evidence was supplied.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-31
// Updated: 2026-11-28
// Revision: r4
// Copyright: See LICENSE
// End file metadata.

import { Button } from "antd";
import { errorMessage } from "../api/http";
import { useCases } from "../api/queries";
import { EvidenceSLADashboard } from "../components/evidence-sla-dashboard";
import { PageHeading } from "../components/page-patterns";
import { PageStatus } from "../components/page-status";

export function EvidenceSLAPage() {
  const cases = useCases();
  if (cases.isLoading) return <PageStatus kind="loading" title="正在读取授权案件" />;
  if (cases.isError)
    return (
      <PageStatus
        kind="error"
        title="补充材料时效看板没有加载"
        detail={errorMessage(cases.error)}
        action={
          <Button type="primary" onClick={() => void cases.refetch()}>
            重试
          </Button>
        }
      />
    );
  return (
    <section className="page evidence-sla-page">
      <PageHeading title="补充材料时效" />
      <EvidenceSLADashboard cases={cases.data ?? []} />
    </section>
  );
}
