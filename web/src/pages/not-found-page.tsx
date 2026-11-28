// File metadata (manifest mirror):
// Purpose: Renders dedicated client and admin unmatched-route states with explicit recovery links, keeping missing routes distinct from authorization or loading failures.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-28
// Revision: r4
// Copyright: See LICENSE
// End file metadata.

import { Space } from "antd";
import { Link } from "react-router";
import { PageStatus } from "../components/page-status";

function NotFoundView({
  title,
  primary,
  primaryLabel,
  secondary,
  secondaryLabel,
}: {
  title: string;
  primary: string;
  primaryLabel: string;
  secondary: string;
  secondaryLabel: string;
}) {
  return (
    <PageStatus
      kind="not-found"
      title={title}
      action={
        <Space wrap>
          <Link to={primary}>{primaryLabel}</Link>
          <Link to={secondary}>{secondaryLabel}</Link>
        </Space>
      }
    />
  );
}

export function NotFoundPage() {
  return (
    <NotFoundView
      title="页面不存在"
      primary="/"
      primaryLabel="返回工作台"
      secondary="/cases"
      secondaryLabel="打开案件中心"
    />
  );
}

export function AdminNotFoundPage() {
  return (
    <NotFoundView
      title="管理页面不存在"
      primary="/admin/settings"
      primaryLabel="返回管理工作台"
      secondary="/admin/rulepacks"
      secondaryLabel="规则包治理"
    />
  );
}
