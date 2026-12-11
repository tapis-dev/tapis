import { lazy, Suspense, useCallback, useEffect, useId, useMemo, useRef, useState } from "react";
import {
  Brain,
  CheckCircle2,
  Clock,
  Database,
  FileCode2,
  FlaskConical,
  Globe,
  Inbox,
  Keyboard,
  LogOut,
  Plus,
  RefreshCw,
  RotateCw,
  ScanEye,
  ShieldAlert,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  Upload,
  XCircle,
  ZoomIn,
  ZoomOut,
} from "lucide-react";
import { AuthLockScreen } from "./components/AuthLockScreen";
import { CorrectionsView } from "./components/CorrectionsView";
import { DeliveriesView } from "./components/DeliveriesView";
import { DocumentQueuePanel } from "./components/DocumentQueuePanel";
import { KeyboardShortcutsModal } from "./components/KeyboardShortcutsModal";
import { KpiStrip } from "./components/KpiStrip";
import { LoadingIndicator } from "./components/LoadingIndicator";
import { ModalDialog } from "./components/ModalDialog";
import { TapisBrandMark } from "./components/TapisBrandMark";
import {
  SUPPORTED_LOCALES,
  applyDocumentLocale,
  getCachedMessages,
  loadLocaleMessages,
  readSavedLocale,
  saveLocale,
} from "./i18n";
import {
  ORDERED_FIELDS,
  computeMathProof,
  humanizeField,
  isEUFieldSpec,
  isValidISODate,
  orderedItemColumns,
  parseLocaleNumber,
  toBool,
  toNum,
} from "./lib/workbenchUtils";

const PDFCanvasViewer = lazy(() =>
  import("./components/PDFCanvasViewer").then((m) => ({ default: m.PDFCanvasViewer }))
);
const PipelinesView = lazy(() =>
  import("./components/PipelinesView").then((m) => ({ default: m.PipelinesView }))
);
const EvalView = lazy(() =>
  import("./components/EvalView").then((m) => ({ default: m.EvalView }))
);
const SettingsView = lazy(() =>
  import("./components/SettingsView").then((m) => ({ default: m.SettingsView }))
);
import type { Locale, UIStrings } from "./i18n";
import { apiDownload, apiFetch, registerUnauthorizedHandler } from "./lib/api";
import type {
  BoundingBox,
  CorrectionRecord,
  DeliveryRecord,
  DocumentDetail,
  DocumentRecord,
  FieldSpec,
  Metrics,
  PipelineConfig,
  ValidationError,
} from "./types";

type ActiveTab = "workbench" | "memory" | "deliveries" | "pipelines" | "evals" | "settings";

type PendingNavAction =
  | { type: "doc"; id: string }
  | { type: "tab"; tab: ActiveTab }
  | { type: "pipeline"; pipeline: string }
  | { type: "filter"; filter: string };

const IS_MAC = typeof navigator !== "undefined" && /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent);

function scrollBehavior(): ScrollBehavior {
  if (typeof window !== "undefined" && window.matchMedia?.("(prefers-reduced-motion: reduce)").matches) {
    return "auto";
  }
  return "smooth";
}

function TapisMark({ variant = "rail" }: { variant?: "rail" | "hero" }) {
  if (variant === "hero") {
    return (
      <div className="brand-mark-hero" aria-hidden="true">
        <TapisBrandMark size={28} />
      </div>
    );
  }
  return (
    <div className="brand-mark" aria-hidden="true">
      <TapisBrandMark size={20} />
    </div>
  );
}

function DocStatusBadge({
  status,
  labels,
}: {
  status: string;
  labels: UIStrings["statuses"];
}) {
  const label = (labels as Record<string, string>)[status] ?? humanizeField(status.toLowerCase());
  switch (status) {
    case "DELIVERED":
    case "APPROVED_AUTO":
    case "APPROVED_HUMAN":
      return (
        <span className="badge badge-neon">
          <CheckCircle2 size={12} aria-hidden="true" />
          {label}
        </span>
      );
    case "NEEDS_REVIEW":
      return (
        <span className="badge badge-warn">
          <Clock size={12} aria-hidden="true" />
          {label}
        </span>
      );
    case "REJECTED":
    case "DELIVERY_FAILED":
      return (
        <span className="badge badge-danger">
          <XCircle size={12} aria-hidden="true" />
          {label}
        </span>
      );
    default:
      return <span className="badge badge-neutral">{label}</span>;
  }
}

function queueTone(status: string): string {
  if (status === "DELIVERED" || status === "APPROVED_AUTO" || status === "APPROVED_HUMAN") {
    return "tone-approved";
  }
  if (status === "REJECTED" || status === "DELIVERY_FAILED") {
    return "tone-blocked";
  }
  return "tone-pending";
}

export default function App() {
  const [authChecked, setAuthChecked] = useState<boolean>(false);
  const [authRequired, setAuthRequired] = useState<boolean>(false);
  const [multiUser, setMultiUser] = useState<boolean>(false);
  const [authenticated, setAuthenticated] = useState<boolean>(true);
  const [authUser, setAuthUser] = useState<string>("");
  const [authRole, setAuthRole] = useState<string>("");
  const [authUsernameInput, setAuthUsernameInput] = useState<string>("");
  const [authInput, setAuthInput] = useState<string>("");
  const [authError, setAuthError] = useState<string>("");
  const [authBusy, setAuthBusy] = useState<boolean>(false);
  const authUserId = useId();
  const authInputId = useId();

  const [activeTab, setActiveTab] = useState<ActiveTab>("workbench");
  const [locale, setLocale] = useState<Locale>(() => readSavedLocale());
  const [autoRouteUpload, setAutoRouteUpload] = useState<boolean>(false);
  const [sseConnected, setSseConnected] = useState<boolean>(false);
  const [pipelines, setPipelines] = useState<PipelineConfig[]>([]);
  const [activePipeline, setActivePipeline] = useState<string>("supplier_invoices");
  const [statusFilter, setStatusFilter] = useState<string>("NEEDS_REVIEW");
  const [queueQuery, setQueueQuery] = useState<string>("");
  const [queueSort, setQueueSort] = useState<"newest" | "name">("newest");
  const [docs, setDocs] = useState<DocumentRecord[]>([]);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [detail, setDetail] = useState<DocumentDetail | null>(null);
  const [metrics, setMetrics] = useState<Metrics | null>(null);
  const [corrections, setCorrections] = useState<CorrectionRecord[]>([]);
  const [deliveries, setDeliveries] = useState<DeliveryRecord[]>([]);

  const [formData, setFormData] = useState<Record<string, unknown>>({});
  const [initialSnapshot, setInitialSnapshot] = useState<Record<string, unknown>>({});
  const [initialErrorFields, setInitialErrorFields] = useState<string[]>([]);
  const [reviewNote, setReviewNote] = useState<string>("");
  const [saveMemory, setSaveMemory] = useState<boolean>(true);
  const [showExceptionBox, setShowExceptionBox] = useState<boolean>(false);
  const [exceptionReason, setExceptionReason] = useState<string>("");
  const [rejectModalOpen, setRejectModalOpen] = useState<boolean>(false);
  const [rejectReason, setRejectReason] = useState<string>("");
  const [pendingNav, setPendingNav] = useState<PendingNavAction | null>(null);
  const [shortcutsOpen, setShortcutsOpen] = useState<boolean>(false);
  const [deleteCorrectionTarget, setDeleteCorrectionTarget] = useState<CorrectionRecord | null>(null);
  const [deletingCorrection, setDeletingCorrection] = useState<boolean>(false);
  const [activeField, setActiveField] = useState<string | null>(null);
  const [validationErrors, setValidationErrors] = useState<ValidationError[]>([]);
  const [statusMsg, setStatusMsg] = useState<string>("");
  const [statusTone, setStatusTone] = useState<"success" | "error">("success");
  const [busy, setBusy] = useState<boolean>(false);
  const [busyLabel, setBusyLabel] = useState<string>("");
  const [zoom, setZoom] = useState<number>(1);
  const [rotation, setRotation] = useState<number>(0);
  const [xrayBoxes, setXrayBoxes] = useState<boolean>(false);
  const [dragging, setDragging] = useState<boolean>(false);
  const [isPanning, setIsPanning] = useState<boolean>(false);
  const [flashedField, setFlashedField] = useState<string | null>(null);
  const [freshDocIds, setFreshDocIds] = useState<Record<string, true>>({});
  const [docPreview, setDocPreview] = useState<{
    kind: string;
    format_label?: string;
    preview_text?: string;
    truncated?: boolean;
  } | null>(null);

  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const inspectorRef = useRef<HTMLElement | null>(null);
  const canvasStageRef = useRef<HTMLDivElement | null>(null);
  const panOriginRef = useRef<{ x: number; y: number; scrollLeft: number; scrollTop: number } | null>(null);
  const deepLinkHandledRef = useRef<boolean>(false);
  const pendingSelectedIdRef = useRef<string | null>(null);
  const flashTimerRef = useRef<number | null>(null);
  const sseStateRef = useRef({ activePipeline, statusFilter, selectedId });
  const noteId = useId();
  const rejectReasonId = useId();
  const exceptionReasonId = useId();
  const pipelineSelectId = useId();
  const localeSelectId = useId();
  const [t, setT] = useState<UIStrings>(() => getCachedMessages(locale));

  useEffect(() => {
    let cancelled = false;
    applyDocumentLocale(locale);
    setT(getCachedMessages(locale));
    void loadLocaleMessages(locale).then((msgs) => {
      if (!cancelled) {
        setT(msgs);
      }
    });
    return () => {
      cancelled = true;
    };
  }, [locale]);

  useEffect(() => {
    setStatusMsg("");
  }, [activeTab]);

  useEffect(() => {
    sseStateRef.current = { activePipeline, statusFilter, selectedId };
  }, [activePipeline, statusFilter, selectedId]);

  const handleLocaleChange = (next: Locale) => {
    setLocale(next);
    saveLocale(next);
  };

  const notify = (msg: string, tone: "success" | "error" = "success") => {
    setStatusTone(tone);
    setStatusMsg(msg);
  };

  const triggerFieldFlash = useCallback((field: string) => {
    if (flashTimerRef.current !== null) {
      window.clearTimeout(flashTimerRef.current);
    }
    setFlashedField(field);
    flashTimerRef.current = window.setTimeout(() => {
      setFlashedField(null);
      flashTimerRef.current = null;
    }, 650);
  }, []);

  useEffect(() => {
    return () => {
      if (flashTimerRef.current !== null) {
        window.clearTimeout(flashTimerRef.current);
      }
    };
  }, []);

  const fetchOverview = useCallback(
    async (pipe: string, filter: string, preferredId?: string | null) => {
      const [pipeRes, metRes, docRes, corRes, delRes] = await Promise.all([
        apiFetch<{ pipelines?: PipelineConfig[] }>("/api/v1/pipelines"),
        apiFetch<Metrics>(`/api/v1/metrics?pipeline=${encodeURIComponent(pipe)}`),
        apiFetch<{ documents?: DocumentRecord[] }>(
          `/api/v1/documents?pipeline=${encodeURIComponent(pipe)}${
            filter ? `&status=${encodeURIComponent(filter)}` : ""
          }`
        ),
        apiFetch<{ corrections?: CorrectionRecord[] }>(`/api/v1/corrections?pipeline=${encodeURIComponent(pipe)}`),
        apiFetch<{ deliveries?: DeliveryRecord[] }>(`/api/v1/deliveries?pipeline=${encodeURIComponent(pipe)}`),
      ]);
      if (pipeRes.ok && pipeRes.data) {
        const list = pipeRes.data.pipelines || [];
        setPipelines(list);
        if (list.length > 0 && !list.some((p) => p.pipeline === pipe)) {
          setActivePipeline(list[0].pipeline);
        }
      }
      if (metRes.ok && metRes.data) setMetrics(metRes.data);
      if (corRes.ok && corRes.data) setCorrections(corRes.data.corrections || []);
      if (delRes.ok && delRes.data) setDeliveries(delRes.data.deliveries || []);
      if (docRes.ok && docRes.data) {
        const list = docRes.data.documents || [];
        setDocs(list);
        const nextId =
          preferredId && list.some((d) => d.id === preferredId)
            ? preferredId
            : list[0]?.id ?? null;
        setSelectedId(nextId);
      }
    },
    []
  );

  useEffect(() => {
    registerUnauthorizedHandler(() => {
      setAuthRequired(true);
      setAuthenticated(false);
    });
    return () => registerUnauthorizedHandler(null);
  }, []);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const res = await apiFetch<{
          auth_required?: boolean;
          multi_user?: boolean;
          authenticated?: boolean;
          username?: string;
          role?: string;
        }>("/api/v1/auth/status", { skipUnauthorizedHandler: true });
        if (res.ok && res.data && !cancelled) {
          setAuthRequired(Boolean(res.data.auth_required));
          setMultiUser(Boolean(res.data.multi_user));
          setAuthenticated(Boolean(res.data.authenticated));
          setAuthUser(res.data.username || "");
          setAuthRole(res.data.role || "");
        }
      } finally {
        if (!cancelled) setAuthChecked(true);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  // Resolve /?doc=<id> alert deep-links automatically on initial load.
  useEffect(() => {
    if (!authChecked || (authRequired && !authenticated) || deepLinkHandledRef.current) return;
    deepLinkHandledRef.current = true;
    const params = new URLSearchParams(window.location.search);
    const deepDocId = params.get("doc")?.trim();
    if (!deepDocId) return;
    (async () => {
      const res = await apiFetch<DocumentDetail>(`/api/v1/documents/${encodeURIComponent(deepDocId)}`);
      if (!res.ok || !res.data?.document) return;
      const targetDoc = res.data.document;
      setActiveTab("workbench");
      pendingSelectedIdRef.current = targetDoc.id;
      setSelectedId(targetDoc.id);
      setActivePipeline(targetDoc.pipeline_name);
      const nextFilter = targetDoc.status === "NEEDS_REVIEW" ? "NEEDS_REVIEW" : "";
      setStatusFilter(nextFilter);
      await fetchOverview(targetDoc.pipeline_name, nextFilter, targetDoc.id);
      if (window.innerWidth <= 980) {
        window.setTimeout(() => inspectorRef.current?.scrollIntoView({ behavior: scrollBehavior() }), 200);
      }
    })();
  }, [authChecked, authRequired, authenticated, fetchOverview]);

  // Real-time Server-Sent Events (SSE) subscription (single persistent connection).
  useEffect(() => {
    if (!authChecked || (authRequired && !authenticated)) return;
    if (typeof EventSource === "undefined") return;
    const es = new EventSource("/api/v1/events");
    es.addEventListener("connected", () => setSseConnected(true));
    es.addEventListener("update", (ev: MessageEvent) => {
      try {
        const payload = JSON.parse(ev.data) as { document_id?: string };
        const docId = payload.document_id;
        if (docId) {
          setFreshDocIds((prev) => ({ ...prev, [docId]: true }));
          window.setTimeout(() => {
            setFreshDocIds((prev) => {
              if (!prev[docId]) return prev;
              const next = { ...prev };
              delete next[docId];
              return next;
            });
          }, 1800);
          if (docId === sseStateRef.current.selectedId) {
            void apiFetch<DocumentDetail>(`/api/v1/documents/${encodeURIComponent(docId)}`).then((r) => {
              if (r.ok && r.data && sseStateRef.current.selectedId === docId) {
                setDetail((prev) => {
                  const wasInFlight = prev?.document?.status === "EXTRACTING" || prev?.document?.status === "INGESTED";
                  if (wasInFlight && r.data?.document?.status !== "EXTRACTING") {
                    const nextData = r.data?.document?.final_data || r.data?.extraction?.data || {};
                    setFormData(nextData);
                    setInitialSnapshot(nextData);
                    setValidationErrors(r.data?.extraction?.validation_errors || []);
                  }
                  return r.data ?? prev;
                });
              }
            });
          }
        }
      } catch {
        // Ignore malformed SSE payload
      }
      const { activePipeline: p, statusFilter: f, selectedId: s } = sseStateRef.current;
      void fetchOverview(p, f, s);
    });
    es.onerror = () => setSseConnected(false);
    return () => {
      es.close();
      setSseConnected(false);
    };
  }, [authChecked, authRequired, authenticated, fetchOverview]);

  useEffect(() => {
    if (!authChecked || (authRequired && !authenticated)) return;
    const preferred = pendingSelectedIdRef.current ?? undefined;
    pendingSelectedIdRef.current = null;
    void fetchOverview(activePipeline, statusFilter, preferred);
  }, [authChecked, authRequired, authenticated, activePipeline, statusFilter, fetchOverview]);

  const handleAuthUnlock = async (e: React.FormEvent) => {
    e.preventDefault();
    setAuthBusy(true);
    setAuthError("");
    try {
      const res = await apiFetch<{ username?: string; role?: string }>("/api/v1/auth/login", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ username: authUsernameInput, token: authInput }),
        skipUnauthorizedHandler: true,
      });
      if (!res.ok) {
        setAuthError(res.errorMessage || t.a11y.invalidCreds);
        return;
      }
      setAuthInput("");
      setAuthUser(res.data?.username || "");
      setAuthRole(res.data?.role || "");
      setAuthenticated(true);
    } finally {
      setAuthBusy(false);
    }
  };

  const handleAuthLogout = async () => {
    await apiFetch("/api/v1/auth/logout", { method: "POST", skipUnauthorizedHandler: true });
    setAuthenticated(false);
  };

  useEffect(() => {
    if (!selectedId) {
      setDetail(null);
      setDocPreview(null);
      setFormData({});
      setInitialSnapshot({});
      setInitialErrorFields([]);
      setValidationErrors([]);
      setShowExceptionBox(false);
      setExceptionReason("");
      return;
    }
    let cancelled = false;
    (async () => {
      const res = await apiFetch<DocumentDetail>(`/api/v1/documents/${encodeURIComponent(selectedId)}`);
      if (!res.ok || !res.data || cancelled) return;
      const d = res.data;
      setDetail(d);
      setDocPreview(null);
      const docCT = (d.document.content_type || "").toLowerCase();
      if (!docCT.includes("pdf") && !docCT.startsWith("image/")) {
        void apiFetch<{
          kind: string;
          format_label?: string;
          preview_text?: string;
          truncated?: boolean;
        }>(`/api/v1/documents/${encodeURIComponent(d.document.id)}/preview`).then((pRes) => {
          if (!cancelled && pRes.ok && pRes.data) {
            setDocPreview(pRes.data);
          }
        });
      }
      const initial =
        d.document.final_data && Object.keys(d.document.final_data).length > 0
          ? d.document.final_data
          : d.extraction?.data ?? {};
      const cloned = JSON.parse(JSON.stringify(initial)) as Record<string, unknown>;
      setFormData(cloned);
      setInitialSnapshot(JSON.parse(JSON.stringify(initial)) as Record<string, unknown>);
      const errs = d.extraction?.validation_errors ?? [];
      setValidationErrors(errs);
      setInitialErrorFields(errs.map((e) => e.field));
      setReviewNote("");
      setSaveMemory(true);
      setShowExceptionBox(false);
      setExceptionReason("");
      setRejectModalOpen(false);
      setRejectReason("");
      setZoom(1);
      setRotation(0);
      setActiveField(errs[0]?.field ?? null);
    })();
    return () => {
      cancelled = true;
    };
  }, [selectedId]);

  const errorByField = useMemo(() => {
    const map: Record<string, ValidationError[]> = {};
    for (const err of validationErrors) {
      if (!map[err.field]) map[err.field] = [];
      map[err.field].push(err);
    }
    return map;
  }, [validationErrors]);

  const isDirty = useMemo(() => {
    if (!detail || detail.document.status === "DELIVERED") return false;
    return (
      JSON.stringify(formData) !== JSON.stringify(initialSnapshot) ||
      reviewNote.trim().length > 0
    );
  }, [detail, formData, initialSnapshot, reviewNote]);

  const requestNav = useCallback(
    (action: PendingNavAction) => {
      if (action.type === "doc" && action.id === selectedId) return;
      if (action.type === "tab" && action.tab === activeTab) return;
      if (action.type === "pipeline" && action.pipeline === activePipeline) return;
      if (action.type === "filter" && action.filter === statusFilter) return;
      if (isDirty && activeTab === "workbench") {
        setPendingNav(action);
        return;
      }
      if (action.type === "doc") setSelectedId(action.id);
      else if (action.type === "tab") setActiveTab(action.tab);
      else if (action.type === "pipeline") setActivePipeline(action.pipeline);
      else if (action.type === "filter") setStatusFilter(action.filter);
    },
    [selectedId, activeTab, activePipeline, statusFilter, isDirty]
  );

  const requestSelectDoc = useCallback(
    (nextId: string) => requestNav({ type: "doc", id: nextId }),
    [requestNav]
  );

  useEffect(() => {
    if (!isDirty) return;
    const onBeforeUnload = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = "";
    };
    window.addEventListener("beforeunload", onBeforeUnload);
    return () => window.removeEventListener("beforeunload", onBeforeUnload);
  }, [isDirty]);

  // Keep field card order stable during typing (only sorted by initial/submitted error set).
  const scalarFields = useMemo(() => {
    const schema = detail?.pipeline?.schema ?? {};
    const keys = Object.keys(schema).filter((k) => schema[k].type !== "array");
    const ordered = [
      ...ORDERED_FIELDS.filter((k) => keys.includes(k)),
      ...keys.filter((k) => !ORDERED_FIELDS.includes(k)).sort(),
    ];
    const errSet = new Set(initialErrorFields);
    return ordered.sort((a, b) => {
      const aErr = errSet.has(a) ? 0 : 1;
      const bErr = errSet.has(b) ? 0 : 1;
      return aErr - bErr;
    });
  }, [detail, initialErrorFields]);

  const arrayFields = useMemo(() => {
    const schema = detail?.pipeline?.schema ?? {};
    return Object.entries(schema)
      .filter(([, spec]) => spec.type === "array")
      .sort(([a], [b]) => a.localeCompare(b));
  }, [detail]);

  const mathProof = useMemo(
    () => computeMathProof(detail?.pipeline, formData),
    [detail?.pipeline, formData]
  );

  const handleLoadSample = async () => {
    setBusy(true);
    setBusyLabel(t.loading.extractSample);
    setStatusMsg("");
    try {
      const res = await apiFetch<DocumentDetail>(
        `/api/v1/pipelines/${encodeURIComponent(activePipeline)}/sample`,
        { method: "POST", timeoutMs: 60_000 }
      );
      if (!res.ok || !res.data) {
        notify(`Sample failed: ${res.errorMessage}`, "error");
        return;
      }
      const created = res.data;
      setActiveTab("workbench");
      if (created.document.status === "DELIVERED") {
        notify(
          `Vendor learning rule applied: ${created.document.filename} passed all checks and synced automatically.`
        );
        setStatusFilter("");
        await fetchOverview(activePipeline, "", created.document.id);
      } else {
        notify(
          `Flagged ${created.document.filename} (${created.extraction?.validation_errors.length ?? 0} check before sync). Fix and approve to teach Tapis this vendor's layout.`
        );
        setStatusFilter("NEEDS_REVIEW");
        await fetchOverview(activePipeline, "NEEDS_REVIEW", created.document.id);
      }
    } finally {
      setBusy(false);
      setBusyLabel("");
    }
  };

  const handleFilesUpload = async (files: FileList | File[]) => {
    setBusy(true);
    setBusyLabel(autoRouteUpload ? t.loading.autoDetectUpload : t.loading.uploadInto);
    setStatusMsg("");
    try {
      let lastDetail: DocumentDetail | null = null;
      let targetPipe = activePipeline;
      let count = 0;
      for (const file of Array.from(files)) {
        const body = new FormData();
        body.append("file", file);
        const url = autoRouteUpload
          ? "/api/v1/route/ingest"
          : `/api/v1/pipelines/${encodeURIComponent(activePipeline)}/ingest`;
        const res = await apiFetch<Record<string, unknown>>(url, {
          method: "POST",
          body,
          timeoutMs: 90_000,
        });
        if (res.ok && res.data) {
          if (autoRouteUpload && res.data.routed_pipeline && res.data.document) {
            targetPipe = String(res.data.routed_pipeline);
            lastDetail = res.data.document as DocumentDetail;
          } else {
            lastDetail = res.data as unknown as DocumentDetail;
          }
          count++;
        } else if (!res.ok) {
          notify(`Upload failed (${file.name}): ${res.errorMessage}`, "error");
        }
      }
      if (lastDetail) {
        setActiveTab("workbench");
        if (targetPipe !== activePipeline) {
          setActivePipeline(targetPipe);
        }
        const statusLabel =
          (t.statuses as Record<string, string>)[lastDetail.document.status] ??
          lastDetail.document.status;
        notify(
          count === 1 && lastDetail.deduplicated
            ? `Duplicate file skipped (already uploaded as ${lastDetail.document.id}).`
            : autoRouteUpload
            ? `Matched ${count} file(s) to "${targetPipe}". Status: ${statusLabel}.`
            : `Uploaded ${count} file(s). Status: ${statusLabel}.`
        );
        const nextFilter =
          lastDetail.document.status === "NEEDS_REVIEW" ? "NEEDS_REVIEW" : "";
        setStatusFilter(nextFilter);
        await fetchOverview(targetPipe, nextFilter, lastDetail.document.id);
      }
    } finally {
      setBusy(false);
      setBusyLabel("");
      if (fileInputRef.current) fileInputRef.current.value = "";
    }
  };

  const handleApprove = useCallback(
    async (forceOverride = false) => {
      if (!detail || busy || detail.document.status === "DELIVERED") return;
      setBusy(true);
      setStatusMsg("");
      try {
        const payload: Record<string, unknown> = { ...formData };
        const schema = detail.pipeline?.schema ?? {};
        for (const [k, spec] of Object.entries(schema)) {
          if (spec.type === "number" && typeof payload[k] === "string") {
            const rawStr = String(payload[k]).trim();
            if (rawStr === "") {
              payload[k] = "";
            } else {
              const parsed = parseLocaleNumber(rawStr, isEUFieldSpec(spec));
              payload[k] = parsed !== null ? parsed : rawStr;
            }
          } else if (spec.type === "boolean") {
            payload[k] = toBool(payload[k]);
          } else if (spec.type === "array" && Array.isArray(payload[k]) && spec.items) {
            payload[k] = (payload[k] as Array<Record<string, unknown>>).map((row) => {
              const cleaned: Record<string, unknown> = { ...row };
              for (const [ck, cspec] of Object.entries(spec.items ?? {})) {
                if (cspec.type === "number" && typeof cleaned[ck] === "string") {
                  const rawCell = String(cleaned[ck]).trim();
                  if (rawCell === "") {
                    cleaned[ck] = "";
                  } else {
                    const parsed = parseLocaleNumber(rawCell, isEUFieldSpec(cspec));
                    cleaned[ck] = parsed !== null ? parsed : rawCell;
                  }
                } else if (cspec.type === "boolean") {
                  cleaned[ck] = toBool(cleaned[ck]);
                }
              }
              return cleaned;
            });
          }
        }
        const combinedNote = forceOverride
          ? [reviewNote.trim(), exceptionReason.trim() ? `[Exception] ${exceptionReason.trim()}` : ""]
              .filter(Boolean)
              .join(" | ")
          : reviewNote;

        const res = await apiFetch<
          DocumentDetail & { validation_errors?: ValidationError[]; error?: string }
        >(`/api/v1/documents/${encodeURIComponent(detail.document.id)}/approve`, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            data: payload,
            note: combinedNote,
            reviewer: authUser || "studio-reviewer",
            force: forceOverride,
            save_memory: saveMemory,
          }),
        });
        if (res.status === 422) {
          const errs = res.data?.validation_errors ?? [];
          setValidationErrors(errs);
          setInitialErrorFields(errs.map((e) => e.field));
          if (!authRequired || authRole !== "clerk") {
            setShowExceptionBox(true);
          }
          notify(t.inspector.checksStillFailing, "error");
          return;
        }
        if (!res.ok) {
          notify(`Approve failed: ${res.errorMessage}`, "error");
          return;
        }
        setValidationErrors([]);
        setShowExceptionBox(false);
        setExceptionReason("");
        setInitialSnapshot(JSON.parse(JSON.stringify(formData)) as Record<string, unknown>);
        const learned = res.data?.learned_fields ?? [];
        const suffix = !saveMemory
          ? t.inspector.memorySkippedNote
          : learned.length > 0
          ? `${t.inspector.learnedPrefix} ${learned.map(humanizeField).join(", ")}.`
          : "";
        notify(`${t.inspector.approvedSyncedPrefix} ${detail.document.filename}. ${suffix}`.trim());
        await fetchOverview(activePipeline, statusFilter);
      } finally {
        setBusy(false);
      }
    },
    [
      detail,
      busy,
      formData,
      reviewNote,
      exceptionReason,
      authUser,
      authRequired,
      authRole,
      saveMemory,
      t.inspector,
      fetchOverview,
      activePipeline,
      statusFilter,
    ]
  );

  const handleConfirmReject = useCallback(async () => {
    if (!detail || busy || detail.document.status === "DELIVERED") return;
    setBusy(true);
    setStatusMsg("");
    try {
      const res = await apiFetch<DocumentDetail>(
        `/api/v1/documents/${encodeURIComponent(detail.document.id)}/reject`,
        {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            reason: rejectReason.trim() || "Rejected during review",
          }),
        }
      );
      if (res.ok) {
        setRejectModalOpen(false);
        setRejectReason("");
        setInitialSnapshot(JSON.parse(JSON.stringify(formData)) as Record<string, unknown>);
        notify(`${t.inspector.rejectedToastPrefix} ${detail.document.filename}.`);
        await fetchOverview(activePipeline, statusFilter);
      } else {
        notify(`Reject failed: ${res.errorMessage}`, "error");
      }
    } finally {
      setBusy(false);
    }
  }, [detail, busy, rejectReason, formData, t.inspector.rejectedToastPrefix, fetchOverview, activePipeline, statusFilter]);

  const handleReextract = useCallback(async () => {
    if (!detail || busy) return;
    setBusy(true);
    setStatusMsg("");
    try {
      const res = await apiFetch<DocumentDetail>(
        `/api/v1/documents/${encodeURIComponent(detail.document.id)}/reextract`,
        { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}", timeoutMs: 90_000 }
      );
      if (res.ok && res.data) {
        const updated = res.data;
        setDetail(updated);
        const nextData = JSON.parse(JSON.stringify(updated.extraction?.data ?? {})) as Record<string, unknown>;
        setFormData(nextData);
        setInitialSnapshot(JSON.parse(JSON.stringify(nextData)) as Record<string, unknown>);
        const errs = updated.extraction?.validation_errors ?? [];
        setValidationErrors(errs);
        setInitialErrorFields(errs.map((e) => e.field));
        setShowExceptionBox(false);
        notify(`${t.inspector.rescanToastPrefix} #${updated.extraction?.attempt} (${updated.extraction?.model}).`);
        await fetchOverview(activePipeline, statusFilter, updated.document.id);
      } else if (!res.ok) {
        notify(`Re-scan failed: ${res.errorMessage}`, "error");
      }
    } finally {
      setBusy(false);
    }
  }, [detail, busy, t.inspector.rescanToastPrefix, fetchOverview, activePipeline, statusFilter]);

  const handleRetryDelivery = async (docId: string) => {
    setBusy(true);
    setStatusMsg("");
    try {
      const res = await apiFetch(`/api/v1/documents/${encodeURIComponent(docId)}/retry-delivery`, {
        method: "POST",
      });
      if (res.ok) {
        notify(`${t.deliveries.retryOkPrefix} ${docId}.`);
      } else {
        notify(`${t.deliveries.retryFailPrefix} ${res.errorMessage}`, "error");
      }
      await fetchOverview(activePipeline, statusFilter, selectedId);
    } finally {
      setBusy(false);
    }
  };

  const handleConfirmDeleteCorrection = async () => {
    if (!deleteCorrectionTarget || deletingCorrection) return;
    setDeletingCorrection(true);
    try {
      const res = await apiFetch(`/api/v1/corrections/${encodeURIComponent(deleteCorrectionTarget.id)}`, {
        method: "DELETE",
      });
      if (res.ok) {
        setDeleteCorrectionTarget(null);
        notify(t.memory.deletedToast);
        await fetchOverview(activePipeline, statusFilter, selectedId);
      } else {
        notify(`${t.memory.deleteFailedPrefix} ${res.errorMessage}`, "error");
      }
    } finally {
      setDeletingCorrection(false);
    }
  };

  const handleExportDownload = async (format: "csv_flat" | "jsonl") => {
    const ext = format === "jsonl" ? "jsonl" : "csv";
    const url = `/api/v1/pipelines/${encodeURIComponent(activePipeline)}/export?format=${format}&status=DELIVERED`;
    const res = await apiDownload(url, `${activePipeline}_export.${ext}`);
    if (!res.ok) {
      notify(`${t.deliveries.exportFailedPrefix} ${res.errorMessage}`, "error");
    }
  };

  const updateArrayCell = (
    fieldName: string,
    rowIdx: number,
    colKey: string,
    colSpec: FieldSpec,
    rawVal: string | boolean
  ) => {
    setFormData((prev) => {
      const current = Array.isArray(prev[fieldName])
        ? [...(prev[fieldName] as Array<Record<string, unknown>>)]
        : [];
      const row = { ...(current[rowIdx] ?? {}) };
      if (colSpec.type === "boolean") {
        row[colKey] = Boolean(rawVal);
      } else if (colSpec.type === "number") {
        row[colKey] = rawVal;
        if ((colKey === "qty" || colKey === "unit_price") && "amount" in row) {
          const preferEU = isEUFieldSpec(colSpec);
          const q = toNum(colKey === "qty" ? rawVal : row.qty, preferEU);
          const u = toNum(colKey === "unit_price" ? rawVal : row.unit_price, preferEU);
          row.amount = +(q * u).toFixed(2);
        }
      } else {
        row[colKey] = String(rawVal);
      }
      current[rowIdx] = row;
      return { ...prev, [fieldName]: current };
    });
  };

  const addArrayRow = (fieldName: string, items?: Record<string, FieldSpec>) => {
    const emptyRow: Record<string, unknown> = {};
    for (const [k, spec] of Object.entries(items ?? {})) {
      if (spec.type === "number") emptyRow[k] = k === "qty" ? 1 : 0;
      else if (spec.type === "boolean") emptyRow[k] = false;
      else emptyRow[k] = "";
    }
    setFormData((prev) => {
      const current = Array.isArray(prev[fieldName])
        ? (prev[fieldName] as Array<Record<string, unknown>>)
        : [];
      return { ...prev, [fieldName]: [...current, emptyRow] };
    });
  };

  const removeArrayRow = (fieldName: string, rowIdx: number) => {
    setFormData((prev) => {
      const current = Array.isArray(prev[fieldName])
        ? (prev[fieldName] as Array<Record<string, unknown>>)
        : [];
      return { ...prev, [fieldName]: current.filter((_, i) => i !== rowIdx) };
    });
  };

  const visibleDocs = useMemo(() => {
    const q = queueQuery.trim().toLowerCase();
    const filtered = q
      ? docs.filter(
          (d) =>
            d.filename.toLowerCase().includes(q) ||
            (d.vendor_key || "").toLowerCase().includes(q) ||
            d.id.toLowerCase().includes(q) ||
            (d.idempotency_key || "").toLowerCase().includes(q)
        )
      : docs;
    if (queueSort === "name") {
      return [...filtered].sort((a, b) => a.filename.localeCompare(b.filename));
    }
    return filtered;
  }, [docs, queueQuery, queueSort]);

  const pageTitle = t.tabs[activeTab];

  useEffect(() => {
    document.title = `${pageTitle} | Tapis`;
  }, [pageTitle]);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing) return;
      if (rejectModalOpen || Boolean(pendingNav) || Boolean(deleteCorrectionTarget) || shortcutsOpen) {
        return;
      }
      const target = e.target as HTMLElement | null;
      const inInput =
        Boolean(target) &&
        (target!.tagName === "INPUT" ||
          target!.tagName === "TEXTAREA" ||
          target!.tagName === "SELECT" ||
          target!.isContentEditable);

      if ((e.metaKey || e.ctrlKey) && e.key === "Enter" && detail && activeTab === "workbench") {
        if (detail.document.status === "DELIVERED") return;
        e.preventDefault();
        void handleApprove(false);
        return;
      }
      if (inInput || e.metaKey || e.ctrlKey || e.altKey) return;

      if (e.key === "?") {
        e.preventDefault();
        setShortcutsOpen(true);
        return;
      }
      if (activeTab === "workbench") {
        if (e.key === "x" || e.key === "X") {
          setXrayBoxes((v) => !v);
        } else if ((e.key === "j" || e.key === "J") && visibleDocs.length > 1 && selectedId) {
          const idx = visibleDocs.findIndex((d) => d.id === selectedId);
          if (idx >= 0 && idx < visibleDocs.length - 1) requestSelectDoc(visibleDocs[idx + 1].id);
        } else if ((e.key === "k" || e.key === "K") && visibleDocs.length > 1 && selectedId) {
          const idx = visibleDocs.findIndex((d) => d.id === selectedId);
          if (idx > 0) requestSelectDoc(visibleDocs[idx - 1].id);
        }
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [
    detail,
    activeTab,
    visibleDocs,
    selectedId,
    rejectModalOpen,
    pendingNav,
    deleteCorrectionTarget,
    shortcutsOpen,
    requestSelectDoc,
    handleApprove,
  ]);

  const boxesToRender: Array<{ field: string; box: BoundingBox }> = useMemo(() => {
    const all = detail?.extraction?.bounding_boxes ?? {};
    if (xrayBoxes) {
      return Object.entries(all).map(([field, box]) => ({ field, box }));
    }
    if (activeField && all[activeField]) {
      return [{ field: activeField, box: all[activeField] }];
    }
    return [];
  }, [detail, xrayBoxes, activeField]);

  const activePipelineObj = pipelines.find((p) => p.pipeline === activePipeline);

  if (!authChecked) {
    return (
      <main className="auth-shell dot-canvas">
        <div className="auth-card" style={{ alignItems: "center", textAlign: "center" }}>
          <TapisMark />
          <p>{t.auth.connecting}</p>
        </div>
      </main>
    );
  }

  if (authRequired && !authenticated) {
    return (
      <AuthLockScreen
        brandMark={<TapisMark />}
        multiUser={multiUser}
        authUserId={authUserId}
        authInputId={authInputId}
        authUsernameInput={authUsernameInput}
        authInput={authInput}
        authError={authError}
        authBusy={authBusy}
        t={t.auth}
        a11y={t.a11y}
        onUsernameChange={setAuthUsernameInput}
        onPasswordChange={setAuthInput}
        onSubmit={(e) => void handleAuthUnlock(e)}
      />
    );
  }

  return (
    <div
      className="app-frame dot-canvas"
      onDragOver={(e) => {
        e.preventDefault();
        setDragging(true);
      }}
      onDragLeave={(e) => {
        if (e.currentTarget === e.target) setDragging(false);
      }}
      onDrop={(e) => {
        e.preventDefault();
        setDragging(false);
        if (e.dataTransfer.files?.length) void handleFilesUpload(e.dataTransfer.files);
      }}
    >
      <a href="#main-workspace" className="skip-link visually-hidden">
        {t.a11y.skipLink}
      </a>

      {dragging && (
        <div className="drop-overlay" aria-live="polite">
          <div className="drop-overlay-card">
            <h2>{t.hero.dropTitlePrefix} {activePipeline}</h2>
            <p>{t.hero.dropDesc}</p>
          </div>
        </div>
      )}

      {/* Left Obsidian Vertical Icon Rail */}
      <aside className="rail">
        <div className="rail-nav">
          <TapisMark />
          <nav className="rail-nav" aria-label={t.a11y.primaryNav}>
          <button
            type="button"
            className={`rail-btn ${activeTab === "workbench" ? "active" : ""}`}
            aria-label={
              (metrics?.needs_review ?? 0) > 0
                ? `${t.tabs.workbench} (${metrics?.needs_review})`
                : t.tabs.workbench
            }
            aria-current={activeTab === "workbench" ? "page" : undefined}
            title={t.tabs.workbench}
            onClick={() => requestNav({ type: "tab", tab: "workbench" })}
          >
            <Inbox size={20} aria-hidden="true" />
            {(metrics?.needs_review ?? 0) > 0 && (
              <span className="rail-badge" aria-hidden="true">{metrics?.needs_review}</span>
            )}
          </button>

          <button
            type="button"
            className={`rail-btn ${activeTab === "memory" ? "active" : ""}`}
            aria-label={
              corrections.length > 0
                ? `${t.tabs.memory} (${corrections.length})`
                : t.tabs.memory
            }
            aria-current={activeTab === "memory" ? "page" : undefined}
            title={t.tabs.memory}
            onClick={() => requestNav({ type: "tab", tab: "memory" })}
          >
            <Brain size={20} aria-hidden="true" />
            {corrections.length > 0 && (
              <span className="rail-badge" aria-hidden="true">{corrections.length}</span>
            )}
          </button>

          <button
            type="button"
            className={`rail-btn ${activeTab === "deliveries" ? "active" : ""}`}
            aria-label={t.tabs.deliveries}
            aria-current={activeTab === "deliveries" ? "page" : undefined}
            title={t.tabs.deliveries}
            onClick={() => requestNav({ type: "tab", tab: "deliveries" })}
          >
            <Database size={20} aria-hidden="true" />
          </button>

          <button
            type="button"
            className={`rail-btn ${activeTab === "pipelines" ? "active" : ""}`}
            aria-label={t.tabs.pipelines}
            aria-current={activeTab === "pipelines" ? "page" : undefined}
            title={t.tabs.pipelines}
            onClick={() => requestNav({ type: "tab", tab: "pipelines" })}
          >
            <FileCode2 size={20} aria-hidden="true" />
          </button>

          <button
            type="button"
            className={`rail-btn ${activeTab === "evals" ? "active" : ""}`}
            aria-label={t.tabs.evals}
            aria-current={activeTab === "evals" ? "page" : undefined}
            title={t.tabs.evals}
            onClick={() => requestNav({ type: "tab", tab: "evals" })}
          >
            <FlaskConical size={20} aria-hidden="true" />
          </button>

          <button
            type="button"
            className={`rail-btn ${activeTab === "settings" ? "active" : ""}`}
            aria-label={t.tabs.settings}
            aria-current={activeTab === "settings" ? "page" : undefined}
            title={t.tabs.settings}
            onClick={() => requestNav({ type: "tab", tab: "settings" })}
          >
            <SlidersHorizontal size={20} aria-hidden="true" />
          </button>
        </nav>
        </div>

        <div className="rail-bottom">
          <button
            type="button"
            className="rail-btn rail-kbd-btn"
            aria-label={t.shortcuts.btnLabel}
            title={t.shortcuts.btnLabel}
            onClick={() => setShortcutsOpen(true)}
          >
            <Keyboard size={20} aria-hidden="true" />
          </button>
          <button
            type="button"
            className="rail-btn"
            aria-label={t.topbar.refresh}
            title={t.topbar.refresh}
            onClick={() => void fetchOverview(activePipeline, statusFilter, selectedId)}
          >
            <RefreshCw size={20} aria-hidden="true" />
          </button>
          {authRequired && (
            <button
              type="button"
              className="rail-btn"
              aria-label={t.topbar.lock}
              title={t.topbar.lock}
              onClick={() => void handleAuthLogout()}
            >
              <LogOut size={20} aria-hidden="true" />
            </button>
          )}
        </div>
      </aside>

      {/* Main Content Column */}
      <div className="main-column">
        <header className="topbar">
          <div className="topbar-title-group">
            <h1 className="topbar-title">{pageTitle}</h1>
            <span className="live-indicator" title={sseConnected ? t.a11y.liveConnectedTitle : t.a11y.localModeTitle}>
              <span className="live-dot" aria-hidden="true" />
              tapis.dev{sseConnected ? ` · ${t.topbar.liveStream}` : ""}
            </span>
            {authRequired && authUser && (
              <span className="badge badge-ink mono">
                {authUser} ({authRole || "user"})
              </span>
            )}
          </div>

          <div className="topbar-actions">
            <div className="lang-select-wrap">
              <Globe size={14} className="lang-select-icon" aria-hidden="true" />
              <label htmlFor={localeSelectId} className="visually-hidden">
                {t.a11y.languageGroup}
              </label>
              <select
                id={localeSelectId}
                className="lang-select"
                aria-label={t.a11y.languageGroup}
                value={locale}
                onChange={(e) => handleLocaleChange(e.target.value as Locale)}
              >
                {SUPPORTED_LOCALES.map((item) => (
                  <option key={item.code} value={item.code} lang={item.code}>
                    {item.autonym}
                  </option>
                ))}
              </select>
            </div>

            {pipelines.length > 0 && (
              <>
                <label htmlFor={pipelineSelectId} className="visually-hidden">
                  {t.a11y.pipelineSelect}
                </label>
                <select
                  id={pipelineSelectId}
                  className="pipeline-select"
                  value={activePipeline}
                  onChange={(e) => requestNav({ type: "pipeline", pipeline: e.target.value })}
                >
                  {pipelines.map((p) => (
                    <option key={p.pipeline} value={p.pipeline}>
                      {p.pipeline} ({p.sink?.type ?? "jsonl"})
                    </option>
                  ))}
                </select>
              </>
            )}

            <button
              type="button"
              className={`cat-pill topbar-pill ${autoRouteUpload ? "active" : ""}`}
              aria-pressed={autoRouteUpload}
              title={t.topbar.autoDetectTitle}
              onClick={() => setAutoRouteUpload((v) => !v)}
            >
              {t.topbar.autoDetect}
            </button>

            <input
              ref={fileInputRef}
              type="file"
              multiple
              accept=".pdf,.png,.jpg,.jpeg,.webp,.gif,.svg,.tif,.tiff,.bmp,.heic,.heif,.xlsx,.docx,.pptx,.eml,.html,.htm,.csv,.tsv,.xml,.json,.md,.txt"
              hidden
              tabIndex={-1}
              aria-hidden="true"
              onChange={(e) => {
                if (e.target.files?.length) void handleFilesUpload(e.target.files);
              }}
            />
            <button
              type="button"
              className="btn"
              disabled={busy}
              onClick={() => fileInputRef.current?.click()}
            >
              <Upload size={14} aria-hidden="true" />
              {t.topbar.uploadFiles}
            </button>
            <button
              type="button"
              className="btn btn-neon"
              disabled={busy}
              onClick={() => void handleLoadSample()}
            >
              <Sparkles size={14} aria-hidden="true" />
              {t.topbar.loadSample}
            </button>
          </div>
        </header>

        {/* 4-Card Bento KPI Strip (shown on Review Inbox to maximize workspace height on secondary tabs) */}
        {metrics && activeTab === "workbench" && (
          <KpiStrip metrics={metrics} t={t.kpi} ariaLabel={t.a11y.workflowSummary} />
        )}

        {busy && busyLabel && <LoadingIndicator message={busyLabel} t={t.loading} />}

        {statusMsg && (
          <div
            role={statusTone === "error" ? "alert" : "status"}
            aria-live={statusTone === "error" ? "assertive" : "polite"}
            className={`banner ${statusTone === "error" ? "banner-error" : "banner-success"}`}
          >
            <span>{statusMsg}</span>
            <button
              type="button"
              className="btn btn-sm"
              onClick={() => setStatusMsg("")}
            >
              {t.inspector.dismiss}
            </button>
          </div>
        )}

        {/* Active View Surface */}
        {activeTab === "workbench" ? (
          <main key="workbench" id="main-workspace" tabIndex={-1} className="split-workspace view-enter">
            {/* Queue Column */}
            <DocumentQueuePanel
              visibleDocs={visibleDocs}
              selectedId={selectedId}
              freshDocIds={freshDocIds}
              queueSort={queueSort}
              queueQuery={queueQuery}
              statusFilter={statusFilter}
              t={t.queue}
              a11y={t.a11y}
              statusLabels={t.statuses}
              queueTone={queueTone}
              renderStatusBadge={(status, labels) => <DocStatusBadge status={status} labels={labels} />}
              onToggleSort={() => setQueueSort((s) => (s === "newest" ? "name" : "newest"))}
              onQueryChange={setQueueQuery}
              onFilterChange={(filter) => requestNav({ type: "filter", filter })}
              onSelectDoc={requestSelectDoc}
            />

            {/* Detail Inspector Column */}
            <section ref={inspectorRef} aria-label={t.a11y.documentInspector} style={{ minWidth: 0 }}>
              {!detail ? (
                <div className="panel-card hero-card">
                  <TapisMark variant="hero" />
                  <h2>{t.hero.title}</h2>
                  <p>{activePipelineObj?.description || t.hero.defaultDesc}</p>
                  <div style={{ display: "flex", gap: "0.65rem", flexWrap: "wrap", justifyContent: "center" }}>
                    <button
                      type="button"
                      className="btn btn-neon"
                      disabled={busy}
                      onClick={() => void handleLoadSample()}
                    >
                      <Sparkles size={14} aria-hidden="true" />
                      {t.hero.runSample} ({activePipeline})
                    </button>
                    <button
                      type="button"
                      className="btn"
                      disabled={busy}
                      onClick={() => fileInputRef.current?.click()}
                    >
                      <Upload size={14} aria-hidden="true" />
                      {t.hero.uploadLocal}
                    </button>
                  </div>
                </div>
              ) : (
                <div className="inspector-split">
                  {/* Left: Spatial Document Preview */}
                  <div className="panel-card">
                    <div className="panel-heading">
                      <h2>
                        <ScanEye size={16} aria-hidden="true" />
                        {detail.document.filename}
                      </h2>
                      <div className="toolbar-group">
                        <button
                          type="button"
                          className={`btn btn-sm ${xrayBoxes ? "btn-ink" : ""}`}
                          aria-pressed={xrayBoxes}
                          onClick={() => setXrayBoxes((v) => !v)}
                        >
                          {t.inspector.highlightBtn}
                        </button>
                        <button
                          type="button"
                          className="btn btn-sm"
                          aria-label={t.a11y.zoomOut}
                          onClick={() => setZoom((z) => Math.max(0.6, +(z - 0.15).toFixed(2)))}
                        >
                          <ZoomOut size={14} aria-hidden="true" />
                        </button>
                        <span className="conf-pill">{Math.round(zoom * 100)}%</span>
                        <button
                          type="button"
                          className="btn btn-sm"
                          aria-label={t.a11y.zoomIn}
                          onClick={() => setZoom((z) => Math.min(2.0, +(z + 0.15).toFixed(2)))}
                        >
                          <ZoomIn size={14} aria-hidden="true" />
                        </button>
                        <button
                          type="button"
                          className="btn btn-sm"
                          aria-label={t.a11y.rotate90}
                          onClick={() => setRotation((r) => (r + 90) % 360)}
                        >
                          <RotateCw size={14} aria-hidden="true" />
                        </button>
                      </div>
                    </div>

                    <div
                      ref={canvasStageRef}
                      className={`canvas-stage ${zoom > 1 ? "pannable" : ""} ${isPanning ? "panning" : ""}`}
                      title={t.inspector.panZoomHint}
                      onWheel={(e) => {
                        if (!e.ctrlKey && !e.metaKey) return;
                        e.preventDefault();
                        const delta = e.deltaY < 0 ? 0.15 : -0.15;
                        setZoom((z) => Math.max(0.6, Math.min(2.4, +(z + delta).toFixed(2))));
                      }}
                      onMouseDown={(e) => {
                        if (zoom <= 1 || e.button !== 0 || !canvasStageRef.current) return;
                        const target = e.target as HTMLElement | null;
                        if (target?.closest("button, .bbox-box")) return;
                        panOriginRef.current = {
                          x: e.clientX,
                          y: e.clientY,
                          scrollLeft: canvasStageRef.current.scrollLeft,
                          scrollTop: canvasStageRef.current.scrollTop,
                        };
                        setIsPanning(true);
                      }}
                      onMouseMove={(e) => {
                        if (!panOriginRef.current || !canvasStageRef.current) return;
                        const dx = e.clientX - panOriginRef.current.x;
                        const dy = e.clientY - panOriginRef.current.y;
                        canvasStageRef.current.scrollLeft = panOriginRef.current.scrollLeft - dx;
                        canvasStageRef.current.scrollTop = panOriginRef.current.scrollTop - dy;
                      }}
                      onMouseUp={() => {
                        panOriginRef.current = null;
                        setIsPanning(false);
                      }}
                      onMouseLeave={() => {
                        panOriginRef.current = null;
                        setIsPanning(false);
                      }}
                    >
                      {detail.document.content_type.includes("pdf") ? (
                        <Suspense fallback={<LoadingIndicator message={t.inspector.pageLabel} t={t.loading} />}>
                          <PDFCanvasViewer
                            url={`/api/v1/documents/${encodeURIComponent(detail.document.id)}/file`}
                            filename={detail.document.filename}
                            zoom={zoom}
                            rotation={rotation}
                            boxes={boxesToRender}
                            allBoxes={detail.extraction?.bounding_boxes}
                            activeField={activeField}
                            errorByField={errorByField}
                            labelForField={humanizeField}
                            labels={{
                              prevPage: t.inspector.prevPage,
                              nextPage: t.inspector.nextPage,
                              pageLabel: t.inspector.pageLabel,
                              fallbackPrefix: t.inspector.pdfFallbackPrefix,
                              previewPrefix: t.a11y.docPreviewPrefix,
                              renderFailed: t.a11y.pdfRenderFailed,
                            }}
                            onSelectField={(field) => {
                              setActiveField(field);
                              const el = document.getElementById(`field-${field}`);
                              el?.focus();
                              el?.scrollIntoView({ behavior: scrollBehavior(), block: "center" });
                            }}
                          />
                        </Suspense>
                      ) : detail.document.content_type.toLowerCase().startsWith("image/") ? (
                        <div
                          className="doc-frame"
                          style={{ transform: `scale(${zoom}) rotate(${rotation}deg)` }}
                        >
                          <img
                            src={`/api/v1/documents/${encodeURIComponent(detail.document.id)}/file${
                              /tiff|bmp|heic|heif/i.test(detail.document.content_type) ? "?preview=1" : ""
                            }`}
                            alt={`${t.a11y.docPreviewPrefix}: ${detail.document.filename}`}
                            draggable={false}
                          />
                          {boxesToRender.map(({ field, box }) => {
                            const hasErr = (errorByField[field]?.length ?? 0) > 0;
                            const isActive = activeField === field;
                            const displayLabel = humanizeField(field);
                            const flipTagBottom = box.y < 0.06;
                            return (
                              <button
                                key={field}
                                type="button"
                                aria-label={displayLabel}
                                aria-pressed={isActive}
                                title={`${displayLabel} (${field})`}
                                className={`bbox-box ${isActive ? "active" : ""} ${
                                  hasErr ? "issue" : ""
                                } ${flipTagBottom ? "bbox-tag-bottom" : ""}`}
                                style={{
                                  left: `${box.x * 100}%`,
                                  top: `${box.y * 100}%`,
                                  width: `${box.width * 100}%`,
                                  height: `${box.height * 100}%`,
                                }}
                                onClick={() => {
                                  setActiveField(field);
                                  const el = document.getElementById(`field-${field}`);
                                  el?.focus();
                                  el?.scrollIntoView({ behavior: scrollBehavior(), block: "center" });
                                }}
                              >
                                <span className="bbox-tag" aria-hidden="true">{displayLabel}</span>
                              </button>
                            );
                          })}
                        </div>
                      ) : (
                        <div className="doc-text-preview" dir="auto">
                          <div className="doc-text-preview-bar">
                            <span className="badge badge-neutral">
                              {docPreview?.format_label || detail.document.content_type}
                            </span>
                            <a
                              className="btn btn-ghost"
                              href={`/api/v1/documents/${encodeURIComponent(detail.document.id)}/file`}
                              download={detail.document.filename}
                            >
                              {detail.document.filename}
                            </a>
                          </div>
                          <pre className="doc-text-preview-body">
                            {docPreview?.preview_text || t.inspector.loadingPreview}
                          </pre>
                        </div>
                      )}
                    </div>
                  </div>

                  {/* Right: Extracted Fields */}
                  <div className="panel-card">
                    <div className="panel-heading">
                      <h2>
                        <ShieldCheck size={16} aria-hidden="true" />
                        {t.inspector.title}
                        <DocStatusBadge status={detail.document.status} labels={t.statuses} />
                      </h2>
                      <div className="toolbar-group">
                        {detail.extraction && (
                          <>
                            <span className="badge badge-neutral mono">
                              {detail.extraction.model} | {detail.extraction.latency_ms}ms
                              {detail.extraction.token_cost_usd > 0
                                ? ` | $${detail.extraction.token_cost_usd.toFixed(4)}`
                                : ""}
                            </span>
                            {detail.extraction.attempt > 1 && (
                              <span className="badge badge-warn mono">
                                {t.inspector.autoRepairedPrefix} #{detail.extraction.attempt}
                              </span>
                            )}
                          </>
                        )}
                        {detail.document.status === "DELIVERY_FAILED" && (
                          <button
                            type="button"
                            className="btn btn-sm btn-ink"
                            disabled={busy || (authRequired && authRole === "clerk")}
                            onClick={() => void handleRetryDelivery(detail.document.id)}
                          >
                            {t.inspector.retrySync}
                          </button>
                        )}
                        <button
                          type="button"
                          className="btn btn-sm"
                          disabled={busy || (authRequired && authRole === "clerk")}
                          onClick={() => void handleReextract()}
                        >
                          <RefreshCw size={14} aria-hidden="true" />
                          {t.inspector.rescan}
                        </button>
                      </div>
                    </div>

                    <form
                      className="inspector-form"
                      method="POST"
                      noValidate
                      onSubmit={(e) => {
                        e.preventDefault();
                        void handleApprove(false);
                      }}
                    >
                      {detail.document.status === "DELIVERED" && (
                        <div className="synced-readonly-banner">
                          <span>{t.inspector.syncedReadOnlyNotice}</span>
                        </div>
                      )}

                      {(() => {
                        const securityErrors = validationErrors.filter((err) => err.rule === "prompt_injection_guard");
                        const regularErrors = validationErrors.filter(
                          (err) =>
                            err.rule !== "prompt_injection_guard" &&
                            !(mathProof && !mathProof.matched && err.rule === mathProof.ruleName)
                        );
                        const secFlagsRaw =
                          detail.extraction?.data?._security_flags ?? detail.document.final_data?._security_flags;
                        const hasSecurityHold =
                          securityErrors.length > 0 || (Array.isArray(secFlagsRaw) && secFlagsRaw.length > 0);
                        return (
                          <>
                            {hasSecurityHold && (
                              <div
                                role="alert"
                                className="validation-banner"
                                style={{
                                  borderColor: "var(--danger-border)",
                                  background: "var(--danger-bg)",
                                }}
                              >
                                <strong style={{ display: "inline-flex", alignItems: "center", gap: "0.35rem" }}>
                                  <ShieldAlert size={16} aria-hidden="true" />
                                  {t.inspector.securityBannerTitle}
                                </strong>
                                <p style={{ margin: "0.35rem 0 0.45rem", fontSize: "0.83rem" }}>
                                  {t.inspector.securityBannerDesc}
                                </p>
                                {securityErrors.length > 0 && (
                                  <ul>
                                    {securityErrors.map((err, i) => (
                                      <li key={`sec-${i}`}>{err.message}</li>
                                    ))}
                                  </ul>
                                )}
                              </div>
                            )}
                            {regularErrors.length > 0 && (
                              <div role="alert" className="validation-banner">
                                <strong style={{ display: "inline-flex", alignItems: "center", gap: "0.35rem" }}>
                                  <ShieldAlert size={16} aria-hidden="true" />
                                  {t.inspector.checksFlagged} ({regularErrors.length})
                                </strong>
                                <ul>
                                  {regularErrors.map((err, i) => (
                                    <li key={`${err.rule}-${i}`}>
                                      <strong>{humanizeField(err.field)}</strong>: {err.message}
                                    </li>
                                  ))}
                                </ul>
                              </div>
                            )}
                          </>
                        );
                      })()}

                      {showExceptionBox && detail.document.status !== "DELIVERED" && (
                        <div className="exception-override-card">
                          <strong>{t.inspector.exceptionTitle}</strong>
                          <span>{t.inspector.exceptionDesc}</span>
                          <label htmlFor={exceptionReasonId} className="visually-hidden">
                            {t.a11y.exceptionReasonLabel}
                          </label>
                          <input
                            id={exceptionReasonId}
                            type="text"
                            dir="auto"
                            placeholder={t.inspector.exceptionPlaceholder}
                            value={exceptionReason}
                            onChange={(e) => setExceptionReason(e.target.value)}
                          />
                          <div style={{ display: "flex", justifyContent: "flex-end", gap: "0.5rem" }}>
                            <button
                              type="button"
                              className="btn btn-sm"
                              onClick={() => setShowExceptionBox(false)}
                            >
                              {t.inspector.cancelBtn}
                            </button>
                            <button
                              type="button"
                              className="btn btn-sm btn-ink"
                              disabled={busy || exceptionReason.trim().length < 3}
                              onClick={() => void handleApprove(true)}
                            >
                              {t.inspector.exceptionBtn}
                            </button>
                          </div>
                        </div>
                      )}

                      {mathProof && (
                        <div className={`policy-strip ${mathProof.matched ? "matched" : "mismatch"}`}>
                          <span>
                            {mathProof.matched ? t.inspector.mathVerified : t.inspector.mathMismatch}
                            {mathProof.summary}
                          </span>
                          {!mathProof.matched && detail.document.status !== "DELIVERED" && (
                            <button
                              type="button"
                              className="btn btn-sm btn-ink"
                              onClick={() => {
                                setFormData((prev) => ({
                                  ...prev,
                                  [mathProof.fixField]: mathProof.suggestedValue,
                                }));
                                setValidationErrors((prev) =>
                                  prev.filter((e) => e.rule !== mathProof.ruleName)
                                );
                                setActiveField(mathProof.fixField);
                                triggerFieldFlash(mathProof.fixField);
                              }}
                            >
                              {t.inspector.setFieldPrefix} {humanizeField(mathProof.fixField)} = {mathProof.formattedSuggested}
                            </button>
                          )}
                        </div>
                      )}

                      <div className="field-grid">
                        {scalarFields.map((field) => {
                          const spec = detail.pipeline?.schema?.[field];
                          const errs = errorByField[field] ?? [];
                          const conf = detail.extraction?.confidences?.[field];
                          const inputId = `field-${field}`;
                          const errId = `err-${field}`;
                          const isLow = typeof conf === "number" && conf < 0.9;
                          const hasErr = errs.length > 0;
                          const lowConfOnly = isLow && !hasErr;
                          const isReadOnly = detail.document.status === "DELIVERED";
                          const origVal = initialSnapshot[field];
                          const currVal = formData[field];
                          const fieldChanged =
                            String(origVal ?? "").trim() !== String(currVal ?? "").trim();
                          const boolLabelId = `${inputId}-label`;

                          return (
                            <div
                              className={`field-card ${activeField === field ? "field-active" : ""} ${
                                flashedField === field ? "field-flash-ok" : ""
                              }`}
                              key={field}
                            >
                              <div className="field-head">
                                {spec?.type === "boolean" ? (
                                  <span id={boolLabelId} className="field-label-text" title={field}>
                                    {humanizeField(field)}
                                    {spec?.required ? <span aria-hidden="true"> *</span> : null}
                                  </span>
                                ) : (
                                  <label htmlFor={inputId} title={field}>
                                    {humanizeField(field)}
                                    {spec?.required ? <span aria-hidden="true"> *</span> : null}
                                  </label>
                                )}
                                {typeof conf === "number" && (
                                  <span className={`conf-pill ${isLow ? "low" : ""}`}>
                                    {Math.round(conf * 100)}%
                                  </span>
                                )}
                              </div>
                              {spec?.enum && spec.enum.length > 0 ? (
                                <select
                                  id={inputId}
                                  name={field}
                                  dir="auto"
                                  disabled={isReadOnly}
                                  required={Boolean(spec?.required)}
                                  aria-invalid={hasErr ? "true" : undefined}
                                  data-low-conf={lowConfOnly ? "true" : undefined}
                                  aria-describedby={hasErr ? errId : undefined}
                                  value={
                                    formData[field] === undefined || formData[field] === null
                                      ? ""
                                      : String(formData[field])
                                  }
                                  onFocus={() => setActiveField(field)}
                                  onChange={(e) => {
                                    const val = e.target.value;
                                    setFormData((prev) => ({ ...prev, [field]: val }));
                                    if (errs.length > 0) {
                                      setValidationErrors((prev) =>
                                        prev.filter((item) => item.field !== field)
                                      );
                                    }
                                  }}
                                >
                                  <option value="">{t.inspector.selectOption}</option>
                                  {Boolean(formData[field]) &&
                                    !spec.enum.some(
                                      (opt) => opt.toLowerCase() === String(formData[field]).toLowerCase()
                                    ) && (
                                      <option value={String(formData[field])}>
                                        {String(formData[field])} ({t.inspector.outOfOptions})
                                      </option>
                                    )}
                                  {spec.enum.map((opt) => (
                                    <option key={opt} value={opt}>
                                      {opt}
                                    </option>
                                  ))}
                                </select>
                              ) : spec?.type === "boolean" ? (
                                <label className="bool-toggle" htmlFor={inputId}>
                                  <input
                                    id={inputId}
                                    name={field}
                                    type="checkbox"
                                    disabled={isReadOnly}
                                    aria-labelledby={boolLabelId}
                                    aria-invalid={hasErr ? "true" : undefined}
                                    aria-describedby={hasErr ? errId : undefined}
                                    checked={toBool(formData[field])}
                                    onFocus={() => setActiveField(field)}
                                    onChange={(e) => {
                                      const checked = e.target.checked;
                                      setFormData((prev) => ({ ...prev, [field]: checked }));
                                      if (errs.length > 0) {
                                        setValidationErrors((prev) =>
                                          prev.filter((item) => item.field !== field)
                                        );
                                      }
                                    }}
                                  />
                                  <span>{toBool(formData[field]) ? t.inspector.boolTrue : t.inspector.boolFalse}</span>
                                </label>
                              ) : (
                                <input
                                  id={inputId}
                                  name={field}
                                  dir="auto"
                                  disabled={isReadOnly}
                                  type={
                                    spec?.type === "date" &&
                                    (formData[field] === undefined ||
                                      formData[field] === null ||
                                      String(formData[field]).trim() === "" ||
                                      isValidISODate(String(formData[field])))
                                      ? "date"
                                      : "text"
                                  }
                                  placeholder={spec?.type === "date" ? "YYYY-MM-DD" : undefined}
                                  inputMode={spec?.type === "number" ? "decimal" : undefined}
                                  spellCheck={false}
                                  required={Boolean(spec?.required)}
                                  aria-invalid={hasErr ? "true" : undefined}
                                  data-low-conf={lowConfOnly ? "true" : undefined}
                                  aria-describedby={hasErr ? errId : undefined}
                                  value={
                                    formData[field] === undefined || formData[field] === null
                                      ? ""
                                      : String(formData[field])
                                  }
                                  onFocus={() => setActiveField(field)}
                                  onChange={(e) => {
                                    const val = e.target.value;
                                    setFormData((prev) => ({ ...prev, [field]: val }));
                                    if (errs.length > 0) {
                                      setValidationErrors((prev) =>
                                        prev.filter((item) => item.field !== field)
                                      );
                                    }
                                  }}
                                />
                              )}
                              {fieldChanged && !isReadOnly && (
                                <div className="field-diff-row">
                                  <span className="field-diff-pill">
                                    {t.inspector.editedFromPrefix} <bdi dir="auto">{String(origVal ?? "")}</bdi>)
                                  </span>
                                  <button
                                    type="button"
                                    className="btn-link-reset"
                                    onClick={() => {
                                      setFormData((prev) => ({ ...prev, [field]: origVal }));
                                      triggerFieldFlash(field);
                                    }}
                                  >
                                    {t.inspector.resetField}
                                  </button>
                                </div>
                              )}
                              {errs.length > 0 && (
                                <span id={errId} className="field-err-msg">
                                  {errs[0].message}
                                </span>
                              )}
                            </div>
                          );
                        })}
                      </div>

                      {arrayFields.map(([arrField, arrSpec]) => {
                        const cols = orderedItemColumns(arrSpec.items);
                        const rows = Array.isArray(formData[arrField])
                          ? (formData[arrField] as Array<Record<string, unknown>>)
                          : [];
                        const isReadOnly = detail.document.status === "DELIVERED";
                        return (
                          <div key={arrField} onMouseEnter={() => setActiveField(arrField)}>
                            <div className="field-head" style={{ marginBottom: "0.35rem" }}>
                              <h3 className="array-section-title">
                                {humanizeField(arrField)} ({rows.length})
                              </h3>
                              <button
                                type="button"
                                className="btn btn-sm"
                                disabled={isReadOnly}
                                onClick={() => addArrayRow(arrField, arrSpec.items)}
                              >
                                <Plus size={14} aria-hidden="true" />
                                {t.inspector.addRow}
                              </button>
                            </div>
                            <div className="table-wrapper">
                              <table className="line-items-table">
                                <caption className="visually-hidden">
                                  {t.a11y.editableTablePrefix}: {humanizeField(arrField)}
                                </caption>
                                <thead>
                                  <tr>
                                    {cols.map(([colKey, colSpec]) => (
                                      <th
                                        scope="col"
                                        key={colKey}
                                        className={colSpec.type === "string" || colKey === "description" ? "col-desc" : "col-num"}
                                      >
                                        {humanizeField(colKey)}
                                      </th>
                                    ))}
                                    <th scope="col" className="col-action">{t.a11y.tableDelCol}</th>
                                  </tr>
                                </thead>
                                <tbody>
                                  {rows.map((row, idx) => (
                                    <tr key={idx}>
                                      {cols.map(([colKey, colSpec]) => (
                                        <td key={colKey}>
                                          {colSpec.type === "boolean" ? (
                                            <input
                                              type="checkbox"
                                              className="table-checkbox"
                                              disabled={isReadOnly}
                                              aria-label={`${humanizeField(arrField)} #${idx + 1} ${humanizeField(colKey)}`}
                                              checked={toBool(row[colKey])}
                                              onChange={(e) =>
                                                updateArrayCell(
                                                  arrField,
                                                  idx,
                                                  colKey,
                                                  colSpec,
                                                  e.target.checked
                                                )
                                              }
                                            />
                                          ) : (
                                            <input
                                              type={
                                                colSpec.type === "date" &&
                                                (row[colKey] === undefined ||
                                                  row[colKey] === null ||
                                                  String(row[colKey]).trim() === "" ||
                                                  isValidISODate(String(row[colKey])))
                                                  ? "date"
                                                  : "text"
                                              }
                                              placeholder={colSpec.type === "date" ? "YYYY-MM-DD" : undefined}
                                              dir="auto"
                                              spellCheck={false}
                                              disabled={isReadOnly}
                                              aria-label={`${humanizeField(arrField)} #${idx + 1} ${humanizeField(colKey)}`}
                                              className={`cell-input ${
                                                colSpec.type === "string" || colKey === "description" ? "desc" : "num"
                                              }`}
                                              inputMode={colSpec.type === "number" ? "decimal" : undefined}
                                              value={
                                                row[colKey] === undefined || row[colKey] === null
                                                  ? ""
                                                  : String(row[colKey])
                                              }
                                              onChange={(e) =>
                                                updateArrayCell(
                                                  arrField,
                                                  idx,
                                                  colKey,
                                                  colSpec,
                                                  e.target.value
                                                )
                                              }
                                            />
                                          )}
                                        </td>
                                      ))}
                                      <td>
                                        <button
                                          type="button"
                                          className="btn btn-sm btn-danger-outline"
                                          disabled={isReadOnly}
                                          aria-label={`${t.a11y.removeRowPrefix} ${idx + 1} (${humanizeField(arrField)})`}
                                          onClick={() => removeArrayRow(arrField, idx)}
                                        >
                                          <Trash2 size={14} aria-hidden="true" />
                                        </button>
                                      </td>
                                    </tr>
                                  ))}
                                  {rows.length === 0 && (
                                    <tr>
                                      <td
                                        colSpan={cols.length + 1}
                                        style={{ color: "var(--ink-muted)", fontSize: "0.78rem", padding: "0.65rem" }}
                                      >
                                        {t.inspector.noRows}
                                      </td>
                                    </tr>
                                  )}
                                </tbody>
                              </table>
                            </div>
                          </div>
                        );
                      })}

                      <div className="field-card">
                        <label htmlFor={noteId}>{t.inspector.memoryNoteLabel}</label>
                        <textarea
                          id={noteId}
                          name="review_note"
                          dir="auto"
                          rows={2}
                          disabled={detail.document.status === "DELIVERED"}
                          placeholder={t.inspector.memoryNotePlaceholder}
                          value={reviewNote}
                          onChange={(e) => setReviewNote(e.target.value)}
                        />
                        {detail.document.status !== "DELIVERED" && (
                          <label className="memory-opt-in" style={{ marginTop: "0.45rem" }}>
                            <input
                              type="checkbox"
                              checked={saveMemory}
                              onChange={(e) => setSaveMemory(e.target.checked)}
                            />
                            <span>{t.inspector.saveMemoryLabel}</span>
                          </label>
                        )}
                      </div>

                      <div className="action-footer sticky-footer">
                        <div className="kbd-hud">
                          <span><kbd>Tab</kbd> {t.inspector.kbdField}</span>
                          <span><kbd>J</kbd>/<kbd>K</kbd> {t.inspector.kbdDoc}</span>
                          <span><kbd>X</kbd> {t.inspector.kbdHighlight}</span>
                          <span><kbd>{IS_MAC ? "⌘+Enter" : "Ctrl+Enter"}</kbd> {t.inspector.kbdApprove}</span>
                          <button
                            type="button"
                            className="btn-link-reset"
                            aria-label={t.shortcuts.btnLabel}
                            onClick={() => setShortcutsOpen(true)}
                          >
                            <kbd>?</kbd>
                          </button>
                        </div>
                        <div className="footer-cta-group">
                          <button
                            type="button"
                            className="btn btn-danger-outline"
                            disabled={busy || detail.document.status === "DELIVERED"}
                            onClick={() => {
                              setRejectReason("");
                              setRejectModalOpen(true);
                            }}
                          >
                            <XCircle size={14} aria-hidden="true" />
                            {t.inspector.reject}
                          </button>
                          <button
                            type="submit"
                            className="btn btn-neon"
                            disabled={busy || detail.document.status === "DELIVERED"}
                          >
                            <CheckCircle2 size={14} aria-hidden="true" />
                            {t.inspector.approveSync}
                          </button>
                        </div>
                      </div>
                    </form>
                  </div>
                </div>
              )}
            </section>
          </main>
        ) : activeTab === "memory" ? (
          <CorrectionsView
            corrections={corrections}
            deleting={deletingCorrection}
            canOperate={!authRequired || authRole === "admin" || authRole === "manager"}
            t={t.memory}
            onRequestDelete={setDeleteCorrectionTarget}
          />
        ) : activeTab === "pipelines" ? (
          <Suspense fallback={<main id="main-workspace" tabIndex={-1} className="page-main" aria-busy="true" />}>
            <PipelinesView
              pipelines={pipelines}
              activePipeline={activePipeline}
              canManage={!authRequired || authRole === "admin"}
              t={t.pipelines}
              onChanged={async (nextName) => {
                const target = nextName || activePipeline;
                if (nextName) setActivePipeline(nextName);
                await fetchOverview(target, statusFilter, selectedId);
              }}
              onNotify={notify}
            />
          </Suspense>
        ) : activeTab === "evals" ? (
          <Suspense fallback={<main id="main-workspace" tabIndex={-1} className="page-main" aria-busy="true" />}>
            <EvalView
              activePipeline={activePipeline}
              canManage={!authRequired || authRole === "admin"}
              canRunEval={!authRequired || authRole === "admin" || authRole === "manager"}
              t={t.evals}
              categoryLabels={{
                cloud: t.settings.catCloud,
                gateway: t.settings.catGateway,
                local: t.settings.catLocal,
                builtin: t.settings.catBuiltin,
              }}
              onPipelineUpdated={() => void fetchOverview(activePipeline, statusFilter, selectedId)}
              onNotify={notify}
            />
          </Suspense>
        ) : activeTab === "settings" ? (
          <Suspense fallback={<main id="main-workspace" tabIndex={-1} className="page-main" aria-busy="true" />}>
            <SettingsView activePipeline={activePipeline} t={t.settings} a11y={t.a11y} onNotify={notify} />
          </Suspense>
        ) : (
          <DeliveriesView
            deliveries={deliveries}
            activePipeline={activePipeline}
            canViewAudit={!authRequired || authRole === "admin"}
            canOperate={!authRequired || authRole === "admin" || authRole === "manager"}
            busy={busy}
            t={t.deliveries}
            statusLabels={t.statuses}
            renderStatusBadge={(status, labels) => <DocStatusBadge status={status} labels={labels} />}
            onExportDownload={(format) => void handleExportDownload(format)}
            onSelectDocument={(docID) => {
              pendingSelectedIdRef.current = docID;
              setActiveTab("workbench");
              setStatusFilter("");
              setSelectedId(docID);
            }}
            onRetryDelivery={(docID) => void handleRetryDelivery(docID)}
          />
        )}
      </div>

      <ModalDialog
        open={Boolean(rejectModalOpen && detail)}
        title={t.inspector.rejectModalTitle}
        busy={busy}
        onClose={() => setRejectModalOpen(false)}
      >
        <p>{t.inspector.rejectModalDesc}</p>
        <div className="field-card">
          <label htmlFor={rejectReasonId}>{t.a11y.rejectReasonLabel}</label>
          <textarea
            id={rejectReasonId}
            dir="auto"
            rows={3}
            autoFocus
            placeholder={t.inspector.rejectReasonPlaceholder}
            value={rejectReason}
            onChange={(e) => setRejectReason(e.target.value)}
          />
        </div>
        <div className="modal-actions">
          <button
            type="button"
            className="btn btn-sm"
            disabled={busy}
            onClick={() => setRejectModalOpen(false)}
          >
            {t.inspector.cancelBtn}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-danger-outline"
            disabled={busy}
            onClick={() => void handleConfirmReject()}
          >
            <XCircle size={14} aria-hidden="true" />
            {t.inspector.confirmRejectBtn}
          </button>
        </div>
      </ModalDialog>

      <ModalDialog
        open={Boolean(pendingNav)}
        title={t.inspector.unsavedTitle}
        onClose={() => setPendingNav(null)}
      >
        <p>{t.inspector.unsavedDesc}</p>
        <div className="modal-actions">
          <button
            type="button"
            className="btn btn-sm btn-ink"
            autoFocus
            onClick={() => setPendingNav(null)}
          >
            {t.inspector.stayHereBtn}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-danger-outline"
            onClick={() => {
              const next = pendingNav;
              setPendingNav(null);
              if (!next) return;
              if (next.type === "doc") setSelectedId(next.id);
              else if (next.type === "tab") setActiveTab(next.tab);
              else if (next.type === "pipeline") setActivePipeline(next.pipeline);
              else if (next.type === "filter") setStatusFilter(next.filter);
            }}
          >
            {t.inspector.discardSwitchBtn}
          </button>
        </div>
      </ModalDialog>

      <ModalDialog
        open={Boolean(deleteCorrectionTarget)}
        title={
          deleteCorrectionTarget
            ? `${t.memory.deleteConfirmTitle} (${deleteCorrectionTarget.vendor_key})`
            : t.memory.deleteConfirmTitle
        }
        busy={deletingCorrection}
        onClose={() => setDeleteCorrectionTarget(null)}
      >
        <p>{t.memory.deleteConfirmDesc}</p>
        <div className="modal-actions">
          <button
            type="button"
            className="btn btn-sm"
            autoFocus
            disabled={deletingCorrection}
            onClick={() => setDeleteCorrectionTarget(null)}
          >
            {t.memory.cancelBtn}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-danger-outline"
            disabled={deletingCorrection}
            onClick={() => void handleConfirmDeleteCorrection()}
          >
            <Trash2 size={14} aria-hidden="true" />
            {t.memory.confirmDeleteBtn}
          </button>
        </div>
      </ModalDialog>

      <KeyboardShortcutsModal
        open={shortcutsOpen}
        isMac={IS_MAC}
        t={t.shortcuts}
        onClose={() => setShortcutsOpen(false)}
      />
    </div>
  );
}
