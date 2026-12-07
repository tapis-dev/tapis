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
  description?: string;
}

export interface PipelineConfig {
  pipeline: string;
  version: number;
  description?: string;
  source?: { type?: string; path?: string };
  sink?: { type?: string; path?: string; table?: string; url?: string };
  schema: Record<string, FieldSpec>;
}

export interface DocumentDetail {
  document: DocumentRecord;
  extraction?: ExtractionRecord;
  pipeline?: PipelineConfig;
  deduplicated?: boolean;
}

export interface Metrics {
  total_documents: number;
  needs_review: number;
  auto_approved: number;
  human_approved: number;
  delivered: number;
  rejected: number;
  delivery_failed: number;
  stp_rate: number;
  total_corrections: number;
  total_cost_usd: number;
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
