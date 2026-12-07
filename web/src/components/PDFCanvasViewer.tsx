import { useEffect, useRef, useState } from "react";
import * as pdfjsLib from "pdfjs-dist";
import type { BoundingBox, ValidationError } from "../types";

pdfjsLib.GlobalWorkerOptions.workerSrc = new URL(
  "pdfjs-dist/build/pdf.worker.min.mjs",
  import.meta.url
).toString();

interface PDFCanvasViewerProps {
  url: string;
  filename: string;
  zoom: number;
  rotation: number;
  boxes: Array<{ field: string; box: BoundingBox }>;
  activeField: string | null;
  errorByField: Record<string, ValidationError[]>;
  onSelectField: (field: string) => void;
}

export function PDFCanvasViewer({
  url,
  filename,
  zoom,
  rotation,
  boxes,
  activeField,
  errorByField,
  onSelectField,
}: PDFCanvasViewerProps) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const [pageCount, setPageCount] = useState<number>(1);
  const [pageNum, setPageNum] = useState<number>(1);
  const [loadError, setLoadError] = useState<string>("");

  useEffect(() => {
    setPageNum(1);
    setLoadError("");
  }, [url]);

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
          setLoadError(err instanceof Error ? err.message : "Unable to render PDF");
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
  }, [url, pageNum, zoom, rotation]);

  if (loadError) {
    return (
      <div style={{ width: "100%" }}>
        <div className="validation-banner" style={{ marginBottom: "0.75rem" }}>
          PDF.js canvas fallback ({loadError}). Showing native browser PDF preview:
        </div>
        <iframe
          title={`Preview of ${filename}`}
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
            Prev Page
          </button>
          <span className="badge badge-neutral mono">
            Page {pageNum} / {pageCount}
          </span>
          <button
            type="button"
            className="btn btn-sm"
            disabled={pageNum >= pageCount}
            onClick={() => setPageNum((p) => Math.min(pageCount, p + 1))}
          >
            Next Page
          </button>
        </div>
      )}

      <div className="doc-frame">
        <canvas ref={canvasRef} style={{ display: "block", maxWidth: "100%", height: "auto", borderRadius: "6px" }} />
        {pageBoxes.map(({ field, box }) => {
          const hasErr = (errorByField[field]?.length ?? 0) > 0;
          const isActive = activeField === field;
          return (
            <div
              key={field}
              className={`bbox-box ${isActive ? "active" : ""} ${hasErr ? "issue" : ""}`}
              style={{
                left: `${box.x * 100}%`,
                top: `${box.y * 100}%`,
                width: `${box.width * 100}%`,
                height: `${box.height * 100}%`,
              }}
              onClick={() => onSelectField(field)}
            >
              <span className="bbox-tag">{field}</span>
            </div>
          );
        })}
      </div>
    </div>
  );
}
