<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { ProductRow } from '@/db/db'
import {
  commitTransactionImport,
  discardTransactionImport,
  getTransactionImport,
  listTransactionImports,
  previewTransactionImport,
  type ImportPreview,
  type ImportRow,
  type ImportRun,
} from '@/api/imports'
import { runOnce } from '@/sync/engine'
import { useToast } from '@/composables/useToast'
import UiBadge from '@/components/ui/UiBadge.vue'
import UiButton from '@/components/ui/UiButton.vue'
import UiCard from '@/components/ui/UiCard.vue'
import UiModal from '@/components/ui/UiModal.vue'
import UiMoney from '@/components/ui/UiMoney.vue'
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
const error = ref('')

const canCommit = computed(
  () => preview.value?.detector.status === 'matched' && preview.value?.run.confidence === 'high',
)

watch(open, async (value) => {
  if (!value) {
    selectedFile.value = null
    preview.value = null
    rows.value = []
    error.value = ''
    return
  }
  await loadHistory()
})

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
    rows.value = result.sample_rows
    await loadHistory()
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'Failed to preview the import.'
  } finally {
    loading.value = false
  }
}

async function onLoadRows(): Promise<void> {
  if (!preview.value) return
  const page = await getTransactionImport(preview.value.run.uuid, 1, 250)
  rows.value = page.rows
}

async function onCommit(): Promise<void> {
  if (!preview.value || !canCommit.value) return
  committing.value = true
  error.value = ''
  try {
    await commitTransactionImport(preview.value.run.uuid)
    await runOnce()
    toast.success('Transactions imported.')
    open.value = false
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
    await loadHistory()
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'Failed to discard the import preview.'
  } finally {
    discarding.value = false
  }
}

function rowVariant(decision: ImportRow['decision']): 'success' | 'warning' | 'danger' {
  if (decision === 'import') return 'success'
  if (decision === 'duplicate') return 'warning'
  return 'danger'
}

function amount(row: ImportRow): number {
  const cents = row.amount_cents ?? 0
  return row.direction === 'in' ? cents : -cents
}

function reason(row: ImportRow): string {
  if (row.decision_reason) return row.decision_reason
  if (row.parse_warnings.length > 0) return row.parse_warnings.join(', ')
  return '—'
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
            <span class="import-modal__label">Import</span>
            <strong>{{ preview.summary.import_rows }}</strong>
          </div>
          <div>
            <span class="import-modal__label">Duplicates</span>
            <strong>{{ preview.summary.duplicate_rows }}</strong>
          </div>
          <div>
            <span class="import-modal__label">Rejected</span>
            <strong>{{ preview.summary.rejected_rows }}</strong>
          </div>
          <div>
            <span class="import-modal__label">Warnings</span>
            <strong>{{ preview.summary.warning_count }}</strong>
          </div>
        </div>

        <ul v-if="preview.run.warnings.length > 0" class="import-modal__warnings">
          <li v-for="warning in preview.run.warnings" :key="warning">{{ warning }}</li>
        </ul>

        <UiButton v-if="rows.length < preview.run.total_rows" variant="ghost" @click="onLoadRows">
          Load all preview rows
        </UiButton>

        <div class="import-modal__table-wrap">
          <UiTable
            :columns="['Status', 'Date', 'Details', 'Amount', 'Currency', 'Bank data', 'Reason']"
          >
            <tr v-for="row in rows" :key="row.row_index">
              <td>
                <UiBadge :variant="rowVariant(row.decision)">{{ row.decision }}</UiBadge>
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
              <td>{{ reason(row) }}</td>
            </tr>
          </UiTable>
        </div>
      </UiCard>

      <UiCard title="Recent history">
        <div v-if="history.length === 0" class="import-modal__muted">
          No transaction imports yet.
        </div>
        <div v-else class="import-modal__history">
          <div v-for="run in history.slice(0, 5)" :key="run.uuid" class="import-modal__history-row">
            <div>
              <strong>{{ run.file_name }}</strong>
              <div class="import-modal__muted">{{ run.uploaded_at.slice(0, 10) }}</div>
            </div>
            <UiBadge
              :variant="
                run.status === 'committed'
                  ? 'success'
                  : run.status === 'preview'
                    ? 'warning'
                    : 'neutral'
              "
            >
              {{ run.status }}
            </UiBadge>
          </div>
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

.import-modal__details {
  display: flex;
  flex-direction: column;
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
}

.import-modal__muted {
  color: var(--color-text-muted);
  font-size: var(--text-sm);
}
</style>
