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
  statuses: {
    NEEDS_REVIEW: string;
    APPROVED_AUTO: string;
    APPROVED_HUMAN: string;
    DELIVERED: string;
    DELIVERY_FAILED: string;
    REJECTED: string;
    EXTRACTING: string;
    DELIVERING: string;
  };
  topbar: {
    autoDetect: string;
    autoDetectTitle: string;
    uploadFiles: string;
    loadSample: string;
    liveStream: string;
    refresh: string;
    lock: string;
  };
  kpi: {
    autoRate: string;
    needsReview: string;
    synced: string;
    learningRules: string;
    autoSub: string;
    interceptedSub: string;
    spendPrefix: string;
    learningSub: string;
  };
  queue: {
    title: string;
    searchPlaceholder: string;
    review: string;
    synced: string;
    failed: string;
    rejected: string;
    all: string;
    sortNewest: string;
    sortFilename: string;
    empty: string;
    unclassified: string;
    quarantinedBadge: string;
  };
  hero: {
    title: string;
    defaultDesc: string;
    runSample: string;
    uploadLocal: string;
    dropTitlePrefix: string;
    dropDesc: string;
  };
  inspector: {
    title: string;
    highlightBtn: string;
    rescan: string;
    retrySync: string;
    checksFlagged: string;
    mathVerified: string;
    mathMismatch: string;
    addRow: string;
    noRows: string;
    memoryNoteLabel: string;
    memoryNotePlaceholder: string;
    approveSync: string;
    reject: string;
    dismiss: string;
    boolTrue: string;
    boolFalse: string;
    selectOption: string;
    outOfOptions: string;
    kbdField: string;
    kbdDoc: string;
    kbdHighlight: string;
    kbdApprove: string;
    prevPage: string;
    nextPage: string;
    pageLabel: string;
    pdfFallbackPrefix: string;
    panZoomHint: string;
    editedFromPrefix: string;
    resetField: string;
    setFieldPrefix: string;
    qtySumLabel: string;
    totalQtyLabel: string;
    subtotalLabel: string;
    taxLabel: string;
    totalLabel: string;
    saveMemoryLabel: string;
    syncedReadOnlyNotice: string;
    exceptionTitle: string;
    exceptionDesc: string;
    exceptionPlaceholder: string;
    exceptionBtn: string;
    rejectModalTitle: string;
    rejectModalDesc: string;
    rejectReasonPlaceholder: string;
    confirmRejectBtn: string;
    cancelBtn: string;
    unsavedTitle: string;
    unsavedDesc: string;
    discardSwitchBtn: string;
    stayHereBtn: string;
    approvedSyncedPrefix: string;
    learnedPrefix: string;
    memorySkippedNote: string;
    checksStillFailing: string;
    rejectedToastPrefix: string;
    rescanToastPrefix: string;
    securityBannerTitle: string;
    securityBannerDesc: string;
    autoRepairedPrefix: string;
    loadingPreview: string;
  };
  memory: {
    title: string;
    badge: string;
    empty: string;
    deleteBtn: string;
    notePrefix: string;
    byPrefix: string;
    emptyVal: string;
    deleteConfirmTitle: string;
    deleteConfirmDesc: string;
    confirmDeleteBtn: string;
    cancelBtn: string;
    deletedToast: string;
    deleteFailedPrefix: string;
  };
  deliveries: {
    title: string;
    exportCsv: string;
    exportJsonl: string;
    exportFailedPrefix: string;
    colDoc: string;
    colKey: string;
    colDest: string;
    colStatus: string;
    colAttempts: string;
    colDetail: string;
    colAction: string;
    retryBtn: string;
    replayBtn: string;
    retryOkPrefix: string;
    retryFailPrefix: string;
    empty: string;
    auditTitle: string;
    auditVerifyBtn: string;
    auditVerifying: string;
    auditIntact: string;
    auditTampered: string;
    auditEventsLabel: string;
    auditColSeq: string;
    auditColAction: string;
    auditColActor: string;
    auditColTime: string;
    auditColHash: string;
    auditEmpty: string;
  };
  pipelines: {
    listTitle: string;
    newTemplate: string;
    galleryTitle: string;
    searchPlaceholder: string;
    allIndustries: string;
    industryFilterAria: string;
    noTemplateMatch: string;
    clearFiltersBtn: string;
    catAll: string;
    catGlobal: string;
    catApac: string;
    catEu: string;
    catLogistics: string;
    activeBadge: string;
    fieldsSuffix: string;
    rulesSuffix: string;
    policySuffix: string;
    loadTemplate: string;
    studioTitle: string;
    testSample: string;
    testing: string;
    testFile: string;
    deleteBtn: string;
    saveActivate: string;
    loadedBannerPrefix: string;
    loadedBannerSuffix: string;
    yamlErrorPrefix: string;
    previewTitle: string;
    wouldAuto: string;
    wouldReview: string;
    checksFailed: string;
    policyTrigger: string;
    editorLabel: string;
    sourcePrefix: string;
    destPrefix: string;
    savedToastPrefix: string;
    savedToastSuffix: string;
    testDonePrefix: string;
    testDoneSuffix: string;
    deletedToastPrefix: string;
    deleteFailedPrefix: string;
    unsavedTitle: string;
    unsavedDesc: string;
    discardBtn: string;
    stayBtn: string;
    deleteConfirmTitle: string;
    deleteConfirmDesc: string;
    confirmDeleteBtn: string;
    cancelBtn: string;
    readOnlyAdminNotice: string;
    filterAriaLabel: string;
    templateLoadErr: string;
    unsavedBadge: string;
    draftBtn: string;
    draftModalTitle: string;
    draftModalDesc: string;
    draftFileLabel: string;
    draftFileChoose: string;
    draftFileClear: string;
    draftPromptLabel: string;
    draftPromptPlaceholder: string;
    draftGenerateBtn: string;
    draftGenerating: string;
    draftNeedInputErr: string;
    draftDonePrefix: string;
    draftFailedPrefix: string;
  };
  evals: {
    title: string;
    badge: string;
    providerLabel: string;
    defaultProvider: string;
    providerDemo: string;
    providerGemini: string;
    providerAnthropic: string;
    providerOpenAI: string;
    modelLabel: string;
    modelPlaceholder: string;
    runBtn: string;
    running: string;
    colRun: string;
    colModel: string;
    colSamples: string;
    colAccuracy: string;
    colRulePass: string;
    colCost: string;
    colSpeed: string;
    colDetails: string;
    detailsBtn: string;
    hideDetailsBtn: string;
    mismatchLabel: string;
    docErrorLabel: string;
    noMismatches: string;
    testFailedPrefix: string;
    testCompletePrefix: string;
    loadErrPrefix: string;
    empty: string;
    insightsTitle: string;
    insightsBadge: string;
    insightsRecurringTag: string;
    insightsFixesUnit: string;
    insightsVendorsUnit: string;
    optimizeBtn: string;
    optimizing: string;
    optimizeAdminHint: string;
    optimizeFailedPrefix: string;
    optimizeOptimalToast: string;
    proposalTitle: string;
    proposalReviewBadge: string;
    proposalTargetsLabel: string;
    proposalBeforeLabel: string;
    proposalAfterLabel: string;
    proposalEmpty: string;
    proposalApplyBtn: string;
    proposalApplying: string;
    proposalDismissBtn: string;
    proposalAppliedToast: string;
    proposalApplyFailedPrefix: string;
  };
  settings: {
    title: string;
    encryptedBadge: string;
    monthSpend: string;
    uncapped: string;
    deleteExpired: string;
    testAI: string;
    defaultModelLabel: string;
    optAuto: string;
    optDemo: string;
    optGemini: string;
    optAnthropic: string;
    optOpenAI: string;
    modelOverrideLabel: string;
    fallbackModelLabel: string;
    fallbackModelPlaceholder: string;
    disableFallbackBtn: string;
    reasoningEffortLabel: string;
    fallbackEffortLabel: string;
    effortAuto: string;
    effortSameAsPrimary: string;
    effortNone: string;
    effortMinimal: string;
    effortLow: string;
    effortMedium: string;
    effortHigh: string;
    effortXHigh: string;
    spendCapLabel: string;
    geminiKeyLabel: string;
    anthropicKeyLabel: string;
    openaiKeyLabel: string;
    openaiBaseLabel: string;
    keySetBadge: string;
    keyPlaceholder: string;
    alertUrlLabel: string;
    sendTestAlert: string;
    publicUrlLabel: string;
    privacyHint: string;
    saveBtn: string;
    integrationsTitle: string;
    autoDetectEndpoint: string;
    messagingEndpoints: string;
    csvExportEndpoint: string;
    cliReference: string;
    purgeConfirmTitle: string;
    purgeConfirmDesc: string;
    confirmPurgeBtn: string;
    cancelBtn: string;
    invalidCapErr: string;
    invalidUrlErr: string;
    unsavedTestWarning: string;
    accessDeniedNotice: string;
    savedToast: string;
    saveFailedPrefix: string;
    connectedPrefix: string;
    failedPrefix: string;
    alertSentToast: string;
    alertFailedPrefix: string;
    purgedPrefix: string;
    purgedSuffix: string;
    purgeFailedPrefix: string;
    fetchModelsBtn: string;
    fetchingModels: string;
    modelsLoadedPrefix: string;
    modelsLoadedSuffix: string;
    modelsFailedPrefix: string;
    recommendedModelsLabel: string;
    liveModelsLabel: string;
    localPrivateBadge: string;
    nativePdfBadge: string;
    catCloud: string;
    catGateway: string;
    catLocal: string;
    catBuiltin: string;
  };
  auth: {
    connecting: string;
    title: string;
    subtitle: string;
    usernameLabel: string;
    passwordLabel: string;
    tokenLabel: string;
    unlockBtn: string;
    verifying: string;
  };
  loading: {
    extractSample: string;
    autoDetectUpload: string;
    uploadInto: string;
    nextTip: string;
    tips: string[];
  };
  recovery: {
    title: string;
    desc: string;
    reloadBtn: string;
  };
  a11y: {
    skipLink: string;
    primaryNav: string;
    languageGroup: string;
    pipelineSelect: string;
    uploadFiles: string;
    workflowSummary: string;
    documentQueue: string;
    searchDocuments: string;
    toggleSort: string;
    filterStatus: string;
    documentInspector: string;
    zoomOut: string;
    zoomIn: string;
    rotate90: string;
    docPreviewPrefix: string;
    tableDelCol: string;
    editableTablePrefix: string;
    removeRowPrefix: string;
    showSecret: string;
    hideSecret: string;
    pdfRenderFailed: string;
    liveConnectedTitle: string;
    localModeTitle: string;
    rejectReasonLabel: string;
    exceptionReasonLabel: string;
    clearSearchBtn: string;
    noSearchMatch: string;
    copyBtn: string;
    copiedToast: string;
    invalidCreds: string;
    defaultRejectReason: string;
  };
  shortcuts: {
    btnLabel: string;
    modalTitle: string;
    modalDesc: string;
    closeBtn: string;
    nextPrevDoc: string;
    toggleHighlights: string;
    approveSync: string;
    focusFields: string;
    zoomCanvas: string;
    closeDialog: string;
  };
}

export const MESSAGES: Record<Locale, UIStrings> = {
  en: {
    tabs: {
      workbench: "Review Inbox",
      memory: "Vendor Learning Rules",
      deliveries: "Sync & Export History",
      pipelines: "Workflow Templates & Rules",
      evals: "Accuracy Benchmark",
      settings: "AI Models & Settings",
    },
    statuses: {
      NEEDS_REVIEW: "Needs Review",
      APPROVED_AUTO: "Auto-Approved",
      APPROVED_HUMAN: "Approved",
      DELIVERED: "Synced",
      DELIVERY_FAILED: "Sync Failed",
      REJECTED: "Rejected",
      EXTRACTING: "Reading...",
      DELIVERING: "Syncing...",
    },
    topbar: {
      autoDetect: "Auto-Detect Type",
      autoDetectTitle: "Automatically detect which workflow template matches uploaded files",
      uploadFiles: "Upload Files",
      loadSample: "Load Sample",
      liveStream: "live",
      refresh: "Refresh workspace",
      lock: "Sign out & lock",
    },
    kpi: {
      autoRate: "Auto-Approved Rate",
      needsReview: "Needs Review",
      synced: "Synced & Exported",
      learningRules: "Vendor Learning Rules",
      autoSub: "auto-approved / total docs",
      interceptedSub: "Flagged by checks before sync",
      spendPrefix: "AI spend",
      learningSub: "Remembered automatically for future docs",
    },
    queue: {
      title: "Document Queue",
      searchPlaceholder: "Search filename, vendor, ID...",
      review: "Review",
      synced: "Synced",
      failed: "Failed",
      rejected: "Rejected",
      all: "All",
      sortNewest: "Newest",
      sortFilename: "Name",
      empty: "Queue is empty. Click Load Sample or drag-and-drop files anywhere.",
      unclassified: "unclassified",
      quarantinedBadge: "Security Hold",
    },
    hero: {
      title: "Turn Messy Documents Into Verified, Ready-to-Sync Data",
      defaultDesc:
        "Drop PDFs, invoices, receipts, or bank slips anywhere on this window. Tapis checks every total and rule before syncing clean records to your database or accounting software.",
      runSample: "Try Live Sample",
      uploadLocal: "Upload Local File",
      dropTitlePrefix: "Drop documents into",
      dropDesc: "PDF, PNG, JPG, WebP, SVG, or text files supported. Duplicate files are skipped automatically.",
    },
    inspector: {
      title: "Extracted Fields",
      highlightBtn: "Highlight Fields (X)",
      rescan: "Re-scan",
      retrySync: "Retry Sync",
      checksFlagged: "Checks Flagged Before Sync",
      mathVerified: "TOTALS MATCH: ",
      mathMismatch: "TOTALS MISMATCH: ",
      addRow: "Add Row",
      noRows: "No rows extracted yet. Click Add Row to insert manually.",
      memoryNoteLabel: "Note for This Vendor (remembered automatically on future documents)",
      memoryNotePlaceholder: "e.g. Tax amount is printed near the bottom right stamp for this supplier",
      approveSync: "Approve & Sync",
      reject: "Reject",
      dismiss: "Dismiss",
      boolTrue: "Yes (Enabled)",
      boolFalse: "No",
      selectOption: "-- Select --",
      outOfOptions: "not in allowed list",
      kbdField: "field",
      kbdDoc: "doc",
      kbdHighlight: "highlight",
      kbdApprove: "approve",
      prevPage: "Prev Page",
      nextPage: "Next Page",
      pageLabel: "Page",
      pdfFallbackPrefix: "PDF preview fallback",
      panZoomHint: "Drag canvas to pan when zoomed, or Ctrl+Scroll to zoom",
      editedFromPrefix: "Edited (AI:",
      resetField: "Reset",
      setFieldPrefix: "Set",
      qtySumLabel: "Line Qty Sum",
      totalQtyLabel: "Total Qty",
      subtotalLabel: "Subtotal",
      taxLabel: "Tax",
      totalLabel: "Total",
      saveMemoryLabel: "Remember these edits for future documents from this vendor",
      syncedReadOnlyNotice: "This document is already synced (read-only). Click Re-scan to reprocess it.",
      exceptionTitle: "Approve with Exception Reason",
      exceptionDesc: "If the original document has an unavoidable rounding difference or an external check is unavailable, enter a reason to approve anyway.",
      exceptionPlaceholder: "e.g. Supplier invoice printed 0.02 rounding discrepancy, verified by Finance",
      exceptionBtn: "Approve with Exception",
      rejectModalTitle: "Reject Document",
      rejectModalDesc: "Rejected documents will not be synced or exported. Enter a reason for the audit log.",
      rejectReasonPlaceholder: "e.g. Duplicate invoice, unreadable scan, or wrong recipient",
      confirmRejectBtn: "Confirm Reject",
      cancelBtn: "Cancel",
      unsavedTitle: "Unsaved Changes",
      unsavedDesc: "You have edited fields on this document. Switching now will discard your draft edits.",
      discardSwitchBtn: "Discard & Switch",
      stayHereBtn: "Keep Editing",
      approvedSyncedPrefix: "Approved and synced",
      learnedPrefix: "Learned rules for:",
      memorySkippedNote: "Not added to vendor rules.",
      checksStillFailing: "Some checks are still failing. Fix the highlighted fields or approve with an exception reason.",
      rejectedToastPrefix: "Rejected",
      rescanToastPrefix: "Re-scanned attempt",
      securityBannerTitle: "Security Quarantine: Suspicious Hidden Instructions Detected",
      securityBannerDesc: "This document triggered prompt-injection protection. Automated AI agents and clerk accounts are blocked from approving it until a manager or admin inspects it.",
      autoRepairedPrefix: "Auto-Repaired · Pass",
      loadingPreview: "Loading document preview...",
    },
    memory: {
      title: "Vendor Learning Rules",
      badge: "AUTO-LEARNING ON",
      empty: "No vendor rules learned yet. Edit and approve a document in Review Inbox to save your first rule.",
      deleteBtn: "Delete",
      notePrefix: "Note:",
      byPrefix: "by",
      emptyVal: "empty",
      deleteConfirmTitle: "Delete Vendor Learning Rule",
      deleteConfirmDesc: "Removing this rule means Tapis will stop applying these past corrections automatically for this vendor.",
      confirmDeleteBtn: "Confirm Delete",
      cancelBtn: "Cancel",
      deletedToast: "Deleted vendor learning rule.",
      deleteFailedPrefix: "Delete failed:",
    },
    deliveries: {
      title: "Sync & Export History",
      exportCsv: "Export Flat CSV (Accounting)",
      exportJsonl: "Export JSONL",
      exportFailedPrefix: "Export failed:",
      colDoc: "Document",
      colKey: "Unique Record Key",
      colDest: "Destination",
      colStatus: "Status",
      colAttempts: "Attempts",
      colDetail: "Result / Error",
      colAction: "Action",
      retryBtn: "Retry Sync",
      replayBtn: "Re-sync",
      retryOkPrefix: "Sync retried successfully for",
      retryFailPrefix: "Retry failed:",
      empty: "No synced records yet.",
      auditTitle: "Tamper-Proof Audit Log (SHA-256 Chain)",
      auditVerifyBtn: "Verify Integrity",
      auditVerifying: "Verifying...",
      auditIntact: "CHAIN VERIFIED INTACT",
      auditTampered: "TAMPERING DETECTED",
      auditEventsLabel: "events",
      auditColSeq: "#",
      auditColAction: "Event",
      auditColActor: "Actor",
      auditColTime: "Timestamp",
      auditColHash: "Entry Hash",
      auditEmpty: "No audit events recorded yet.",
    },
    pipelines: {
      listTitle: "Workflows",
      newTemplate: "New YAML",
      galleryTitle: "Workflow Template Gallery",
      searchPlaceholder: "Search country, industry, tag...",
      allIndustries: "All industries",
      industryFilterAria: "Filter templates by industry",
      noTemplateMatch: "No templates match the current search or filter.",
      clearFiltersBtn: "Clear filters",
      catAll: "All",
      catGlobal: "Global",
      catApac: "APAC",
      catEu: "EU",
      catLogistics: "Logistics",
      activeBadge: "ACTIVE",
      fieldsSuffix: "fields",
      rulesSuffix: "checks",
      policySuffix: "review triggers",
      loadTemplate: "Load Template",
      studioTitle: "Workflow Rules Editor (YAML)",
      testSample: "Test with Sample",
      testing: "Testing...",
      testFile: "Test Local File",
      deleteBtn: "Delete",
      saveActivate: "Save & Activate",
      loadedBannerPrefix: "Loaded template",
      loadedBannerSuffix: "into editor. Click Test with Sample to preview, or Save & Activate.",
      yamlErrorPrefix: "YAML Check Error:",
      previewTitle: "Test Preview (Not Saved)",
      wouldAuto: "WOULD AUTO-APPROVE",
      wouldReview: "WOULD SEND TO REVIEW",
      checksFailed: "Flagged Checks",
      policyTrigger: "Review Policy Trigger",
      editorLabel: "Workflow YAML Definition (saved locally and activated live without restart)",
      sourcePrefix: "input:",
      destPrefix: "export:",
      savedToastPrefix: "Workflow",
      savedToastSuffix: "saved and activated.",
      testDonePrefix: "Test preview finished",
      testDoneSuffix: "nothing saved or exported.",
      deletedToastPrefix: "Deleted workflow",
      deleteFailedPrefix: "Delete failed:",
      unsavedTitle: "Unsaved Workflow Changes",
      unsavedDesc: "You have unsaved YAML edits in the editor. Switching now will discard your changes.",
      discardBtn: "Discard & Continue",
      stayBtn: "Keep Editing",
      deleteConfirmTitle: "Delete Workflow",
      deleteConfirmDesc: "Are you sure you want to remove this workflow? Existing processed documents remain in the database.",
      confirmDeleteBtn: "Delete Workflow",
      cancelBtn: "Cancel",
      readOnlyAdminNotice: "Read-only mode: sign in with an admin role to edit, test, or delete workflow YAML definitions.",
      filterAriaLabel: "Filter templates by region or industry",
      templateLoadErr: "Could not load template gallery:",
      unsavedBadge: "UNSAVED",
      draftBtn: "Draft with AI",
      draftModalTitle: "Generate Workflow Draft with AI",
      draftModalDesc: "Upload a sample document and/or describe the fields and checks you need. The draft is verified by the built-in YAML validator before loading into the editor and is not saved until you click Save & Activate.",
      draftFileLabel: "Sample Document (optional)",
      draftFileChoose: "Choose Sample File",
      draftFileClear: "Remove",
      draftPromptLabel: "Workflow Requirements (optional if sample uploaded)",
      draftPromptPlaceholder: "e.g. Extract supplier, invoice date, line items, 8% tax check, and require manager review above $5,000...",
      draftGenerateBtn: "Generate Verified Draft",
      draftGenerating: "Generating & checking...",
      draftNeedInputErr: "Upload a sample file or describe the workflow requirements first.",
      draftDonePrefix: "Draft ready",
      draftFailedPrefix: "Draft generation failed:",
    },
    evals: {
      title: "Accuracy Benchmark",
      badge: "COMPARE AI MODELS SAFELY",
      providerLabel: "AI Provider to Test",
      defaultProvider: "Workflow Default (auto)",
      providerDemo: "Built-in Demo",
      providerGemini: "Google Gemini",
      providerAnthropic: "Anthropic Claude",
      providerOpenAI: "OpenAI-Compatible / Ollama",
      modelLabel: "Model Name Override (optional)",
      modelPlaceholder: "gemini-3.8-flash / gpt-6-luna",
      runBtn: "Run Accuracy Test",
      running: "Testing...",
      colRun: "Test ID",
      colModel: "Provider / Model",
      colSamples: "Approved Docs",
      colAccuracy: "Field Accuracy",
      colRulePass: "Rule Pass Rate",
      colCost: "Total Cost",
      colSpeed: "Avg Speed",
      colDetails: "Details",
      detailsBtn: "Inspect",
      hideDetailsBtn: "Hide",
      mismatchLabel: "Field mismatches",
      docErrorLabel: "Document error",
      noMismatches: "All checked fields matched approved values.",
      testFailedPrefix: "Accuracy test failed:",
      testCompletePrefix: "Accuracy test complete:",
      loadErrPrefix: "Failed to load benchmark runs:",
      empty: "No benchmark runs yet. Approve at least one document in Review Inbox, then click Run Accuracy Test.",
      insightsTitle: "Recurring Field Mistakes",
      insightsBadge: "CROSS-VENDOR PATTERNS",
      insightsRecurringTag: "Systemic",
      insightsFixesUnit: "fixes",
      insightsVendorsUnit: "vendors",
      optimizeBtn: "Suggest Guidance Fix",
      optimizing: "Analyzing mistakes...",
      optimizeAdminHint: "Admin permission required to generate and save workflow guidance.",
      optimizeFailedPrefix: "Guidance suggestion failed:",
      optimizeOptimalToast: "Extraction guidance already looks optimal for current results.",
      proposalTitle: "Suggested Extraction Guidance",
      proposalReviewBadge: "REVIEW BEFORE SAVING",
      proposalTargetsLabel: "Targeted fields:",
      proposalBeforeLabel: "Current guidance",
      proposalAfterLabel: "Proposed guidance",
      proposalEmpty: "(none set)",
      proposalApplyBtn: "Apply & Save Guidance",
      proposalApplying: "Saving...",
      proposalDismissBtn: "Dismiss",
      proposalAppliedToast: "Guidance saved. Click Run Accuracy Test to verify improvement.",
      proposalApplyFailedPrefix: "Failed to save guidance:",
    },
    settings: {
      title: "AI Models, Alerts & Data Governance",
      encryptedBadge: "AES-256-GCM Encrypted",
      monthSpend: "Month AI Spend:",
      uncapped: "(no cap)",
      deleteExpired: "Delete Expired Files",
      testAI: "Test AI Connection",
      defaultModelLabel: "Default AI Model Provider",
      optAuto: "Auto (use configured API key, or built-in Demo)",
      optDemo: "Built-in Demo (no API key needed)",
      optGemini: "Google Gemini (native PDF & image reading)",
      optAnthropic: "Anthropic Claude (native PDF & image reading)",
      optOpenAI: "OpenAI-Compatible (OpenAI / OpenRouter / Ollama)",
      modelOverrideLabel: "Primary Model ID (any model supported by your endpoint)",
      fallbackModelLabel: "Fallback / Escalation Model (optional; \"none\" = single-pass only)",
      fallbackModelPlaceholder: "Blank = retry same model, or type \"none\" to disable escalation",
      disableFallbackBtn: "Disable (none)",
      reasoningEffortLabel: "Reasoning Effort (optional)",
      fallbackEffortLabel: "Fallback Reasoning Effort (optional)",
      effortAuto: "Auto (provider / model default)",
      effortSameAsPrimary: "Same as Primary / Auto",
      effortNone: "Off (none / disable thinking)",
      effortMinimal: "Minimal",
      effortLow: "Low (fast & low cost)",
      effortMedium: "Medium (balanced)",
      effortHigh: "High (deep reasoning)",
      effortXHigh: "Extra High (xhigh)",
      spendCapLabel: "Monthly AI Spend Limit ($USD, 0 = unlimited)",
      geminiKeyLabel: "Google Gemini API Key",
      anthropicKeyLabel: "Anthropic API Key",
      openaiKeyLabel: "OpenAI-Compatible API Key",
      openaiBaseLabel: "Custom Endpoint (OpenRouter / Ollama)",
      keySetBadge: "Saved",
      keyPlaceholder: "Keep existing key",
      alertUrlLabel: "Alert Webhook URL (Slack / MS Teams / JSON)",
      sendTestAlert: "Send Test Alert",
      publicUrlLabel: "Public Workbench URL (for clickable alert links)",
      privacyHint: "Set TAPIS_MASTER_KEY to encrypt stored keys with AES-256-GCM. Set compliance.local_only in YAML to keep documents local.",
      saveBtn: "Save Settings",
      integrationsTitle: "Automatic Intake Endpoints & CLI Quick Reference",
      autoDetectEndpoint: "Auto-Detect Intake + Optional Multi-Page PDF Split (?split=true)",
      messagingEndpoints: "Messaging & Email Intake Webhooks (Telegram / WhatsApp / Email)",
      csvExportEndpoint: "Flat Accounting CSV Export (AutoCount / SQL Accounting / Xero)",
      cliReference: "Batch Folder Upload & Template Test CLI",
      purgeConfirmTitle: "Delete Expired Original Files",
      purgeConfirmDesc: "This permanently removes original PDF/image files past each workflow's retention_days limit. Extracted database records stay intact.",
      confirmPurgeBtn: "Delete Expired Files",
      cancelBtn: "Cancel",
      invalidCapErr: "Monthly AI spend limit must be a valid number greater than or equal to 0.",
      invalidUrlErr: "URLs must start with http:// or https://.",
      unsavedTestWarning: "You have unsaved API key or endpoint edits. Click Save Settings first so Test AI Connection uses your new values.",
      accessDeniedNotice: "Admin access required to view or modify AI keys, spend limits, and alert webhooks.",
      savedToast: "AI model, spend limit, and alert settings saved.",
      saveFailedPrefix: "Save failed:",
      connectedPrefix: "CONNECTED:",
      failedPrefix: "FAILED:",
      alertSentToast: "Test alert sent to your configured webhook URL.",
      alertFailedPrefix: "Alert test failed:",
      purgedPrefix: "Cleanup complete:",
      purgedSuffix: "expired original file(s) removed.",
      purgeFailedPrefix: "Cleanup failed:",
      fetchModelsBtn: "Fetch Live Models",
      fetchingModels: "Loading models...",
      modelsLoadedPrefix: "Loaded",
      modelsLoadedSuffix: "live models from provider.",
      modelsFailedPrefix: "Model discovery failed:",
      recommendedModelsLabel: "Optional quick-fill suggestions (you may type any custom model ID above):",
      liveModelsLabel: "Live models from endpoint (click to apply):",
      localPrivateBadge: "Local / Offline",
      nativePdfBadge: "Native PDF",
      catCloud: "Cloud Providers",
      catGateway: "Gateways & Custom Endpoints",
      catLocal: "Local & Self-Hosted ($0)",
      catBuiltin: "Built-in",
    },
    auth: {
      connecting: "Connecting to Tapis workbench...",
      title: "Tapis Access Lock",
      subtitle: "Protected workspace sign-in",
      usernameLabel: "Username",
      passwordLabel: "Password / Access Token",
      tokenLabel: "Access Token",
      unlockBtn: "Unlock Workbench",
      verifying: "Verifying...",
    },
    loading: {
      extractSample: "Reading sample document and running checks...",
      autoDetectUpload: "Detecting document type and reading fields...",
      uploadInto: "Reading document fields and running checks...",
      nextTip: "Next tip",
      tips: [
        "Press X to highlight where every extracted field was found on the original document.",
        "Press Cmd/Ctrl + Enter to approve and sync the active document right away.",
        "Press J and K to move down and up through the review queue without using your mouse.",
        "Use Test with Sample inside Workflow Templates & Rules to preview changes without saving.",
        "Turn on Auto-Detect Type in the top bar to sort mixed uploads into the right workflow automatically.",
      ],
    },
    recovery: {
      title: "Workbench Recovery",
      desc: "Tapis ran into an unexpected display error. Your saved documents and workflows remain safe.",
      reloadBtn: "Reload Workbench",
    },
    a11y: {
      skipLink: "Skip to main workspace",
      primaryNav: "Primary",
      languageGroup: "Language",
      pipelineSelect: "Active workflow",
      uploadFiles: "Upload document files",
      workflowSummary: "Workflow summary",
      documentQueue: "Document queue",
      searchDocuments: "Search documents",
      toggleSort: "Toggle queue sort order",
      filterStatus: "Filter queue by status",
      documentInspector: "Document review panel",
      zoomOut: "Zoom out",
      zoomIn: "Zoom in",
      rotate90: "Rotate 90 degrees",
      docPreviewPrefix: "Document preview",
      tableDelCol: "Remove",
      editableTablePrefix: "Editable table",
      removeRowPrefix: "Remove row",
      showSecret: "Show secret",
      hideSecret: "Hide secret",
      pdfRenderFailed: "Unable to render PDF",
      liveConnectedTitle: "Live updates connected",
      localModeTitle: "Local studio",
      rejectReasonLabel: "Rejection reason",
      exceptionReasonLabel: "Exception reason",
      clearSearchBtn: "Clear search",
      noSearchMatch: "No documents match your search.",
      copyBtn: "Copy",
      copiedToast: "Copied to clipboard.",
      invalidCreds: "Invalid username or access token.",
      defaultRejectReason: "Rejected by reviewer",
    },
    shortcuts: {
      btnLabel: "Keyboard shortcuts (?)",
      modalTitle: "Keyboard Shortcuts",
      modalDesc: "Speed through document reviews without lifting your hands off the keyboard.",
      closeBtn: "Close",
      nextPrevDoc: "Next / previous document in queue",
      toggleHighlights: "Toggle field highlights on document",
      approveSync: "Approve and sync active document",
      focusFields: "Move between extracted fields",
      zoomCanvas: "Zoom document preview smoothly",
      closeDialog: "Close open dialog",
    },
  },
  zh: {
    tabs: {
      workbench: "单据审核收件箱",
      memory: "供应商纠错记忆",
      deliveries: "同步与导出记录",
      pipelines: "工作流模板与规则",
      evals: "模型准确率评测",
      settings: "AI 模型与系统设置",
    },
    statuses: {
      NEEDS_REVIEW: "待人工复核",
      APPROVED_AUTO: "自动通过",
      APPROVED_HUMAN: "人工通过",
      DELIVERED: "已同步",
      DELIVERY_FAILED: "同步失败",
      REJECTED: "已驳回",
      EXTRACTING: "识别中...",
      DELIVERING: "同步中...",
    },
    topbar: {
      autoDetect: "自动识别类型",
      autoDetectTitle: "自动识别上传单据所属的工作流模板并归类",
      uploadFiles: "上传单据",
      loadSample: "加载样例",
      liveStream: "实时",
      refresh: "刷新工作台",
      lock: "退出并锁定",
    },
    kpi: {
      autoRate: "自动直通率",
      needsReview: "待人工复核",
      synced: "已同步导出",
      learningRules: "供应商学习规则",
      autoSub: "自动通过 / 单据总数",
      interceptedSub: "同步前由校验规则拦截",
      spendPrefix: "AI 费用",
      learningSub: "后续同供应商单据自动套用",
    },
    queue: {
      title: "单据队列",
      searchPlaceholder: "搜索文件名、供应商、单号...",
      review: "待复核",
      synced: "已同步",
      failed: "失败",
      rejected: "已驳回",
      all: "全部",
      sortNewest: "最新",
      sortFilename: "文件名",
      empty: "队列为空。点击“加载样例”或将文件拖拽至窗口任意位置。",
      unclassified: "未归类",
      quarantinedBadge: "安全隔离",
    },
    hero: {
      title: "将杂乱单据转化为核验无误、可直接入库的数据",
      defaultDesc:
        "将 PDF、发票、收据或银行水单拖到此处。Tapis 会逐项核对金额与业务规则，再同步至数据库或财务软件。",
      runSample: "运行实景样例",
      uploadLocal: "上传本地文件",
      dropTitlePrefix: "松开即可上传至",
      dropDesc: "支持 PDF、PNG、JPG、WebP、SVG 及文本文件。重复上传的相同文件会自动跳过。",
    },
    inspector: {
      title: "识别结果核对",
      highlightBtn: "高亮原图位置 (X)",
      rescan: "重新识别",
      retrySync: "重新同步",
      checksFlagged: "同步前校验提醒",
      mathVerified: "金额核对一致：",
      mathMismatch: "金额存在差异：",
      addRow: "新增一行",
      noRows: "暂未识别到明细行，点击“新增一行”可手动补充。",
      memoryNoteLabel: "供应商备注（后续收到该供应商单据时会自动参考）",
      memoryNotePlaceholder: "例如：该供应商税额印在右下角红章旁边",
      approveSync: "确认通过并同步",
      reject: "驳回",
      dismiss: "关闭",
      boolTrue: "是（已启用）",
      boolFalse: "否",
      selectOption: "-- 请选择 --",
      outOfOptions: "不在允许选项中",
      kbdField: "切换字段",
      kbdDoc: "切换单据",
      kbdHighlight: "高亮原图",
      kbdApprove: "通过并同步",
      prevPage: "上一页",
      nextPage: "下一页",
      pageLabel: "第",
      pdfFallbackPrefix: "PDF 预览降级显示",
      panZoomHint: "放大后可按住画布拖拽平移，或按住 Ctrl + 滚轮缩放",
      editedFromPrefix: "已修改 (原识别：",
      resetField: "还原",
      setFieldPrefix: "一键设为",
      qtySumLabel: "明细数量合计",
      totalQtyLabel: "单据总数量",
      subtotalLabel: "小计",
      taxLabel: "税额",
      totalLabel: "总额",
      saveMemoryLabel: "记住本次改法，后续收到该供应商单据时自动应用",
      syncedReadOnlyNotice: "该单据已完成同步（当前为只读状态）。如需重新处理请点击“重新识别”。",
      exceptionTitle: "填写例外说明并强制通过",
      exceptionDesc: "若供应商原票确实存在无法避免的尾差，或外部核验服务暂时不可用，请填写原因后强制放行。",
      exceptionPlaceholder: "例如：供应商原票多印 0.02 尾差，财务已复核放行",
      exceptionBtn: "按例外强制通过",
      rejectModalTitle: "驳回此单据",
      rejectModalDesc: "驳回后的单据不会同步或导出。请填写驳回原因以便留档审计。",
      rejectReasonPlaceholder: "例如：重复单据、扫描模糊无法辨认或抬头有误",
      confirmRejectBtn: "确认驳回",
      cancelBtn: "取消",
      unsavedTitle: "有未保存的修改",
      unsavedDesc: "你已修改当前单据的字段，现在切换将丢失尚未提交的草稿。",
      discardSwitchBtn: "放弃修改并切换",
      stayHereBtn: "留在此页",
      approvedSyncedPrefix: "已批准并同步",
      learnedPrefix: "已记住供应商字段：",
      memorySkippedNote: "本次未写入供应商记忆。",
      checksStillFailing: "仍有校验未通过，请修正标红字段，或填写例外说明强制通过。",
      rejectedToastPrefix: "已驳回",
      rescanToastPrefix: "已重新识别，尝试次数",
      securityBannerTitle: "安全隔离：检测到可疑隐藏指令或提示词注入",
      securityBannerDesc: "此单据已触发安全隔离机制。自动化 AI 代理及普通审核员已被禁止审批，必须由主管或管理员人工核查后处理。",
      autoRepairedPrefix: "自动自愈 · 第",
      loadingPreview: "正在加载文档预览...",
    },
    memory: {
      title: "供应商纠错记忆",
      badge: "自动学习已开启",
      empty: "暂无已学习的供应商规则。在审核收件箱中修改并通过一张单据即可自动保存首条规则。",
      deleteBtn: "删除",
      notePrefix: "备注：",
      byPrefix: "审核人",
      emptyVal: "空",
      deleteConfirmTitle: "删除供应商纠错规则",
      deleteConfirmDesc: "删除后，后续收到该供应商的单据时将不再自动应用这条历史纠错规则。",
      confirmDeleteBtn: "确认删除",
      cancelBtn: "取消",
      deletedToast: "已删除该条供应商纠错规则。",
      deleteFailedPrefix: "删除失败：",
    },
    deliveries: {
      title: "同步与导出记录",
      exportCsv: "导出扁平会计 CSV",
      exportJsonl: "导出 JSONL",
      exportFailedPrefix: "导出失败：",
      colDoc: "单据编号",
      colKey: "防重复单号键",
      colDest: "目标去向",
      colStatus: "状态",
      colAttempts: "次数",
      colDetail: "结果 / 错误说明",
      colAction: "操作",
      retryBtn: "重新同步",
      replayBtn: "再次同步",
      retryOkPrefix: "已重新同步单据",
      retryFailPrefix: "重试失败：",
      empty: "暂无同步导出记录。",
      auditTitle: "防篡改审计账本（SHA-256 哈希链）",
      auditVerifyBtn: "验证完整性",
      auditVerifying: "验证中...",
      auditIntact: "哈希链完好无损",
      auditTampered: "检测到篡改记录",
      auditEventsLabel: "条事件",
      auditColSeq: "序号",
      auditColAction: "事件",
      auditColActor: "操作者",
      auditColTime: "时间",
      auditColHash: "链式摘要",
      auditEmpty: "暂无审计事件记录。",
    },
    pipelines: {
      listTitle: "已启用工作流",
      newTemplate: "新建 YAML",
      galleryTitle: "全球与行业模板画廊",
      searchPlaceholder: "搜索国家、行业或标签...",
      allIndustries: "全部行业",
      industryFilterAria: "按行业筛选模板",
      noTemplateMatch: "没有符合当前筛选条件的模板。",
      clearFiltersBtn: "清除筛选",
      catAll: "全部",
      catGlobal: "通用",
      catApac: "亚太",
      catEu: "欧盟",
      catLogistics: "物流",
      activeBadge: "已启用",
      fieldsSuffix: "个字段",
      rulesSuffix: "条规则",
      policySuffix: "条复核策略",
      loadTemplate: "载入模板",
      studioTitle: "工作流规则编辑器 (YAML)",
      testSample: "用样例试跑",
      testing: "试跑中...",
      testFile: "上传文件试跑",
      deleteBtn: "删除",
      saveActivate: "保存并立即生效",
      loadedBannerPrefix: "已载入模板",
      loadedBannerSuffix: "到编辑器。可点击“用样例试跑”预览效果，或直接“保存并立即生效”。",
      yamlErrorPrefix: "YAML 校验错误：",
      previewTitle: "试跑预览（不写入数据库）",
      wouldAuto: "将自动通过",
      wouldReview: "将进入人工复核",
      checksFailed: "命中的校验提醒",
      policyTrigger: "命中复核策略",
      editorLabel: "工作流 YAML 定义（保存至本地 SQLite 并即时热生效，无需重启）",
      sourcePrefix: "来源：",
      destPrefix: "输出：",
      savedToastPrefix: "工作流",
      savedToastSuffix: "已保存并即时生效。",
      testDonePrefix: "试跑预览完成",
      testDoneSuffix: "未写入数据库或导出。",
      deletedToastPrefix: "已删除工作流",
      deleteFailedPrefix: "删除失败：",
      unsavedTitle: "工作流 YAML 尚未保存",
      unsavedDesc: "你在编辑器中有尚未保存的修改，立即切换将丢失当前草稿。",
      discardBtn: "放弃修改并继续",
      stayBtn: "留在此页",
      deleteConfirmTitle: "删除工作流",
      deleteConfirmDesc: "确认删除此工作流配置吗？已处理的历史单据记录仍保留在数据库中。",
      confirmDeleteBtn: "确认删除",
      cancelBtn: "取消",
      readOnlyAdminNotice: "当前为只读模式：需要管理员角色才能修改、试跑或删除工作流 YAML。",
      filterAriaLabel: "按地区或行业筛选工作流模板",
      templateLoadErr: "模板画廊加载失败：",
      unsavedBadge: "未保存",
      draftBtn: "AI 生成草稿",
      draftModalTitle: "用 AI 生成工作流 YAML 草稿",
      draftModalDesc: "上传 1 份样本单据，或用自然语言描述需要提取的字段与校验规则。草稿会先通过内置规则编译器校验后再填入编辑器，需人工审核并点击“保存并立即生效”才会启用。",
      draftFileLabel: "样本单据（选填，支持 PDF/图片/Office/邮件等）",
      draftFileChoose: "选择样本文件",
      draftFileClear: "移除",
      draftPromptLabel: "业务要求说明（上传样本时可选填）",
      draftPromptPlaceholder: "例如：提取供应商、单号、明细行、校验 8% 税率，金额超过 10,000 时要求经理复核...",
      draftGenerateBtn: "生成并校验草稿",
      draftGenerating: "正在生成并校验...",
      draftNeedInputErr: "请先上传样本文件，或输入一段业务要求说明。",
      draftDonePrefix: "草稿已生成",
      draftFailedPrefix: "草稿生成失败：",
    },
    evals: {
      title: "模型准确率评测",
      badge: "切换模型前先跑基准测试",
      providerLabel: "待测 AI 服务商",
      defaultProvider: "工作流默认（自动）",
      providerDemo: "内置演示模式",
      providerGemini: "Google Gemini",
      providerAnthropic: "Anthropic Claude",
      providerOpenAI: "OpenAI 兼容接口 / Ollama",
      modelLabel: "指定模型名称（选填）",
      modelPlaceholder: "gemini-3.8-flash / gpt-6-luna",
      runBtn: "运行准确率测试",
      running: "评测中...",
      colRun: "测试编号",
      colModel: "服务商 / 模型",
      colSamples: "已核验样本",
      colAccuracy: "字段准确率",
      colRulePass: "规则通过率",
      colCost: "总费用",
      colSpeed: "平均耗时",
      colDetails: "详情",
      detailsBtn: "查看差异",
      hideDetailsBtn: "收起",
      mismatchLabel: "字段差异明细",
      docErrorLabel: "单据报错",
      noMismatches: "所有核验字段均与人工通过结果一致。",
      testFailedPrefix: "准确率测试失败：",
      testCompletePrefix: "准确率测试完成：",
      loadErrPrefix: "加载评测记录失败：",
      empty: "暂无评测记录。先在审核收件箱至少通过 1 张单据，再点击“运行准确率测试”。",
      insightsTitle: "跨供应商高频出错字段",
      insightsBadge: "跨供应商共性统计",
      insightsRecurringTag: "共性问题",
      insightsFixesUnit: "次修正",
      insightsVendorsUnit: "家供应商",
      optimizeBtn: "生成提取指引建议",
      optimizing: "分析错题中...",
      optimizeAdminHint: "需要管理员权限才能生成并保存工作流提取指引。",
      optimizeFailedPrefix: "生成提取指引建议失败：",
      optimizeOptimalToast: "基于当前评测与修正记录，现有提取指引已足够完善。",
      proposalTitle: "建议更新的提取指引（人工审核后生效）",
      proposalReviewBadge: "需人工确认，不自动修改",
      proposalTargetsLabel: "针对字段：",
      proposalBeforeLabel: "当前提取指引",
      proposalAfterLabel: "建议新指引",
      proposalEmpty: "（未填写）",
      proposalApplyBtn: "采纳并保存指引",
      proposalApplying: "保存中...",
      proposalDismissBtn: "暂不采纳",
      proposalAppliedToast: "已保存新提取指引。点击“运行准确率测试”即可验证提升效果。",
      proposalApplyFailedPrefix: "保存提取指引失败：",
    },
    settings: {
      title: "AI 模型、告警通知与数据合规",
      encryptedBadge: "AES-256-GCM 静态加密",
      monthSpend: "本月 AI 费用：",
      uncapped: "（未设上限）",
      deleteExpired: "清理过期原件",
      testAI: "测试模型连接",
      defaultModelLabel: "默认 AI 模型服务商",
      optAuto: "自动选择（优先已配置的密钥，否则使用内置演示模式）",
      optDemo: "内置演示模式（无需 API 密钥）",
      optGemini: "Google Gemini（原生 PDF 与图像识别）",
      optAnthropic: "Anthropic Claude（原生 PDF 与图像识别）",
      optOpenAI: "OpenAI 兼容接口（OpenAI / OpenRouter / Ollama）",
      modelOverrideLabel: "主力模型名称（可自由填写任意模型 ID）",
      fallbackModelLabel: "回退 / 升级模型（选填；填 none 可关闭自动二次调用）",
      fallbackModelPlaceholder: "留空 = 同模型报错自修，填 none = 仅跑一轮控预算",
      disableFallbackBtn: "关闭自动回退 (none)",
      reasoningEffortLabel: "推理深度 / Effort（选填）",
      fallbackEffortLabel: "回退轮推理深度（选填）",
      effortAuto: "Auto（遵循模型默认）",
      effortSameAsPrimary: "跟随主力 / Auto",
      effortNone: "关闭思考 (none)",
      effortMinimal: "极低 (minimal)",
      effortLow: "低 (low，更快更省)",
      effortMedium: "中 (medium，均衡)",
      effortHigh: "高 (high，深度推理)",
      effortXHigh: "极高 (xhigh)",
      spendCapLabel: "每月 AI 费用上限（美元，0 表示不限）",
      geminiKeyLabel: "Google Gemini API 密钥",
      anthropicKeyLabel: "Anthropic API 密钥",
      openaiKeyLabel: "OpenAI 兼容 API 密钥",
      openaiBaseLabel: "自定义接口地址（OpenRouter / 本地 Ollama）",
      keySetBadge: "已保存",
      keyPlaceholder: "留空保持原密钥",
      alertUrlLabel: "告警 Webhook 地址（Slack / MS Teams / 通用 JSON）",
      sendTestAlert: "发送测试告警",
      publicUrlLabel: "工作台访问地址（用于告警直达链接）",
      privacyHint: "配置 TAPIS_MASTER_KEY 可启用 AES-256-GCM 静态加密；在 YAML 中设置 compliance.local_only 可严格禁止数据外发云端模型。",
      saveBtn: "保存设置",
      integrationsTitle: "自动收单接口与命令行速查",
      autoDetectEndpoint: "自动识别类型 + 可选多页 PDF 自动拆页 (?split=true)",
      messagingEndpoints: "聊天与邮件收单 Webhook（Telegram / WhatsApp / Email）",
      csvExportEndpoint: "扁平会计 CSV 导出接口（适配 AutoCount / SQL Accounting / Xero）",
      cliReference: "批量文件夹上传与模板自测命令",
      purgeConfirmTitle: "确认清理过期原件",
      purgeConfirmDesc: "此操作将永久删除磁盘上超过各工作流 retention_days 留存期限的原始 PDF/图片文件，数据库结构化审计记录保持不变。",
      confirmPurgeBtn: "确认清理",
      cancelBtn: "取消",
      invalidCapErr: "每月 AI 费用上限必须是大于等于 0 的有效数字。",
      invalidUrlErr: "地址必须以 http:// 或 https:// 开头。",
      unsavedTestWarning: "你输入了尚未保存的密钥或接口地址，请先点击“保存设置”再测试连接。",
      accessDeniedNotice: "需要管理员权限才能查看或修改 AI 密钥、费用上限与告警配置。",
      savedToast: "AI 模型、费用上限与告警配置已保存。",
      saveFailedPrefix: "保存失败：",
      connectedPrefix: "连接成功：",
      failedPrefix: "连接失败：",
      alertSentToast: "测试告警已发送至配置的 Webhook 地址。",
      alertFailedPrefix: "测试告警失败：",
      purgedPrefix: "清理完成：已删除",
      purgedSuffix: "份过期原件。",
      purgeFailedPrefix: "清理失败：",
      fetchModelsBtn: "拉取实时模型",
      fetchingModels: "正在获取模型列表...",
      modelsLoadedPrefix: "已拉取",
      modelsLoadedSuffix: "个可用实时模型。",
      modelsFailedPrefix: "拉取模型失败：",
      recommendedModelsLabel: "快捷参考模型（不限此列表，上方可自由填写任意模型 ID）：",
      liveModelsLabel: "接口实时模型（点击填入）：",
      localPrivateBadge: "本地离线",
      nativePdfBadge: "原生 PDF",
      catCloud: "云端模型商",
      catGateway: "聚合网关与自定义接口",
      catLocal: "本地与自托管（$0）",
      catBuiltin: "内置",
    },
    auth: {
      connecting: "正在连接 Tapis 工作台...",
      title: "Tapis 访问验证",
      subtitle: "受保护的工作空间登录",
      usernameLabel: "用户名",
      passwordLabel: "密码 / 访问令牌",
      tokenLabel: "访问令牌",
      unlockBtn: "解锁工作台",
      verifying: "验证中...",
    },
    loading: {
      extractSample: "正在识别样例单据并执行校验...",
      autoDetectUpload: "正在识别单据类型并提取字段...",
      uploadInto: "正在提取单据字段并执行校验...",
      nextTip: "下一条技巧",
      tips: [
        "按 X 键可在原图上高亮每个识别字段的对应位置。",
        "按 Cmd/Ctrl + Enter 可立即确认通过并同步当前单据。",
        "按 J 和 K 键可在单据队列中快速上下切换，全程免鼠标。",
        "在“工作流模板与规则”中点“用样例试跑”，不写数据库即可测试规则。",
        "开启顶栏“自动识别类型”后，混杂上传的发票、水单、收据会自动归类。",
      ],
    },
    recovery: {
      title: "界面异常恢复",
      desc: "页面遇到意外渲染异常。你已保存的单据与工作流配置完全安全。",
      reloadBtn: "重新加载工作台",
    },
    a11y: {
      skipLink: "跳至主工作区",
      primaryNav: "主导航",
      languageGroup: "切换语言",
      pipelineSelect: "当前工作流",
      uploadFiles: "上传单据文件",
      workflowSummary: "工作流概览指标",
      documentQueue: "单据队列",
      searchDocuments: "搜索单据",
      toggleSort: "切换队列排序方式",
      filterStatus: "按状态筛选队列",
      documentInspector: "单据复核面板",
      zoomOut: "缩小预览",
      zoomIn: "放大预览",
      rotate90: "顺时针旋转 90 度",
      docPreviewPrefix: "单据预览",
      tableDelCol: "删除",
      editableTablePrefix: "可编辑明细表",
      removeRowPrefix: "删除第",
      showSecret: "显示密钥",
      hideSecret: "隐藏密钥",
      pdfRenderFailed: "无法渲染 PDF",
      liveConnectedTitle: "实时推送已连接",
      localModeTitle: "本地工作台",
      rejectReasonLabel: "驳回原因",
      exceptionReasonLabel: "例外说明",
      clearSearchBtn: "清空搜索",
      noSearchMatch: "未找到匹配当前搜索条件的单据。",
      copyBtn: "复制",
      copiedToast: "已复制到剪贴板。",
      invalidCreds: "用户名或访问令牌无效。",
      defaultRejectReason: "审核员手动驳回",
    },
    shortcuts: {
      btnLabel: "键盘快捷键 (?)",
      modalTitle: "键盘快捷键",
      modalDesc: "全程免鼠标，快速完成单据核对与放行。",
      closeBtn: "关闭",
      nextPrevDoc: "切换队列中的下一张 / 上一张单据",
      toggleHighlights: "开启或关闭原图字段高亮框",
      approveSync: "批准并同步当前单据",
      focusFields: "在各识别字段之间依次切换焦点",
      zoomCanvas: "平滑缩放单据原图",
      closeDialog: "关闭当前弹窗",
    },
  },
  ms: {
    tabs: {
      workbench: "Peti Semakan",
      memory: "Peraturan Pembekal",
      deliveries: "Rekod Segerak & Eksport",
      pipelines: "Templat & Peraturan Aliran",
      evals: "Penanda Aras Ketepatan",
      settings: "Model AI & Tetapan",
    },
    statuses: {
      NEEDS_REVIEW: "Perlu Semak",
      APPROVED_AUTO: "Lulus Auto",
      APPROVED_HUMAN: "Diluluskan",
      DELIVERED: "Disegerak",
      DELIVERY_FAILED: "Gagal Segerak",
      REJECTED: "Ditolak",
      EXTRACTING: "Membaca...",
      DELIVERING: "Menyegerak...",
    },
    topbar: {
      autoDetect: "Kesan Jenis Auto",
      autoDetectTitle: "Kesan templat aliran kerja yang sepadan secara automatik",
      uploadFiles: "Muat Naik",
      loadSample: "Muat Sampel",
      liveStream: "langsung",
      refresh: "Muat semula",
      lock: "Log keluar & kunci",
    },
    kpi: {
      autoRate: "Kadar Lulus Auto",
      needsReview: "Perlu Semakan",
      synced: "Disegerak & Dieksport",
      learningRules: "Peraturan Pembekal",
      autoSub: "lulus auto / jumlah dokumen",
      interceptedSub: "Ditahan oleh semakan sebelum segerak",
      spendPrefix: "Kos AI",
      learningSub: "Diingati automatik untuk dokumen akan datang",
    },
    queue: {
      title: "Baris Dokumen",
      searchPlaceholder: "Cari fail, pembekal, ID...",
      review: "Semak",
      synced: "Selesai",
      failed: "Gagal",
      rejected: "Ditolak",
      all: "Semua",
      sortNewest: "Terkini",
      sortFilename: "Nama",
      empty: "Tiada dokumen. Klik Muat Sampel atau seret fail ke sini.",
      unclassified: "belum dikelas",
      quarantinedBadge: "Kuarantin",
    },
    hero: {
      title: "Tukar Dokumen Berselerak Kepada Data Tepat & Sedia Segerak",
      defaultDesc:
        "Seret PDF, invois, resit atau slip bank ke sini. Tapis menyemak setiap jumlah dan peraturan sebelum menyegerak ke pangkalan data atau perisian perakaunan.",
      runSample: "Cuba Sampel Langsung",
      uploadLocal: "Muat Naik Fail",
      dropTitlePrefix: "Lepaskan dokumen ke",
      dropDesc: "Menyokong PDF, PNG, JPG, WebP, SVG dan teks. Fail pendua dilangkau secara automatik.",
    },
    inspector: {
      title: "Medan Diekstrak",
      highlightBtn: "Serlahkan Medan (X)",
      rescan: "Imbas Semula",
      retrySync: "Cuba Semula",
      checksFlagged: "Semakan Ditahan Sebelum Segerak",
      mathVerified: "JUMLAH SEPADAN: ",
      mathMismatch: "JUMLAH TIDAK SEPADAN: ",
      addRow: "Tambah Baris",
      noRows: "Tiada baris diekstrak. Klik Tambah Baris untuk masukkan secara manual.",
      memoryNoteLabel: "Nota Pembekal (diingati automatik untuk dokumen akan datang)",
      memoryNotePlaceholder: "cth. Cukai SST dicetak di penjuru kanan bawah untuk pembekal ini",
      approveSync: "Lulus & Segerak",
      reject: "Tolak",
      dismiss: "Tutup",
      boolTrue: "Ya (Aktif)",
      boolFalse: "Tidak",
      selectOption: "-- Pilih --",
      outOfOptions: "tiada dalam senarai dibenarkan",
      kbdField: "medan",
      kbdDoc: "dokumen",
      kbdHighlight: "serlah",
      kbdApprove: "luluskan",
      prevPage: "Halaman Sebelum",
      nextPage: "Halaman Seterusnya",
      pageLabel: "Halaman",
      pdfFallbackPrefix: "Pratonton PDF gantian",
      panZoomHint: "Seret kanvas apabila dizum, atau Ctrl+Tatal untuk zum",
      editedFromPrefix: "Disunting (AI:",
      resetField: "Tetap Semula",
      setFieldPrefix: "Tetapkan",
      qtySumLabel: "Jumlah Kuantiti Baris",
      totalQtyLabel: "Jumlah Keseluruhan",
      subtotalLabel: "Subjumlah",
      taxLabel: "Cukai",
      totalLabel: "Jumlah",
      saveMemoryLabel: "Ingat suntingan ini untuk dokumen akan datang pembekal ini",
      syncedReadOnlyNotice: "Dokumen ini telah disegerak (baca sahaja). Klik Imbas Semula untuk proses semula.",
      exceptionTitle: "Luluskan Dengan Sebab Pengecualian",
      exceptionDesc: "Jika dokumen asal mempunyai perbezaan pembundaran yang tidak dapat dielakkan, masukkan sebab untuk meluluskan juga.",
      exceptionPlaceholder: "cth. Invois pembekal ada perbezaan 0.02, disahkan oleh Kewangan",
      exceptionBtn: "Lulus Dengan Pengecualian",
      rejectModalTitle: "Tolak Dokumen",
      rejectModalDesc: "Dokumen yang ditolak tidak akan disegerak atau dieksport. Masukkan sebab untuk rekod audit.",
      rejectReasonPlaceholder: "cth. Invois pendua, imbasan kabur atau penerima salah",
      confirmRejectBtn: "Sahkan Tolakan",
      cancelBtn: "Batal",
      unsavedTitle: "Perubahan Belum Disimpan",
      unsavedDesc: "Anda telah menyunting medan pada dokumen ini. Menukar sekarang akan membuang draf anda.",
      discardSwitchBtn: "Buang & Tukar",
      stayHereBtn: "Terus Menyunting",
      approvedSyncedPrefix: "Diluluskan dan disegerak",
      learnedPrefix: "Peraturan pembekal disimpan untuk:",
      memorySkippedNote: "Tidak disimpan ke peraturan pembekal.",
      checksStillFailing: "Beberapa semakan masih gagal. Betulkan medan bertanda atau luluskan dengan sebab pengecualian.",
      rejectedToastPrefix: "Ditolak",
      rescanToastPrefix: "Diimbas semula cubaan",
      securityBannerTitle: "Kuarantin Keselamatan: Arahan Tersembunyi Dikesan",
      securityBannerDesc: "Dokumen ini mencetuskan perlindungan suntikan arahan. Ejen AI automatik dan kerani disekat daripada meluluskannya sehingga pengurus atau pentadbir membuat semakan.",
      autoRepairedPrefix: "Dibetulkan Auto · Cubaan",
      loadingPreview: "Memuatkan pratonton dokumen...",
    },
    memory: {
      title: "Peraturan Pembekal",
      badge: "PEMBELAJARAN AUTO AKTIF",
      empty: "Tiada peraturan pembekal lagi. Sunting dan luluskan satu dokumen di Peti Semakan untuk mula menyimpan.",
      deleteBtn: "Padam",
      notePrefix: "Nota:",
      byPrefix: "oleh",
      emptyVal: "kosong",
      deleteConfirmTitle: "Padam Peraturan Pembekal",
      deleteConfirmDesc: "Memadam peraturan ini bermakna Tapis tidak lagi akan menggunakan pembetulan lalu secara automatik untuk pembekal ini.",
      confirmDeleteBtn: "Sahkan Padam",
      cancelBtn: "Batal",
      deletedToast: "Peraturan pembekal dipadam.",
      deleteFailedPrefix: "Gagal memadam:",
    },
    deliveries: {
      title: "Rekod Segerak & Eksport",
      exportCsv: "Eksport CSV Perakaunan",
      exportJsonl: "Eksport JSONL",
      exportFailedPrefix: "Eksport gagal:",
      colDoc: "Dokumen",
      colKey: "Kunci Unik Rekod",
      colDest: "Destinasi",
      colStatus: "Status",
      colAttempts: "Cubaan",
      colDetail: "Keputusan / Ralat",
      colAction: "Tindakan",
      retryBtn: "Cuba Semula",
      replayBtn: "Segerak Semula",
      retryOkPrefix: "Segerak semula berjaya untuk",
      retryFailPrefix: "Cuba semula gagal:",
      empty: "Tiada rekod segerak lagi.",
      auditTitle: "Log Audit Kalis Usik (Rantaian SHA-256)",
      auditVerifyBtn: "Sahkan Integriti",
      auditVerifying: "Mengesahkan...",
      auditIntact: "RANTAIAN DISAHKAN UTUH",
      auditTampered: "PENGUSIKAN DIKESAN",
      auditEventsLabel: "peristiwa",
      auditColSeq: "#",
      auditColAction: "Peristiwa",
      auditColActor: "Pelaku",
      auditColTime: "Masa",
      auditColHash: "Hash Entri",
      auditEmpty: "Tiada peristiwa audit direkodkan lagi.",
    },
    pipelines: {
      listTitle: "Aliran Kerja",
      newTemplate: "YAML Baharu",
      galleryTitle: "Galeri Templat Aliran Kerja",
      searchPlaceholder: "Cari negara, industri, tag...",
      allIndustries: "Semua industri",
      industryFilterAria: "Tapis templat mengikut industri",
      noTemplateMatch: "Tiada templat sepadan dengan carian atau tapisan semasa.",
      clearFiltersBtn: "Kosongkan tapisan",
      catAll: "Semua",
      catGlobal: "Global",
      catApac: "APAC",
      catEu: "EU",
      catLogistics: "Logistik",
      activeBadge: "AKTIF",
      fieldsSuffix: "medan",
      rulesSuffix: "semakan",
      policySuffix: "polisi",
      loadTemplate: "Muat Templat",
      studioTitle: "Editor Peraturan Aliran (YAML)",
      testSample: "Uji Dengan Sampel",
      testing: "Menguji...",
      testFile: "Uji Fail Tempatan",
      deleteBtn: "Padam",
      saveActivate: "Simpan & Aktifkan",
      loadedBannerPrefix: "Templat dimuatkan:",
      loadedBannerSuffix: "Klik Uji Dengan Sampel untuk pratonton atau Simpan & Aktifkan.",
      yamlErrorPrefix: "Ralat Semakan YAML:",
      previewTitle: "Pratonton Ujian (Tidak Disimpan)",
      wouldAuto: "AKAN LULUS AUTO",
      wouldReview: "AKAN KE SEMAKAN",
      checksFailed: "Semakan Ditahan",
      policyTrigger: "Pencetus Polisi Semakan",
      editorLabel: "Definisi Aliran YAML (disimpan dan diaktifkan serta-merta tanpa mula semula)",
      sourcePrefix: "input:",
      destPrefix: "eksport:",
      savedToastPrefix: "Aliran kerja",
      savedToastSuffix: "disimpan dan diaktifkan.",
      testDonePrefix: "Pratonton ujian selesai",
      testDoneSuffix: "tiada data disimpan atau dieksport.",
      deletedToastPrefix: "Aliran kerja dipadam",
      deleteFailedPrefix: "Gagal memadam:",
      unsavedTitle: "Perubahan Aliran Belum Disimpan",
      unsavedDesc: "Anda mempunyai suntingan YAML belum disimpan. Menukar sekarang akan membuang perubahan anda.",
      discardBtn: "Buang & Teruskan",
      stayBtn: "Terus Menyunting",
      deleteConfirmTitle: "Padam Aliran Kerja",
      deleteConfirmDesc: "Adakah anda pasti mahu memadam aliran kerja ini? Dokumen sedia ada kekal dalam pangkalan data.",
      confirmDeleteBtn: "Padam Aliran",
      cancelBtn: "Batal",
      readOnlyAdminNotice: "Mod baca sahaja: log masuk sebagai pentadbir untuk menyunting, menguji atau memadam YAML aliran kerja.",
      filterAriaLabel: "Tapis templat mengikut wilayah atau industri",
      templateLoadErr: "Gagal memuatkan galeri templat:",
      unsavedBadge: "BELUM DISIMPAN",
      draftBtn: "Draf Dengan AI",
      draftModalTitle: "Jana Draf Aliran Kerja Dengan AI",
      draftModalDesc: "Muat naik dokumen sampel dan/atau terangkan medan serta semakan yang diperlukan. Draf disahkan oleh penyemak YAML sebelum dimuatkan ke editor dan tidak disimpan sehingga anda klik Simpan & Aktifkan.",
      draftFileLabel: "Dokumen Sampel (pilihan)",
      draftFileChoose: "Pilih Fail Sampel",
      draftFileClear: "Buang",
      draftPromptLabel: "Keperluan Aliran Kerja (pilihan jika sampel dimuat naik)",
      draftPromptPlaceholder: "cth. Ekstrak pembekal, tarikh, item baris, semak cukai 8%, dan perlu semakan pengurus melebihi RM10,000...",
      draftGenerateBtn: "Jana & Sahkan Draf",
      draftGenerating: "Menjana & menyemak...",
      draftNeedInputErr: "Sila muat naik fail sampel atau masukkan keperluan aliran kerja dahulu.",
      draftDonePrefix: "Draf siap",
      draftFailedPrefix: "Gagal menjana draf:",
    },
    evals: {
      title: "Penanda Aras Ketepatan",
      badge: "BANDINGKAN MODEL AI DENGAN SELAMAT",
      providerLabel: "Pembekal AI Untuk Diuji",
      defaultProvider: "Lalai Aliran (auto)",
      providerDemo: "Demo Terbina",
      providerGemini: "Google Gemini",
      providerAnthropic: "Anthropic Claude",
      providerOpenAI: "Serasi OpenAI / Ollama",
      modelLabel: "Nama Model (pilihan)",
      modelPlaceholder: "gemini-3.8-flash / gpt-6-luna",
      runBtn: "Jalankan Ujian Ketepatan",
      running: "Menguji...",
      colRun: "ID Ujian",
      colModel: "Pembekal / Model",
      colSamples: "Dokumen Diluluskan",
      colAccuracy: "Ketepatan Medan",
      colRulePass: "Kadar Lulus Peraturan",
      colCost: "Jumlah Kos",
      colSpeed: "Purata Masa",
      colDetails: "Butiran",
      detailsBtn: "Lihat",
      hideDetailsBtn: "Sembunyi",
      mismatchLabel: "Perbezaan medan",
      docErrorLabel: "Ralat dokumen",
      noMismatches: "Semua medan sepadan dengan nilai yang diluluskan.",
      testFailedPrefix: "Ujian ketepatan gagal:",
      testCompletePrefix: "Ujian ketepatan selesai:",
      loadErrPrefix: "Gagal memuatkan rekod ujian:",
      empty: "Tiada rekod ujian lagi. Luluskan sekurang-kurangnya satu dokumen dahulu, kemudian klik Jalankan Ujian Ketepatan.",
      insightsTitle: "Kesilapan Medan Berulang",
      insightsBadge: "CORAK MERENTAS PEMBEKAL",
      insightsRecurringTag: "Sistemik",
      insightsFixesUnit: "pembetulan",
      insightsVendorsUnit: "pembekal",
      optimizeBtn: "Cadang Baiki Panduan",
      optimizing: "Menganalisis kesilapan...",
      optimizeAdminHint: "Kebenaran pentadbir diperlukan untuk menjana dan menyimpan panduan aliran kerja.",
      optimizeFailedPrefix: "Cadangan panduan gagal:",
      optimizeOptimalToast: "Panduan pengekstrakan sudah optimum untuk keputusan semasa.",
      proposalTitle: "Cadangan Panduan Pengekstrakan",
      proposalReviewBadge: "SEMAK SEBELUM SIMPAN",
      proposalTargetsLabel: "Medan disasarkan:",
      proposalBeforeLabel: "Panduan semasa",
      proposalAfterLabel: "Panduan dicadangkan",
      proposalEmpty: "(tiada ditetapkan)",
      proposalApplyBtn: "Guna & Simpan Panduan",
      proposalApplying: "Menyimpan...",
      proposalDismissBtn: "Tutup",
      proposalAppliedToast: "Panduan disimpan. Klik Jalankan Ujian Ketepatan untuk sahkan peningkatan.",
      proposalApplyFailedPrefix: "Gagal menyimpan panduan:",
    },
    settings: {
      title: "Model AI, Amaran & Tadbir Urus Data",
      encryptedBadge: "Disulitkan AES-256-GCM",
      monthSpend: "Kos AI Bulan Ini:",
      uncapped: "(tanpa had)",
      deleteExpired: "Padam Fail Tamat Tempoh",
      testAI: "Uji Sambungan AI",
      defaultModelLabel: "Pembekal Model AI Lalai",
      optAuto: "Auto (guna kunci API tersimpan, atau Demo terbina)",
      optDemo: "Demo Terbina (tiada kunci API diperlukan)",
      optGemini: "Google Gemini (bacaan PDF & imej asli)",
      optAnthropic: "Anthropic Claude (bacaan PDF & imej asli)",
      optOpenAI: "Serasi OpenAI (OpenAI / OpenRouter / Ollama)",
      modelOverrideLabel: "ID Model Utama (bebas masukkan mana-mana model)",
      fallbackModelLabel: "Model Sandaran / Eskalasi (pilihan; \"none\" = satu pusingan sahaja)",
      fallbackModelPlaceholder: "Kosong = cuba semula model sama, atau \"none\" untuk matikan",
      disableFallbackBtn: "Matikan (none)",
      reasoningEffortLabel: "Tahap Penaakulan / Effort (pilihan)",
      fallbackEffortLabel: "Tahap Penaakulan Sandaran (pilihan)",
      effortAuto: "Auto (lalai pembekal / model)",
      effortSameAsPrimary: "Sama seperti Utama / Auto",
      effortNone: "Matikan (none)",
      effortMinimal: "Minimum (minimal)",
      effortLow: "Rendah (low)",
      effortMedium: "Sederhana (medium)",
      effortHigh: "Tinggi (high)",
      effortXHigh: "Sangat Tinggi (xhigh)",
      spendCapLabel: "Had Kos AI Bulanan ($USD, 0 = tanpa had)",
      geminiKeyLabel: "Kunci API Google Gemini",
      anthropicKeyLabel: "Kunci API Anthropic",
      openaiKeyLabel: "Kunci API Serasi OpenAI",
      openaiBaseLabel: "URL Endpoint Tersuai (OpenRouter / Ollama)",
      keySetBadge: "Disimpan",
      keyPlaceholder: "Kekalkan kunci sedia ada",
      alertUrlLabel: "URL Webhook Amaran (Slack / MS Teams / JSON)",
      sendTestAlert: "Hantar Amaran Ujian",
      publicUrlLabel: "URL Awam Workbench (untuk pautan amaran)",
      privacyHint: "Tetapkan TAPIS_MASTER_KEY untuk penyulitan AES-256-GCM. Gunakan compliance.local_only dalam YAML untuk sekat penghantaran awan.",
      saveBtn: "Simpan Tetapan",
      integrationsTitle: "Endpoint Input Automatik & Rujukan CLI",
      autoDetectEndpoint: "Kesan Jenis Auto + Pisah Halaman PDF (?split=true)",
      messagingEndpoints: "Webhook Mesej & E-mel (Telegram / WhatsApp / Email)",
      csvExportEndpoint: "Eksport CSV Perakaunan (AutoCount / SQL Accounting / Xero)",
      cliReference: "Muat Naik Folder Berkelompok & Ujian Templat CLI",
      purgeConfirmTitle: "Padam Fail Asal Tamat Tempoh",
      purgeConfirmDesc: "Tindakan ini memadam fail PDF/imej asal yang melepasi had retention_days secara kekal. Rekod pangkalan data kekal selamat.",
      confirmPurgeBtn: "Padam Fail Tamat Tempoh",
      cancelBtn: "Batal",
      invalidCapErr: "Had kos bulanan mestilah nombor sah lebih besar atau sama dengan 0.",
      invalidUrlErr: "URL mesti bermula dengan http:// atau https://.",
      unsavedTestWarning: "Anda mempunyai kunci API atau URL belum disimpan. Klik Simpan Tetapan dahulu sebelum menguji sambungan.",
      accessDeniedNotice: "Akses pentadbir diperlukan untuk melihat atau mengubah tetapan kunci AI dan amaran.",
      savedToast: "Tetapan model AI, had kos dan amaran telah disimpan.",
      saveFailedPrefix: "Gagal menyimpan:",
      connectedPrefix: "DISAMBUNG:",
      failedPrefix: "GAGAL:",
      alertSentToast: "Amaran ujian telah dihantar ke URL webhook anda.",
      alertFailedPrefix: "Ujian amaran gagal:",
      purgedPrefix: "Pembersihan selesai:",
      purgedSuffix: "fail asal tamat tempoh dipadam.",
      purgeFailedPrefix: "Pembersihan gagal:",
      fetchModelsBtn: "Muat Model Langsung",
      fetchingModels: "Memuatkan model...",
      modelsLoadedPrefix: "Berjaya memuat",
      modelsLoadedSuffix: "model langsung daripada pembekal.",
      modelsFailedPrefix: "Gagal memuat model:",
      recommendedModelsLabel: "Cadangan pantas (pilihan, anda bebas menaip sebarang ID model):",
      liveModelsLabel: "Model langsung daripada API (klik untuk guna):",
      localPrivateBadge: "Tempatan / Luar Talian",
      nativePdfBadge: "PDF Asli",
      catCloud: "Pembekal Awan",
      catGateway: "Gerbang & API Tersuai",
      catLocal: "Tempatan & Hos Sendiri ($0)",
      catBuiltin: "Terbina Dalam",
    },
    auth: {
      connecting: "Menyambung ke workbench Tapis...",
      title: "Kunci Akses Tapis",
      subtitle: "Log masuk ruang kerja dilindungi",
      usernameLabel: "Nama Pengguna",
      passwordLabel: "Kata Laluan / Token Akses",
      tokenLabel: "Token Akses",
      unlockBtn: "Buka Kunci Workbench",
      verifying: "Mengesahkan...",
    },
    loading: {
      extractSample: "Membaca dokumen sampel dan menjalankan semakan...",
      autoDetectUpload: "Mengesan jenis dokumen dan membaca medan...",
      uploadInto: "Membaca medan dokumen dan menjalankan semakan...",
      nextTip: "Tip seterusnya",
      tips: [
        "Tekan X untuk menyerlahkan lokasi setiap medan pada dokumen asal.",
        "Tekan Cmd/Ctrl + Enter untuk meluluskan dan menyegerak dokumen dengan segera.",
        "Tekan J dan K untuk bergerak ke bawah dan ke atas dalam baris semakan.",
        "Gunakan Uji Dengan Sampel di halaman Templat untuk pratonton tanpa menyimpan.",
        "Aktifkan Kesan Jenis Auto untuk mengasingkan dokumen bercampur secara automatik.",
      ],
    },
    recovery: {
      title: "Pemulihan Paparan",
      desc: "Tapis mengalami ralat paparan yang tidak dijangka. Dokumen dan aliran kerja anda kekal selamat.",
      reloadBtn: "Muat Semula Workbench",
    },
    a11y: {
      skipLink: "Langkau ke ruang kerja utama",
      primaryNav: "Utama",
      languageGroup: "Bahasa",
      pipelineSelect: "Aliran kerja aktif",
      uploadFiles: "Muat naik fail dokumen",
      workflowSummary: "Ringkasan aliran kerja",
      documentQueue: "Baris dokumen",
      searchDocuments: "Cari dokumen",
      toggleSort: "Tukar susunan baris",
      filterStatus: "Tapis baris mengikut status",
      documentInspector: "Panel semakan dokumen",
      zoomOut: "Zum keluar",
      zoomIn: "Zum masuk",
      rotate90: "Putar 90 darjah",
      docPreviewPrefix: "Pratonton dokumen",
      tableDelCol: "Padam",
      editableTablePrefix: "Jadual boleh sunting",
      removeRowPrefix: "Padam baris",
      showSecret: "Papar rahsia",
      hideSecret: "Sembunyi rahsia",
      pdfRenderFailed: "Tidak dapat memaparkan PDF",
      liveConnectedTitle: "Kemas kini langsung disambungkan",
      localModeTitle: "Studio tempatan",
      rejectReasonLabel: "Sebab penolakan",
      exceptionReasonLabel: "Sebab pengecualian",
      clearSearchBtn: "Kosongkan carian",
      noSearchMatch: "Tiada dokumen sepadan dengan carian anda.",
      copyBtn: "Salin",
      copiedToast: "Disalin ke papan klip.",
      invalidCreds: "Nama pengguna atau token tidak sah.",
      defaultRejectReason: "Ditolak oleh penyemak",
    },
    shortcuts: {
      btnLabel: "Pintasan papan kekunci (?)",
      modalTitle: "Pintasan Papan Kekunci",
      modalDesc: "Semak dan luluskan dokumen dengan pantas menggunakan papan kekunci.",
      closeBtn: "Tutup",
      nextPrevDoc: "Dokumen seterusnya / sebelumnya dalam baris",
      toggleHighlights: "Togol serlahan medan pada dokumen",
      approveSync: "Lulus dan segerak dokumen semasa",
      focusFields: "Bergerak antara medan diekstrak",
      zoomCanvas: "Zum pratonton dokumen dengan lancar",
      closeDialog: "Tutup dialog terbuka",
    },
  },
};
