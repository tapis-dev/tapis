export interface BoundingBox {
  page: number;
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface ValidationError {
  rule: string;
  field: string;
  message: string;
}

export interface DocumentRecord {
  id: string;
  pipeline_name: string;
  filename: string;
  content_type: string;
  status: string;
  vendor_key: string;
  idempotency_key: string;
  final_data: Record<string, unknown>;
  reject_reason?: string;
  created_at: string;
  updated_at: string;
}

export interface ExtractionRecord {
  id: string;
  attempt: number;
  model: string;
  data: Record<string, unknown>;
  confidences: Record<string, number>;
  bounding_boxes?: Record<string, BoundingBox>;
  validation_errors: ValidationError[];
  min_confidence: number;
  token_cost_usd: number;
  latency_ms: number;
}

export interface FieldSpec {
  type: string;
  required?: boolean;
  default?: unknown;
  description?: string;
  enum?: string[];
  normalize?: string[];
  items?: Record<string, FieldSpec>;
}

export interface TemplateSummary {
  id: string;
  category: string;
  region?: string;
  industry?: string;
  tags?: string[];
  languages?: string[];
  author?: string;
  source?: string;
  pipeline: string;
  title: string;
  description: string;
  field_count: number;
  rule_count: number;
  trigger_count: number;
  array_fields?: string[];
  raw_yaml: string;
}

export interface ConditionSpec {
  field: string;
  equals?: string;
  not_equals?: string;
  in?: string[];
  gt?: number;
  gte?: number;
  lt?: number;
  lte?: number;
}

export interface ValidatorRule {
  name: string;
  type: string;
  when?: ConditionSpec;
  field?: string;
  array_field?: string;
  item_field?: string;
  left_fields?: string[];
  subtract_fields?: string[];
  target_field?: string;
  tolerance?: number;
  message?: string;
}

export interface PipelineConfig {
  pipeline: string;
  version: number;
  description?: string;
  raw_yaml?: string;
  source?: { type?: string; path?: string };
  sink?: { type?: string; path?: string; table?: string; url?: string };
  schema: Record<string, FieldSpec>;
  validators?: ValidatorRule[];
}

export interface ProviderModelSpec {
  id: string;
  label: string;
  tier: string;
  input_per_1m_usd: number;
  output_per_1m_usd: number;
  context_window?: number;
  native_pdf: boolean;
  vision: boolean;
  notes?: string;
}

export interface ProviderCatalogItem {
  id: string;
  name: string;
  protocol: string;
  category: string; // cloud | gateway | local | builtin
  default_base_url?: string;
  default_model: string;
  fallback_model?: string;
  env_key?: string;
  requires_api_key: boolean;
  local_only_safe: boolean;
  native_pdf: boolean;
  docs_url?: string;
  description: string;
  models: ProviderModelSpec[];
}

export interface LiveModelItem {
  id: string;
  display_name?: string;
}

export interface RuntimeSettingsView {
  default_provider: string;
  api_base: string;
  api_model: string;
  fallback_model?: string;
  reasoning_effort?: string;
  fallback_reasoning_effort?: string;
  monthly_cap_usd: number;
  monthly_spend_usd: number;
  alert_webhook_url?: string;
  public_base_url?: string;
  keys_encrypted_at_rest?: boolean;
  has_api_key: boolean;
  has_gemini_key: boolean;
  has_anthropic_key: boolean;
  detected_env_providers?: string[];
}

export interface DryRunResult {
  pipeline: string;
  model: string;
  filename: string;
  extracted_data: Record<string, unknown>;
  normalized_data: Record<string, unknown>;
  qr_codes?: string[];
  confidences: Record<string, number>;
  min_confidence: number;
  validation_errors: ValidationError[];
  review_triggers: ValidationError[];
  would_auto_approve: boolean;
  latency_ms: number;
}

export interface DraftPipelineResult {
  pipeline: string;
  yaml: string;
  summary: string;
  model: string;
  attempts: number;
  token_cost_usd: number;
  latency_ms: number;
  warnings?: string[];
}

export interface EvalRunRecord {
  id: string;
  pipeline_name: string;
  provider: string;
  model: string;
  sample_count: number;
  field_accuracy: number;
  validator_pass: number;
  total_cost_usd: number;
  avg_latency_ms: number;
  results: Array<{
    document_id: string;
    filename: string;
    field_accuracy?: number;
    validator_pass?: boolean;
    cost_usd?: number;
    latency_ms?: number;
    error?: string;
    mismatches?: Array<{ field: string; expected: unknown; got: unknown }>;
  }>;
  created_at: string;
}

export interface FieldErrorInsight {
  field: string;
  correction_count: number;
  distinct_vendors: number;
  recurring: boolean;
  sample_notes?: string[];
  suggested_action: string;
}

export interface OptimizeInstructionsResult {
  pipeline: string;
  already_optimal: boolean;
  current_instructions: string;
  proposed_instructions: string;
  proposed_yaml?: string;
  rationale: string;
  targeted_fields: string[];
  eval_run_id?: string;
  eval_accuracy_before?: number;
  insights?: FieldErrorInsight[];
  model?: string;
  token_cost_usd?: number;
  latency_ms: number;
}

export interface DocumentDetail {
  document: DocumentRecord;
  extraction?: ExtractionRecord;
  pipeline?: PipelineConfig;
  deduplicated?: boolean;
  learned_fields?: string[];
}

export interface Metrics {
  total_documents: number;
  needs_review: number;
  auto_approved: number;
  human_approved: number;
  delivered: number;
  rejected: number;
  delivery_failed: number;
  quarantined?: number;
  self_corrected?: number;
  stp_rate: number;
  total_corrections: number;
  total_cost_usd: number;
}

export interface AuditEvent {
  seq: number;
  id: string;
  pipeline_name: string;
  document_id?: string;
  action: string;
  actor: string;
  actor_type: string;
  details?: Record<string, unknown>;
  prev_hash: string;
  entry_hash: string;
  created_at: string;
}

export interface AuditChainReport {
  valid: boolean;
  total_events: number;
  head_hash: string;
  first_tampered_seq?: number;
  first_tampered_id?: string;
  failure_reason?: string;
}

export interface CorrectionRecord {
  id: string;
  pipeline_name: string;
  vendor_key: string;
  document_id: string;
  before_data: Record<string, unknown>;
  after_data: Record<string, unknown>;
  diff_fields: string[];
  note?: string;
  reviewer: string;
  created_at: string;
}

export interface DeliveryRecord {
  id: string;
  document_id: string;
  idempotency_key: string;
  sink_type: string;
  status: string;
  attempts: number;
  status_code: number;
  detail?: string;
  last_error?: string;
  created_at: string;
  updated_at: string;
}

export interface LineItem {
  description: string;
  qty: number;
  unit_price: number;
  amount: number;
}
