import { Activity, AlertTriangle, Coins, FileCheck2, Zap } from "lucide-react";
import type { Metrics } from "../types";
import type { UIStrings } from "../i18n";

interface KpiStripProps {
  metrics: Metrics;
  t: UIStrings["kpi"];
  ariaLabel: string;
}

export function KpiStrip({ metrics, t, ariaLabel }: KpiStripProps) {
  return (
    <section className="kpi-grid" aria-label={ariaLabel}>
      <div className="kpi-card accent-neon">
        <div className="kpi-head">
          <span>{t.autoRate}</span>
          <span className="kpi-icon-well">
            <Zap size={16} aria-hidden="true" />
          </span>
        </div>
        <div className="kpi-value">{Math.round(metrics.stp_rate * 100)}%</div>
        <div className="kpi-sub">
          {metrics.auto_approved} / {metrics.total_documents} {t.autoSub}
        </div>
      </div>

      <div className="kpi-card">
        <div className="kpi-head">
          <span>{t.needsReview}</span>
          <span className="kpi-icon-well">
            <AlertTriangle size={16} aria-hidden="true" />
          </span>
        </div>
        <div className="kpi-value">{metrics.needs_review}</div>
        <div className="kpi-sub">{t.interceptedSub}</div>
      </div>

      <div className="kpi-card">
        <div className="kpi-head">
          <span>{t.synced}</span>
          <span className="kpi-icon-well">
            <FileCheck2 size={16} aria-hidden="true" />
          </span>
        </div>
        <div className="kpi-value">{metrics.delivered}</div>
        <div className="kpi-sub">
          <Coins size={12} style={{ verticalAlign: "-2px", marginRight: "4px" }} aria-hidden="true" />
          {t.spendPrefix} ${metrics.total_cost_usd.toFixed(4)}
        </div>
      </div>

      <div className="kpi-card">
        <div className="kpi-head">
          <span>{t.learningRules}</span>
          <span className="kpi-icon-well">
            <Activity size={16} aria-hidden="true" />
          </span>
        </div>
        <div className="kpi-value">{metrics.total_corrections}</div>
        <div className="kpi-sub">{t.learningSub}</div>
      </div>
    </section>
  );
}
