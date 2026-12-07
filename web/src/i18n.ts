export type Locale = "en" | "zh" | "ms";

const STORAGE_KEY = "tapis_locale";

export function readSavedLocale(): Locale {
  if (typeof window === "undefined") return "en";
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (raw === "en" || raw === "zh" || raw === "ms") return raw;
  } catch {
    // Ignore storage errors
  }
  return "en";
}

export function saveLocale(loc: Locale): void {
  if (typeof window === "undefined") return;
  try {
    window.localStorage.setItem(STORAGE_KEY, loc);
  } catch {
    // Ignore storage errors
  }
}

export interface UIStrings {
  tabs: {
    workbench: string;
    memory: string;
    deliveries: string;
    pipelines: string;
    evals: string;
    settings: string;
  };
  topbar: {
    autoRoute: string;
    uploadFiles: string;
    loadSample: string;
    liveStream: string;
  };
  kpi: {
    stp: string;
    needsReview: string;
    delivered: string;
    flywheel: string;
    interceptedSub: string;
    flywheelSub: string;
  };
  queue: {
    title: string;
    searchPlaceholder: string;
    review: string;
    synced: string;
    rejected: string;
    all: string;
    sortNewest: string;
    sortFilename: string;
    empty: string;
  };
  actions: {
    approveSync: string;
    reject: string;
    reextract: string;
    exportCsv: string;
  };
}

export const MESSAGES: Record<Locale, UIStrings> = {
  en: {
    tabs: {
      workbench: "Tapis Review Inbox",
      memory: "Vendor Correction Flywheel",
      deliveries: "Idempotent Sink Deliveries",
      pipelines: "YAML Pipeline Studio",
      evals: "Golden Dataset Evals",
      settings: "BYOK Providers & Settings",
    },
    topbar: {
      autoRoute: "Auto-Route",
      uploadFiles: "Upload Files",
      loadSample: "Load Sample",
      liveStream: "live",
    },
    kpi: {
      stp: "Straight-Through (STP)",
      needsReview: "Needs Review",
      delivered: "Delivered to Sink",
      flywheel: "Vendor Flywheel Rules",
      interceptedSub: "Intercepted by deterministic rules",
      flywheelSub: "Injected as future few-shot hints",
    },
    queue: {
      title: "Document Queue",
      searchPlaceholder: "Search filename, vendor, ID...",
      review: "Review",
      synced: "Synced",
      rejected: "Rejected",
      all: "All",
      sortNewest: "Newest",
      sortFilename: "Name",
      empty: "Queue is empty. Click Load Sample or drag-and-drop files anywhere.",
    },
    actions: {
      approveSync: "Approve & Sync",
      reject: "Reject",
      reextract: "Re-extract",
      exportCsv: "Export Flat CSV (Accounting)",
    },
  },
  zh: {
    tabs: {
      workbench: "Tapis 审核收件箱",
      memory: "供应商纠错飞轮",
      deliveries: "幂等同步投递记录",
      pipelines: "YAML 管道工作台",
      evals: "黄金样本回归评测",
      settings: "模型密钥与系统设置",
    },
    topbar: {
      autoRoute: "自动路由",
      uploadFiles: "上传单据",
      loadSample: "加载样例",
      liveStream: "实时",
    },
    kpi: {
      stp: "直通率 (STP)",
      needsReview: "待人工复核",
      delivered: "已同步至下游",
      flywheel: "飞轮记忆规则",
      interceptedSub: "由确定性规则拦截",
      flywheelSub: "自动注入后续 Few-Shot 提示",
    },
    queue: {
      title: "单据队列",
      searchPlaceholder: "搜索文件名、供应商、单号...",
      review: "待审核",
      synced: "已同步",
      rejected: "已驳回",
      all: "全部",
      sortNewest: "最新",
      sortFilename: "文件名",
      empty: "队列为空。点击“加载样例”或将文件拖拽至窗口任意位置。",
    },
    actions: {
      approveSync: "通过并同步",
      reject: "驳回",
      reextract: "重新提取",
      exportCsv: "导出扁平会计 CSV",
    },
  },
  ms: {
    tabs: {
      workbench: "Peti Semakan Tapis",
      memory: "Memori Pembetulan Pembekal",
      deliveries: "Penghantaran Sink Idempoten",
      pipelines: "Studio Saluran YAML",
      evals: "Penilaian Dataset Emas",
      settings: "Pembekal BYOK & Tetapan",
    },
    topbar: {
      autoRoute: "Laluan Auto",
      uploadFiles: "Muat Naik",
      loadSample: "Muat Sampel",
      liveStream: "langsung",
    },
    kpi: {
      stp: "Lulus Automatik (STP)",
      needsReview: "Perlu Semakan",
      delivered: "Dihantar ke Sink",
      flywheel: "Peraturan Pembekal",
      interceptedSub: "Ditahan oleh peraturan deterministik",
      flywheelSub: "Disuntik sebagai panduan masa depan",
    },
    queue: {
      title: "Baris Dokumen",
      searchPlaceholder: "Cari fail, pembekal, ID...",
      review: "Semak",
      synced: "Selesai",
      rejected: "Ditolak",
      all: "Semua",
      sortNewest: "Terkini",
      sortFilename: "Nama",
      empty: "Tiada dokumen. Klik Muat Sampel atau seret fail ke sini.",
    },
    actions: {
      approveSync: "Lulus & Segerak",
      reject: "Tolak",
      reextract: "Ekstrak Semula",
      exportCsv: "Eksport CSV Perakaunan",
    },
  },
};
