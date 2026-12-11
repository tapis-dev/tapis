import { useEffect, useRef, useState } from "react";
import * as pdfjsLib from "pdfjs-dist";
import type { BoundingBox, ValidationError } from "../types";

pdfjsLib.GlobalWorkerOptions.workerSrc = new URL(
  "pdfjs-dist/build/pdf.worker.min.mjs",
  import.meta.url
).toString();

export interface PDFViewerLabels {
  prevPage: string;
  nextPage: string;
  pageLabel: string;
  fallbackPrefix: string;
  previewPrefix?: string;
  renderFailed?: string;
}

interface PDFCanvasViewerProps {
  url: string;
  filename: string;
  zoom: number;
  rotation: number;
  boxes: Array<{ field: string; box: BoundingBox }>;
  allBoxes?: Record<string, BoundingBox>;
  activeField: string | null;
  errorByField: Record<string, ValidationError[]>;
  labelForField?: (field: string) => string;
  labels?: PDFViewerLabels;
  onSelectField: (field: string) => void;
}

/**
 * Transforms normalized [0, 1] bounding-box coordinates to match PDF.js
 * clockwise page rotation (0, 90, 180, 270 degrees).
 */
export function rotateNormalizedBox(box: BoundingBox, rotation: number): {
  left: number;
  top: number;
  width: number;
  height: number;
} {
  const norm = ((rotation % 360) + 360) % 360;
  const { x, y, width: w, height: h } = box;
  switch (norm) {
    case 90:
      return { left: 1 - (y + h), top: x, width: h, height: w };
    case 180:
      return { left: 1 - (x + w), top: 1 - (y + h), width: w, height: h };
    case 270:
      return { left: y, top: 1 - (x + w), width: h, height: w };
    default:
      return { left: x, top: y, width: w, height: h };
  }
}

export function PDFCanvasViewer({
  url,
  filename,
  zoom,
  rotation,
  boxes,
  allBoxes,
  activeField,
  errorByField,
  labelForField,
  labels,
  onSelectField,
}: PDFCanvasViewerProps) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const frameRef = useRef<HTMLDivElement | null>(null);
  const [pageCount, setPageCount] = useState<number>(1);
  const [pageNum, setPageNum] = useState<number>(1);
  const [loadError, setLoadError] = useState<string>("");

  const copy: PDFViewerLabels = labels ?? {
    prevPage: "Prev Page",
    nextPage: "Next Page",
    pageLabel: "Page",
    fallbackPrefix: "PDF preview fallback",
  };

  useEffect(() => {
    setPageNum(1);
    setLoadError("");
  }, [url]);

  // Auto-jump to the page containing the active field whenever the reviewer focuses a field.
  useEffect(() => {
    if (!activeField) return;
    const targetBox =
      allBoxes?.[activeField] ?? boxes.find((b) => b.field === activeField)?.box;
    if (!targetBox) return;
    const targetPage = Math.max(1, targetBox.page || 1);
    if (targetPage !== pageNum && targetPage <= pageCount) {
      setPageNum(targetPage);
    }
  }, [activeField, allBoxes, boxes, pageCount, pageNum]);

  // Smoothly scroll the active bounding box into view inside the scrollable canvas stage.
  useEffect(() => {
    if (!activeField || !frameRef.current) return;
    const el = frameRef.current.querySelector<HTMLElement>(
      `[data-bbox-field="${CSS.escape(activeField)}"]`
    );
    if (el) {
      const behavior: ScrollBehavior =
        typeof window !== "undefined" && window.matchMedia?.("(prefers-reduced-motion: reduce)").matches
          ? "auto"
          : "smooth";
      el.scrollIntoView({ behavior, block: "nearest", inline: "nearest" });
    }
  }, [activeField, pageNum]);

  useEffect(() => {
    let cancelled = false;
    let renderTask: { cancel: () => void } | null = null;

    (async () => {
      try {
        const loadingTask = pdfjsLib.getDocument({ url });
        const pdf = await loadingTask.promise;
        if (cancelled) return;
        setPageCount(pdf.numPages);
        const safePage = Math.min(Math.max(1, pageNum), pdf.numPages);
        const page = await pdf.getPage(safePage);
        if (cancelled || !canvasRef.current) return;

        const viewport = page.getViewport({ scale: 1.45 * zoom, rotation });
        const canvas = canvasRef.current;
        const ctx = canvas.getContext("2d");
        if (!ctx) return;

        canvas.width = viewport.width;
        canvas.height = viewport.height;
        const task = page.render({ canvasContext: ctx, viewport, canvas });
        renderTask = task;
        await task.promise;
        if (!cancelled) setLoadError("");
      } catch (err) {
        if (!cancelled) {
          setLoadError(err instanceof Error ? err.message : copy.renderFailed || "Unable to render PDF");
        }
      }
    })();

    return () => {
      cancelled = true;
      if (renderTask) {
        try {
          renderTask.cancel();
        } catch {
          // ignore cancel errors
        }
      }
    };
  }, [url, pageNum, zoom, rotation, copy.renderFailed]);

  if (loadError) {
    return (
      <div style={{ width: "100%" }}>
        <div className="validation-banner" style={{ marginBottom: "0.75rem" }}>
          {copy.fallbackPrefix} ({loadError}):
        </div>
        <iframe
          title={`${copy.previewPrefix || "Preview"}: ${filename}`}
          src={url}
          style={{ width: "100%", height: "640px", border: 0, borderRadius: "6px" }}
        />
      </div>
    );
  }

  const pageBoxes = boxes.filter((b) => (b.box.page || 1) === pageNum);

  return (
    <div style={{ display: "flex", flexDirection: "column", alignItems: "center", gap: "0.65rem" }}>
      {pageCount > 1 && (
        <div className="toolbar-group">
          <button
            type="button"
            className="btn btn-sm"
            disabled={pageNum <= 1}
            onClick={() => setPageNum((p) => Math.max(1, p - 1))}
          >
            {copy.prevPage}
          </button>
          <span className="badge badge-neutral mono">
            {copy.pageLabel} {pageNum} / {pageCount}
          </span>
          <button
            type="button"
            className="btn btn-sm"
            disabled={pageNum >= pageCount}
            onClick={() => setPageNum((p) => Math.min(pageCount, p + 1))}
          >
            {copy.nextPage}
          </button>
        </div>
      )}

      <div className="doc-frame" ref={frameRef}>
        <canvas
          ref={canvasRef}
          role="img"
          aria-label={`${copy.previewPrefix || "Preview"}: ${filename} (${copy.pageLabel} ${pageNum} / ${pageCount})`}
          style={{ display: "block", maxWidth: "100%", height: "auto", borderRadius: "6px" }}
        />
        {pageBoxes.map(({ field, box }) => {
          const hasErr = (errorByField[field]?.length ?? 0) > 0;
          const isActive = activeField === field;
          const rect = rotateNormalizedBox(box, rotation);
          const displayLabel = labelForField ? labelForField(field) : field;
          const flipTagBottom = rect.top < 0.06;
          return (
            <button
              key={field}
              type="button"
              data-bbox-field={field}
              aria-label={displayLabel}
              aria-pressed={isActive}
              title={`${displayLabel} (${field})`}
              className={`bbox-box ${isActive ? "active" : ""} ${hasErr ? "issue" : ""} ${
                flipTagBottom ? "bbox-tag-bottom" : ""
              }`}
              style={{
                left: `${Math.max(0, Math.min(1, rect.left)) * 100}%`,
                top: `${Math.max(0, Math.min(1, rect.top)) * 100}%`,
                width: `${Math.max(0.01, Math.min(1, rect.width)) * 100}%`,
                height: `${Math.max(0.01, Math.min(1, rect.height)) * 100}%`,
              }}
              onClick={() => onSelectField(field)}
            >
              <span className="bbox-tag" aria-hidden="true">{displayLabel}</span>
            </button>
          );
        })}
      </div>
    </div>
  );
}
