<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { ProductRow } from '@/db/db'
import {
  commitTransactionImport,
  discardTransactionImport,
  getTransactionImport,
  listTransactionImports,
  patchTransactionImportRow,
  previewTransactionImport,
  resetTransactionImportRow,
  type ImportPreview,
  type ImportRow,
  type ImportRun,
  type ImportRunPage,
} from '@/api/imports'
import { runOnce } from '@/sync/engine'
import { useToast } from '@/composables/useToast'
import UiBadge from '@/components/ui/UiBadge.vue'
import UiButton from '@/components/ui/UiButton.vue'
import UiCard from '@/components/ui/UiCard.vue'
import UiInput from '@/components/ui/UiInput.vue'
import UiModal from '@/components/ui/UiModal.vue'
import UiMoney from '@/components/ui/UiMoney.vue'
import UiSelect from '@/components/ui/UiSelect.vue'
import UiTable from '@/components/ui/UiTable.vue'

const props = defineProps<{ product: ProductRow }>()
const open = defineModel<boolean>('open', { default: false })

const toast = useToast()
const selectedFile = ref<File | null>(null)
const preview = ref<ImportPreview | null>(null)
const rows = ref<ImportRow[]>([])
const history = ref<ImportRun[]>([])
const loading = ref(false)
const committing = ref(false)
const discarding = ref(false)
const saving = ref(false)
const error = ref('')
const filter = ref<'needs_review' | 'all' | 'ready' | 'duplicates' | 'edited'>('all')
const editingIndex = ref<number | null>(null)
const editDate = ref('')
const editDirection = ref<'in' | 'out'>('out')
const editAmount = ref('0')
const editCounterparty = ref('')
const editDescription = ref('')
const editBankTxType = ref('')

const filterOptions = [
  { label: 'Needs review', value: 'needs_review' },
  { label: 'All', value: 'all' },
  { label: 'Ready', value: 'ready' },
  { label: 'Duplicates', value: 'duplicates' },
  { label: 'Edited', value: 'edited' },
]

const directionOptions = [
  { label: 'In', value: 'in' },
  { label: 'Out', value: 'out' },
]

const canCommit = computed(
  () =>
    preview.value?.detector.status === 'matched' &&
    preview.value?.run.confidence === 'high' &&
    (preview.value?.run.import_rows ?? 0) > 0,
)

const summaryCounts = computed(() => ({
  ready: rows.value.filter(
    (row) => !row.transaction_uuid && row.decision === 'import' && parseWarnings(row).length === 0,
  ).length,
  needsReview: rows.value.filter((row) => needsReview(row)).length,
  duplicates: rows.value.filter((row) => row.decision === 'duplicate').length,
  alreadyImported: rows.value.filter((row) => Boolean(row.transaction_uuid)).length,
}))

const filteredRows = computed(() => {
  switch (filter.value) {
    case 'needs_review':
      return rows.value.filter((row) => needsReview(row))
    case 'ready':
      return rows.value.filter(
        (row) =>
          !row.transaction_uuid && row.decision === 'import' && parseWarnings(row).length === 0,
      )
    case 'duplicates':
      return rows.value.filter((row) => row.decision === 'duplicate')
    case 'edited':
      return rows.value.filter((row) => Boolean(row.edited_at))
    default:
      return rows.value
  }
})

const editingRow = computed(
  () => rows.value.find((row) => row.row_index === editingIndex.value) ?? null,
)

watch(open, async (value) => {
  if (!value) {
    selectedFile.value = null
    preview.value = null
    rows.value = []
    error.value = ''
    filter.value = 'all'
    stopEdit()
    return
  }
  await loadHistory()
})

watch(
  rows,
  (currentRows) => {
    if (currentRows.some((row) => needsReview(row))) {
      filter.value = 'needs_review'
      return
    }
    if (filter.value === 'needs_review') {
      filter.value = 'all'
    }
  },
  { immediate: true },
)

async function loadHistory(): Promise<void> {
  history.value = await listTransactionImports(props.product.uuid)
}

function onFileChange(event: Event): void {
  const input = event.target as HTMLInputElement
  selectedFile.value = input.files?.[0] ?? null
}

async function onPreview(): Promise<void> {
  if (!selectedFile.value) {
    error.value = 'Choose a file to import.'
    return
  }
  loading.value = true
  error.value = ''
  try {
    const formData = new FormData()
    formData.append('product_uuid', props.product.uuid)
    formData.append('file', selectedFile.value)
    const result = await previewTransactionImport(formData)
    preview.value = result
    rows.value = result.rows
    stopEdit()
    await loadHistory()
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'Failed to preview the import.'
  } finally {
    loading.value = false
  }
}

function applyRunPage(page: ImportRunPage): void {
  preview.value = {
    run: page.run,
    detector: {
      status: page.run.detector_status,
      format_key: page.run.detected_format_key,
      bank_code: page.run.detected_bank_code,
      product_kind: page.run.detected_product_kind,
      confidence: page.run.confidence,
      reasons: page.run.warnings,
    },
    summary: {
      total_rows: page.run.total_rows,
      import_rows: page.run.import_rows,
      duplicate_rows: page.run.duplicate_rows,
      rejected_rows: page.run.rejected_rows,
      warning_count: page.run.warning_count,
    },
    rows: page.rows,
  }
  rows.value = page.rows
  stopEdit()
}

async function openRun(run: ImportRun): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    const page = await getTransactionImport(run.uuid, 1, 100000)
    applyRunPage(page)
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'Failed to load import run.'
  } finally {
    loading.value = false
  }
}

async function onCommit(): Promise<void> {
  if (!preview.value || !canCommit.value) return
  committing.value = true
  error.value = ''
  try {
    const result = await commitTransactionImport(preview.value.run.uuid)
    await runOnce()
    await openRun(result.run)
    if (result.run.status === 'committed') {
      toast.success('Transactions imported.')
      open.value = false
    } else {
      toast.info('Import committed partially. Unresolved rows remain in this run.')
    }
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'Failed to commit the import.'
  } finally {
    committing.value = false
  }
}

async function onDiscard(): Promise<void> {
  if (!preview.value) {
    open.value = false
    return
  }
  discarding.value = true
  error.value = ''
  try {
    await discardTransactionImport(preview.value.run.uuid)
    toast.info('Import preview discarded.')
    preview.value = null
    rows.value = []
    selectedFile.value = null
    stopEdit()
    await loadHistory()
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'Failed to discard the import preview.'
  } finally {
    discarding.value = false
  }
}

function amount(row: ImportRow): number {
  const cents = row.amount_cents ?? 0
  return row.direction === 'in' ? cents : -cents
}

function reason(row: ImportRow): string {
  if (row.decision_reason) return row.decision_reason
  const warnings = parseWarnings(row)
  if (warnings.length > 0) return warnings.join(', ')
  return '—'
}

function parseWarnings(row: ImportRow): string[] {
  return row.parse_warnings ?? []
}

function needsReview(row: ImportRow): boolean {
  return row.decision === 'reject' || parseWarnings(row).length > 0
}

function statusLabel(row: ImportRow): string {
  if (row.transaction_uuid) return 'already imported'
  if (row.decision === 'reject') return 'needs review'
  if (row.decision === 'duplicate') return 'duplicate'
  if (parseWarnings(row).length > 0) return 'warning'
  return 'ready'
}

function statusVariant(row: ImportRow): 'success' | 'warning' | 'danger' | 'neutral' {
  if (row.transaction_uuid) return 'neutral'
  if (row.decision === 'reject') return 'danger'
  if (row.decision === 'duplicate' || parseWarnings(row).length > 0) return 'warning'
  return 'success'
}

function startEdit(row: ImportRow): void {
  editingIndex.value = row.row_index
  editDate.value = row.booked_at?.slice(0, 10) ?? ''
  editDirection.value = row.direction ?? 'out'
  editAmount.value = String((row.amount_cents ?? 0) / 100)
  editCounterparty.value = row.counterparty ?? ''
  editDescription.value = row.description ?? ''
  editBankTxType.value = row.bank_tx_type ?? ''
}

function stopEdit(): void {
  editingIndex.value = null
  editDate.value = ''
  editDirection.value = 'out'
  editAmount.value = '0'
  editCounterparty.value = ''
  editDescription.value = ''
  editBankTxType.value = ''
}

function inputToCents(value: string): number {
  return Math.round(Number(String(value).replace(',', '.')) * 100)
}

async function saveCurrentRow(): Promise<void> {
  if (!preview.value || !editingRow.value) return
  saving.value = true
  error.value = ''
  try {
    const page = await patchTransactionImportRow(
      preview.value.run.uuid,
      editingRow.value.row_index,
      {
        booked_at: editDate.value,
        direction: editDirection.value,
        amount_cents: inputToCents(editAmount.value),
        counterparty: editCounterparty.value,
        description: editDescription.value,
        bank_tx_type: editBankTxType.value,
      },
    )
    applyRunPage(page)
    await loadHistory()
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'Failed to save row changes.'
  } finally {
    saving.value = false
  }
}

async function resetRow(row: ImportRow): Promise<void> {
  if (!preview.value) return
  saving.value = true
  error.value = ''
  try {
    const page = await resetTransactionImportRow(preview.value.run.uuid, row.row_index)
    applyRunPage(page)
    await loadHistory()
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'Failed to reset row.'
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <UiModal v-model:open="open" title="Import transactions" wide>
    <div class="import-modal">
      <UiCard title="Upload">
        <div class="import-modal__upload">
          <input type="file" @change="onFileChange" />
          <UiButton variant="primary" :loading="loading" @click="onPreview"
            >Preview import</UiButton
          >
        </div>
        <p v-if="error" class="import-modal__error">{{ error }}</p>
      </UiCard>

      <UiCard v-if="preview" title="Preview">
        <div class="import-modal__meta">
          <div>
            <span class="import-modal__label">Detected format</span>
            <strong>{{ preview.detector.format_key ?? 'Unknown' }}</strong>
          </div>
          <div>
            <span class="import-modal__label">Confidence</span>
            <UiBadge :variant="canCommit ? 'success' : 'warning'">{{
              preview.run.confidence
            }}</UiBadge>
          </div>
          <div>
            <span class="import-modal__label">Bank / kind</span>
            <strong
              >{{ preview.detector.bank_code ?? '—' }} ·
              {{ preview.detector.product_kind ?? '—' }}</strong
            >
          </div>
        </div>

        <div class="import-modal__summary">
          <div>
            <span class="import-modal__label">Ready</span>
            <strong>{{ summaryCounts.ready }}</strong>
          </div>
          <div>
            <span class="import-modal__label">Needs review</span>
            <strong>{{ summaryCounts.needsReview }}</strong>
          </div>
          <div>
            <span class="import-modal__label">Duplicates</span>
            <strong>{{ summaryCounts.duplicates }}</strong>
          </div>
          <div>
            <span class="import-modal__label">Already imported</span>
            <strong>{{ summaryCounts.alreadyImported }}</strong>
          </div>
        </div>

        <div class="import-modal__toolbar">
          <UiSelect v-model="filter" label="Filter rows" :options="filterOptions" />
          <UiBadge :variant="preview.run.status === 'partial' ? 'warning' : 'neutral'">
            {{ preview.run.status }}
          </UiBadge>
        </div>

        <ul v-if="preview.run.warnings.length > 0" class="import-modal__warnings">
          <li v-for="warning in preview.run.warnings" :key="warning">{{ warning }}</li>
        </ul>

        <div class="import-modal__table-wrap">
          <UiTable
            :columns="[
              'Status',
              'Date',
              'Details',
              'Amount',
              'Currency',
              'Bank data',
              'Reason',
              'Actions',
            ]"
          >
            <tr v-for="row in filteredRows" :key="row.row_index">
              <td>
                <div class="import-modal__status-cell">
                  <UiBadge :variant="statusVariant(row)">{{ statusLabel(row) }}</UiBadge>
                  <UiBadge v-if="row.edited_at" variant="neutral">edited</UiBadge>
                </div>
              </td>
              <td>{{ row.booked_at?.slice(0, 10) ?? '—' }}</td>
              <td>
                <div class="import-modal__details">
                  <span>{{ row.counterparty ?? row.description ?? '—' }}</span>
                  <span
                    v-if="row.description && row.counterparty !== row.description"
                    class="import-modal__muted"
                  >
                    {{ row.description }}
                  </span>
                </div>
              </td>
              <td>
                <UiMoney
                  :amount-cents="amount(row)"
                  :currency="row.currency ?? props.product.currency"
                  signed
                  colored
                />
              </td>
              <td>{{ row.currency ?? '—' }}</td>
              <td>{{ row.bank_tx_type ?? row.bank_category ?? '—' }}</td>
              <td>
                <div class="import-modal__reason">
                  <span>{{ reason(row) }}</span>
                  <span v-if="parseWarnings(row).length > 0" class="import-modal__muted">
                    {{ parseWarnings(row).join(', ') }}
                  </span>
                </div>
              </td>
              <td>
                <div class="import-modal__actions-col">
                  <UiButton v-if="!row.transaction_uuid" variant="ghost" @click="startEdit(row)">
                    Edit
                  </UiButton>
                  <UiButton
                    v-if="row.edited_at && !row.transaction_uuid"
                    variant="ghost"
                    @click="resetRow(row)"
                  >
                    Reset
                  </UiButton>
                </div>
              </td>
            </tr>
          </UiTable>
        </div>

        <div v-if="editingRow" class="import-modal__editor">
          <h3 class="import-modal__editor-title">Edit staged row</h3>
          <div class="import-modal__editor-grid">
            <UiInput v-model="editDate" label="Booked date" type="date" />
            <UiSelect v-model="editDirection" label="Direction" :options="directionOptions" />
            <UiInput v-model="editAmount" label="Amount" type="number" />
            <UiInput v-model="editCounterparty" label="Counterparty" />
            <UiInput v-model="editDescription" label="Description" />
            <UiInput v-model="editBankTxType" label="Bank transaction type" />
          </div>
          <div class="import-modal__editor-actions">
            <UiButton variant="ghost" @click="stopEdit">Cancel</UiButton>
            <UiButton variant="primary" :loading="saving" @click="saveCurrentRow">
              Save row
            </UiButton>
          </div>
        </div>
      </UiCard>

      <UiCard title="Recent history">
        <div v-if="history.length === 0" class="import-modal__muted">
          No transaction imports yet.
        </div>
        <div v-else class="import-modal__history">
          <button
            v-for="run in history.slice(0, 8)"
            :key="run.uuid"
            class="import-modal__history-row"
            @click="openRun(run)"
          >
            <div>
              <strong>{{ run.file_name }}</strong>
              <div class="import-modal__muted">
                {{ run.uploaded_at.slice(0, 10) }} · {{ run.pending_rows }} pending
              </div>
            </div>
            <UiBadge
              :variant="
                run.status === 'committed'
                  ? 'success'
                  : run.status === 'preview' || run.status === 'partial'
                    ? 'warning'
                    : 'neutral'
              "
            >
              {{ run.status }}
            </UiBadge>
          </button>
        </div>
      </UiCard>
    </div>

    <template #footer>
      <UiButton variant="ghost" :loading="discarding" @click="onDiscard">
        {{ preview ? 'Discard preview' : 'Close' }}
      </UiButton>
      <UiButton
        variant="primary"
        :loading="committing"
        :disabled="!preview || !canCommit"
        @click="onCommit"
      >
        Commit import
      </UiButton>
    </template>
  </UiModal>
</template>

<style scoped>
.import-modal {
  display: flex;
  flex-direction: column;
  gap: var(--space-4);
}

.import-modal__upload {
  display: flex;
  gap: var(--space-3);
  align-items: center;
  flex-wrap: wrap;
}

.import-modal__error {
  margin: var(--space-2) 0 0;
  color: var(--color-danger);
}

.import-modal__meta,
.import-modal__summary {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(160px, 1fr));
  gap: var(--space-3);
  margin-bottom: var(--space-3);
}

.import-modal__label {
  display: block;
  color: var(--color-text-muted);
  font-size: var(--text-sm);
  margin-bottom: var(--space-1);
}

.import-modal__warnings {
  margin: 0 0 var(--space-3);
  padding-left: var(--space-4);
  color: var(--color-text-muted);
}

.import-modal__table-wrap {
  overflow-x: auto;
}

.import-modal__toolbar {
  display: flex;
  align-items: end;
  justify-content: space-between;
  gap: var(--space-3);
  margin-bottom: var(--space-3);
}

.import-modal__details {
  display: flex;
  flex-direction: column;
}

.import-modal__reason,
.import-modal__status-cell,
.import-modal__actions-col {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}

.import-modal__history {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}

.import-modal__history-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-2);
  border: none;
  background: none;
  padding: 0;
  color: inherit;
  text-align: left;
  cursor: pointer;
}

.import-modal__editor {
  border-top: 1px solid var(--color-border);
  margin-top: var(--space-4);
  padding-top: var(--space-4);
}

.import-modal__editor-title {
  margin: 0 0 var(--space-3);
  font-size: var(--text-base);
}

.import-modal__editor-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
  gap: var(--space-3);
}

.import-modal__editor-actions {
  display: flex;
  justify-content: flex-end;
  gap: var(--space-2);
  margin-top: var(--space-3);
}

.import-modal__muted {
  color: var(--color-text-muted);
  font-size: var(--text-sm);
}
</style>
