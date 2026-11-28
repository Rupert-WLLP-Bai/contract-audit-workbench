// File metadata (manifest mirror):
// Purpose: Loads frozen workbench reports and evidence originals in short-lived actor-scoped queries and releases original-file object URLs on removal.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-28
// Updated: 2026-11-28
// Revision: r1
// Copyright: See LICENSE
// End file metadata.

import { useQuery } from "@tanstack/react-query";
import { Alert, Button } from "antd";
import { useCallback, useState } from "react";
import { paths } from "../../api/paths";

// Detail tabs recheck access on each visit and discard protected data on close.
const previewQueryOptions = {
  gcTime: 0,
  networkMode: "always",
  refetchOnMount: "always",
  refetchOnReconnect: false,
  refetchOnWindowFocus: false,
  retry: false,
} as const;

const reportError = "报告正文请求失败";
const originalError = "原件读取失败";

async function fetchPreview(
  path: string,
  signal: AbortSignal,
  failureMessage: string,
  headers?: HeadersInit,
): Promise<Response> {
  const response = await fetch(path, { credentials: "same-origin", signal, headers });
  if (!response.ok) throw new Error(`${failureMessage}（HTTP ${response.status}）`);
  return response;
}

function previewErrorMessage(error: unknown, fallback: string): string {
  return error instanceof Error ? error.message : fallback;
}

export function FrozenReportPreview({
  actorScope,
  caseId,
  reportId,
}: {
  actorScope: string;
  caseId: string;
  reportId: string;
}) {
  const preview = useQuery({
    ...previewQueryOptions,
    queryKey: ["workbench-preview", "report", actorScope, caseId, reportId],
    queryFn: async ({ signal }) => {
      const response = await fetchPreview(
        paths.report(caseId, reportId, "html"),
        signal,
        reportError,
        {
          Accept: "text/html",
        },
      );
      return response.text();
    },
  });
  if (preview.isPending || preview.isFetching) return <p role="status">正在加载报告正文…</p>;
  if (preview.isError) {
    return (
      <Alert
        type="error"
        showIcon
        title={previewErrorMessage(preview.error, reportError)}
        action={
          <Button type="primary" htmlType="button" onClick={() => void preview.refetch()}>
            重试
          </Button>
        }
      />
    );
  }
  return (
    <iframe className="module-report-frame" title="报告正文预览" sandbox="" srcDoc={preview.data} />
  );
}

export function OriginalEvidencePreview({
  actorScope,
  caseId,
  documentId,
  filename,
  mediaType,
}: {
  actorScope: string;
  caseId: string;
  documentId: string;
  filename: string;
  mediaType: string;
}) {
  const image = mediaType.startsWith("image/");
  const supported = image || mediaType === "application/pdf";
  const preview = useQuery({
    ...previewQueryOptions,
    queryKey: ["workbench-preview", "original", actorScope, caseId, documentId, mediaType],
    enabled: supported,
    queryFn: async ({ signal }) => {
      const response = await fetchPreview(
        paths.documentOriginal(caseId, documentId),
        signal,
        originalError,
      );
      return response.blob();
    },
  });
  if (!supported)
    return <p className="module-evidence-note">该文件格式不提供内嵌预览，请使用“读取原件”。</p>;
  if (preview.isPending || preview.isFetching) return <p role="status">正在加载原件预览…</p>;
  if (preview.isError)
    return (
      <Alert type="error" showIcon title={previewErrorMessage(preview.error, originalError)} />
    );
  return <OriginalEvidenceAsset blob={preview.data} filename={filename} image={image} />;
}

function OriginalEvidenceAsset({
  blob,
  filename,
  image,
}: {
  blob: Blob;
  filename: string;
  image: boolean;
}) {
  const [objectUrlError, setObjectUrlError] = useState<string | null>(null);
  const attach = useCallback(
    (element: HTMLImageElement | HTMLIFrameElement | null) => {
      if (!element) return;
      let url: string;
      try {
        url = URL.createObjectURL(blob);
      } catch (error) {
        setObjectUrlError(previewErrorMessage(error, originalError));
        return;
      }
      element.src = url;
      return () => URL.revokeObjectURL(url);
    },
    [blob],
  );
  if (objectUrlError !== null) return <Alert type="error" showIcon title={objectUrlError} />;
  if (image) return <img className="module-evidence-image" ref={attach} alt={filename} />;
  return (
    <iframe
      className="module-evidence-frame"
      ref={attach}
      title={`${filename}原件预览`}
      sandbox=""
    />
  );
}
