import { useState } from "react";
import { Lightbulb, RefreshCw } from "lucide-react";
import type { UIStrings } from "../i18n";

interface LoadingIndicatorProps {
  message: string;
  t: UIStrings["loading"];
}

export function LoadingIndicator({ message, t }: LoadingIndicatorProps) {
  const [tipIdx, setTipIdx] = useState<number>(() => Math.floor(Math.random() * t.tips.length));

  return (
    <div className="loading-strip" role="status" aria-live="polite">
      <div className="loading-strip-main">
        <span className="loading-spinner-dot" aria-hidden="true" />
        <div className="loading-strip-copy">
          <strong>{message}</strong>
          <span className="loading-strip-tip">
            <Lightbulb size={14} aria-hidden="true" />
            <span>{t.tips[tipIdx % t.tips.length]}</span>
          </span>
        </div>
      </div>
      <button
        type="button"
        className="btn btn-sm"
        onClick={() => setTipIdx((i) => (i + 1) % t.tips.length)}
      >
        <RefreshCw size={12} aria-hidden="true" />
        {t.nextTip}
      </button>
    </div>
  );
}
