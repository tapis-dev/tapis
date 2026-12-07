import { useState } from "react";
import { Lightbulb, RefreshCw } from "lucide-react";

const TIPS = [
  "Press X to toggle X-Ray bounding boxes over every extracted field.",
  "Press Cmd/Ctrl + Enter to approve and sync the active document immediately.",
  "Use J and K to step down and up through the document review queue without touching your mouse.",
  "Try Dry-Run Sample inside YAML Pipeline Studio to test CEL rules without writing to SQLite.",
  "Enable Auto-Route in the top bar to classify mixed uploads via YAML routing.match_keywords.",
];

interface LoadingIndicatorProps {
  message: string;
}

export function LoadingIndicator({ message }: LoadingIndicatorProps) {
  const [tipIdx, setTipIdx] = useState<number>(() => Math.floor(Math.random() * TIPS.length));

  return (
    <div className="loading-strip" role="status" aria-live="polite">
      <div className="loading-strip-main">
        <span className="loading-spinner-dot" aria-hidden="true" />
        <div className="loading-strip-copy">
          <strong>{message}</strong>
          <span className="loading-strip-tip">
            <Lightbulb size={13} aria-hidden="true" />
            <span>{TIPS[tipIdx % TIPS.length]}</span>
          </span>
        </div>
      </div>
      <button
        type="button"
        className="btn btn-sm"
        onClick={() => setTipIdx((i) => (i + 1) % TIPS.length)}
      >
        <RefreshCw size={11} aria-hidden="true" />
        Tip
      </button>
    </div>
  );
}
