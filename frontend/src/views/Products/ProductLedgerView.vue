<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { storeToRefs } from 'pinia'
import { useRoute } from 'vue-router'
import { useProductsStore } from '@/stores/useProductsStore'
import { useLedgerStore } from '@/stores/useLedgerStore'
import { computeCreditCardSummary } from '@/composables/useCreditCardSummary'
import type { TransactionRow } from '@/db/db'
import TransactionFormModal from './TransactionFormModal.vue'
import TransactionImportModal from './TransactionImportModal.vue'
import UiBadge from '@/components/ui/UiBadge.vue'
import UiButton from '@/components/ui/UiButton.vue'
import UiCard from '@/components/ui/UiCard.vue'
import UiEmptyState from '@/components/ui/UiEmptyState.vue'
import UiInput from '@/components/ui/UiInput.vue'
import UiMoney from '@/components/ui/UiMoney.vue'
import UiSelect from '@/components/ui/UiSelect.vue'

const route = useRoute()
const products = useProductsStore()
const ledger = useLedgerStore()
const { filters, filtered, transactions } = storeToRefs(ledger)

const uuid = computed(() => String(route.params.uuid))
const product = computed(() => products.getProduct(uuid.value))

const showForm = ref(false)
const showImport = ref(false)
const editing = ref<TransactionRow | null>(null)

const directionFilterOptions = [
  { label: 'All directions', value: '' },
  { label: 'Money in', value: 'in' },
  { label: 'Money out', value: 'out' },
]
const statusFilterOptions = [
  { label: 'All statuses', value: '' },
  { label: 'Posted', value: 'posted' },
  { label: 'Pending', value: 'pending' },
  { label: 'Reverted', value: 'reverted' },
]

onMounted(() => {
  products.start()
  ledger.setProduct(uuid.value)
})

onUnmounted(() => {
  ledger.stop()
})

watch(uuid, (value) => ledger.setProduct(value))

// Running balance is computed incrementally from the opening balance in
// booked_at order (05-products-and-ledger §5); reverted is excluded.
const runningBalances = computed(() => {
  const map = new Map<string, number>()
  const p = product.value
  if (!p) return map
  const chrono = [...transactions.value].sort((a, b) =>
    a.booked_at < b.booked_at ? -1 : a.booked_at > b.booked_at ? 1 : a.uuid < b.uuid ? -1 : 1,
  )
  let bal = p.opening_balance_cents
  for (const t of chrono) {
    if (t.status !== 'reverted') {
      const signed = t.direction === 'in' ? t.amount_cents : -t.amount_cents
      bal += signed - t.fee_cents
    }
    map.set(t.uuid, bal)
  }
  return map
})

const cardSummary = computed(() => {
  const p = product.value
  if (!p || p.kind !== 'credit_card') return null
  return computeCreditCardSummary(p, transactions.value)
})

function signedAmount(t: TransactionRow): number {
  return t.direction === 'in' ? t.amount_cents : -t.amount_cents
}

function onAdd(): void {
  editing.value = null
  showForm.value = true
}

function onImport(): void {
  showImport.value = true
}

function onEdit(t: TransactionRow): void {
  editing.value = t
  showForm.value = true
}

async function onDelete(t: TransactionRow): Promise<void> {
  await ledger.deleteTransaction(t.uuid)
}
</script>

<template>
  <div v-if="product" class="ledger">
    <header class="ledger__head">
      <div>
        <h1 class="ledger__title">{{ product.name }}</h1>
        <span class="ledger__bank">{{ product.bank_code }} · {{ product.currency }}</span>
      </div>
      <div class="ledger__head-actions">
        <UiButton variant="ghost" @click="onImport">Import file</UiButton>
        <UiButton variant="primary" @click="onAdd">Add transaction</UiButton>
      </div>
    </header>

    <UiCard v-if="cardSummary" title="Credit card">
      <div class="ledger__summary">
        <div>
          <span class="ledger__summary-label">Available credit</span>
          <UiMoney :amount-cents="cardSummary.availableCreditCents" :currency="product.currency" />
        </div>
        <div>
          <span class="ledger__summary-label">Statement balance</span>
          <UiMoney
            :amount-cents="cardSummary.statementBalanceCents"
            :currency="product.currency"
            colored
          />
        </div>
        <div>
          <span class="ledger__summary-label">Next due date</span>
          <span>{{ cardSummary.nextDueDate ?? '—' }}</span>
        </div>
      </div>
    </UiCard>

    <div class="ledger__filters">
      <UiInput v-model="filters.from" label="From" type="date" />
      <UiInput v-model="filters.to" label="To" type="date" />
      <UiSelect v-model="filters.direction" label="Direction" :options="directionFilterOptions" />
      <UiSelect v-model="filters.status" label="Status" :options="statusFilterOptions" />
      <UiInput v-model="filters.search" label="Search" placeholder="Counterparty or description" />
    </div>

    <UiEmptyState
      v-if="filtered.length === 0"
      title="No transactions"
      message="Add a transaction to start the ledger."
    />

    <table v-else class="ledger__table">
      <thead>
        <tr>
          <th>Date</th>
          <th>Direction</th>
          <th>Details</th>
          <th class="ledger__num">Amount</th>
          <th>Status</th>
          <th class="ledger__num">Balance</th>
          <th></th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="t in filtered" :key="t.uuid">
          <td>{{ t.booked_at.slice(0, 10) }}</td>
          <td>
            <UiBadge :variant="t.direction === 'in' ? 'success' : 'neutral'">
              {{ t.direction === 'in' ? 'In' : 'Out' }}
            </UiBadge>
          </td>
          <td>
            <div class="ledger__details">
              <span>{{ t.counterparty || '—' }}</span>
              <span v-if="t.description" class="ledger__desc">{{ t.description }}</span>
              <span v-if="t.source === 'import'" class="ledger__desc">Imported</span>
            </div>
          </td>
          <td class="ledger__num">
            <UiMoney :amount-cents="signedAmount(t)" :currency="t.currency" signed colored />
          </td>
          <td>
            <UiBadge
              :variant="
                t.status === 'posted' ? 'success' : t.status === 'pending' ? 'warning' : 'danger'
              "
            >
              {{ t.status }}
            </UiBadge>
          </td>
          <td class="ledger__num">
            <UiMoney
              :amount-cents="runningBalances.get(t.uuid) ?? 0"
              :currency="product.currency"
            />
          </td>
          <td class="ledger__actions">
            <UiButton variant="ghost" @click="onEdit(t)">Edit</UiButton>
            <UiButton variant="ghost" @click="onDelete(t)">Delete</UiButton>
          </td>
        </tr>
      </tbody>
    </table>

    <TransactionFormModal v-model:open="showForm" :product="product" :transaction="editing" />
    <TransactionImportModal v-model:open="showImport" :product="product" />
  </div>
  <UiEmptyState v-else title="Product not found" message="This product may have been removed." />
</template>

<style scoped>
.ledger {
  display: flex;
  flex-direction: column;
  gap: var(--space-5);
}

.ledger__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.ledger__head-actions {
  display: flex;
  gap: var(--space-2);
}

.ledger__title {
  margin: 0;
  font-size: var(--text-xl);
}

.ledger__bank {
  color: var(--color-text-muted);
  text-transform: uppercase;
  font-size: var(--text-sm);
}

.ledger__summary {
  display: flex;
  gap: var(--space-6);
}

.ledger__summary-label {
  display: block;
  font-size: var(--text-sm);
  color: var(--color-text-muted);
  margin-bottom: var(--space-1);
}

.ledger__filters {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(160px, 1fr));
  gap: var(--space-3);
}

.ledger__table {
  width: 100%;
  border-collapse: collapse;
}

.ledger__table th,
.ledger__table td {
  padding: var(--space-2) var(--space-3);
  border-bottom: 1px solid var(--color-border);
  text-align: left;
}

.ledger__num {
  text-align: right;
}

.ledger__details {
  display: flex;
  flex-direction: column;
}

.ledger__desc {
  font-size: var(--text-sm);
  color: var(--color-text-muted);
}

.ledger__actions {
  display: flex;
  gap: var(--space-1);
  justify-content: flex-end;
}
</style>
