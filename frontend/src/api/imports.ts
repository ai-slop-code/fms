import { api } from './http'

export interface ImportDetector {
  status: 'matched' | 'ambiguous' | 'unsupported' | 'invalid'
  format_key?: string
  bank_code?: string
  product_kind?: string
  confidence: 'high' | 'medium' | 'low' | 'none'
  reasons: string[]
}

export interface ImportRun {
  uuid: string
  product_uuid: string
  file_name: string
  file_ext?: string
  mime_type?: string
  file_sha256: string
  detected_format_key?: string
  detected_bank_code?: string
  detected_product_kind?: string
  detector_status: ImportDetector['status']
  confidence: ImportDetector['confidence']
  status: 'preview' | 'partial' | 'committed' | 'failed' | 'discarded'
  total_rows: number
  resolved_rows: number
  pending_rows: number
  import_rows: number
  duplicate_rows: number
  rejected_rows: number
  warning_count: number
  warnings: string[]
  file_purge_at: string
  file_purged_at?: string | null
  history_purge_at: string
  uploaded_at: string
  committed_at?: string | null
  updated_at: string
}

export interface ImportRow {
  row_index: number
  booked_at?: string | null
  value_date?: string | null
  direction?: 'in' | 'out' | null
  amount_cents?: number | null
  currency?: string | null
  status?: 'posted' | 'pending' | 'reverted' | null
  counterparty?: string | null
  counterparty_iban?: string | null
  description?: string | null
  fee_cents?: number | null
  balance_cents?: number | null
  bank_category?: string | null
  bank_tx_type?: string | null
  external_ref?: string | null
  source_fingerprint?: string | null
  dedup_hash?: string | null
  dedup_strength: 'strong' | 'none'
  decision: 'import' | 'duplicate' | 'reject'
  decision_reason?: string | null
  parse_warnings: string[] | null
  edited_fields?: Record<string, unknown>
  edited_at?: string | null
  validated_at?: string | null
  transaction_uuid?: string | null
}

export interface ImportPreview {
  run: ImportRun
  detector: ImportDetector
  summary: {
    total_rows: number
    import_rows: number
    duplicate_rows: number
    rejected_rows: number
    warning_count: number
  }
  rows: ImportRow[]
}

export interface ImportRunPage {
  run: ImportRun
  rows: ImportRow[]
  page: number
  page_size: number
}

export interface ImportHistoryResponse {
  runs: ImportRun[]
}

export interface ImportRowPatch {
  booked_at?: string | null
  direction?: 'in' | 'out' | null
  amount_cents?: number | null
  counterparty?: string | null
  description?: string | null
  bank_tx_type?: string | null
}

export function previewTransactionImport(formData: FormData): Promise<ImportPreview> {
  return api<ImportPreview>('/imports/transactions', { method: 'POST', body: formData })
}

export function getTransactionImport(
  runUuid: string,
  page = 1,
  pageSize = 100,
): Promise<ImportRunPage> {
  const params = new URLSearchParams({ page: String(page), page_size: String(pageSize) })
  return api<ImportRunPage>(
    `/imports/transactions/${encodeURIComponent(runUuid)}?${params.toString()}`,
  )
}

export function commitTransactionImport(runUuid: string): Promise<{ run: ImportRun }> {
  return api<{ run: ImportRun }>(`/imports/transactions/${encodeURIComponent(runUuid)}/commit`, {
    method: 'POST',
    body: JSON.stringify({}),
  })
}

export function patchTransactionImportRow(
  runUuid: string,
  rowIndex: number,
  patch: ImportRowPatch,
): Promise<ImportRunPage> {
  return api<ImportRunPage>(
    `/imports/transactions/${encodeURIComponent(runUuid)}/rows/${rowIndex}`,
    {
      method: 'PATCH',
      body: JSON.stringify(patch),
    },
  )
}

export function resetTransactionImportRow(
  runUuid: string,
  rowIndex: number,
): Promise<ImportRunPage> {
  return api<ImportRunPage>(
    `/imports/transactions/${encodeURIComponent(runUuid)}/rows/${rowIndex}/reset`,
    {
      method: 'POST',
      body: JSON.stringify({}),
    },
  )
}

export function discardTransactionImport(runUuid: string): Promise<void> {
  return api<void>(`/imports/transactions/${encodeURIComponent(runUuid)}/discard`, {
    method: 'POST',
    body: JSON.stringify({}),
  })
}

export async function listTransactionImports(productUuid?: string): Promise<ImportRun[]> {
  const params = new URLSearchParams()
  if (productUuid) {
    params.set('product_uuid', productUuid)
  }
  const resp = await api<ImportHistoryResponse>(
    `/imports/transactions/history${params.size > 0 ? `?${params.toString()}` : ''}`,
  )
  return resp.runs
}
