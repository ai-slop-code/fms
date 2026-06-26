<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { storeToRefs } from 'pinia'
import { liveQuery, type Subscription } from 'dexie'
import { useRouter } from 'vue-router'
import { useProductsStore } from '@/stores/useProductsStore'
import { useLoansStore } from '@/stores/useLoansStore'
import { useSavingsStore } from '@/stores/useSavingsStore'
import { db, type ProductRow, type TransactionRow } from '@/db/db'
import { computeProductBalance } from '@/composables/useProductBalance'
import { computeCreditCardSummary } from '@/composables/useCreditCardSummary'
import ProductFormModal from './ProductFormModal.vue'
import UiBadge from '@/components/ui/UiBadge.vue'
import UiButton from '@/components/ui/UiButton.vue'
import UiCard from '@/components/ui/UiCard.vue'
import UiEmptyState from '@/components/ui/UiEmptyState.vue'
import UiMoney from '@/components/ui/UiMoney.vue'

const store = useProductsStore()
const loansStore = useLoansStore()
const savingsStore = useSavingsStore()
const router = useRouter()
const { currentAccounts, creditCards, loans, mortgages, savingsProducts } = storeToRefs(store)
const { schedules } = storeToRefs(loansStore)

const showForm = ref(false)
const txByProduct = ref<Map<string, TransactionRow[]>>(new Map())
let txSub: Subscription | null = null

onMounted(async () => {
  store.start()
  loansStore.start()
  savingsStore.start()
  await store.loadBanks()
  txSub = liveQuery(() => db.transactions.where('deleted').equals(0).toArray()).subscribe(
    (rows) => {
      const map = new Map<string, TransactionRow[]>()
      for (const t of rows) {
        const list = map.get(t.product_uuid) ?? []
        list.push(t)
        map.set(t.product_uuid, list)
      }
      txByProduct.value = map
    },
  )
})

onUnmounted(() => {
  txSub?.unsubscribe()
})

function balanceCents(product: ProductRow): number {
  return computeProductBalance(product, txByProduct.value.get(product.uuid) ?? []).postedCents
}

function availableCredit(product: ProductRow): number {
  return computeCreditCardSummary(product, txByProduct.value.get(product.uuid) ?? [])
    .availableCreditCents
}

const hasProducts = computed(
  () =>
    currentAccounts.value.length > 0 ||
    creditCards.value.length > 0 ||
    loans.value.length > 0 ||
    mortgages.value.length > 0 ||
    savingsProducts.value.length > 0,
)

const debtProducts = computed(() => [...loans.value, ...mortgages.value])

watch(
  debtProducts,
  (items) => {
    for (const product of items) {
      void loansStore.loadSchedule(product.uuid)
    }
  },
  { immediate: true },
)

function open(uuid: string): void {
  void router.push(`/products/${uuid}`)
}

function openLoan(uuid: string): void {
  void router.push(`/loans/${uuid}`)
}

function openSavings(uuid: string): void {
  void router.push(`/savings/${uuid}`)
}

function debtSummary(uuid: string) {
  return schedules.value[uuid]?.schedule.summary
}

function fmtDate(value?: string | null): string {
  if (!value) return '—'
  return value.slice(0, 10)
}
</script>

<template>
  <div class="products">
    <header class="products__head">
      <h1 class="products__title">Products</h1>
      <UiButton variant="primary" @click="showForm = true">Add product</UiButton>
    </header>

    <UiEmptyState
      v-if="!hasProducts"
      title="No products yet"
      message="Create a current account or credit card to start your ledger."
    />

    <section v-if="currentAccounts.length" class="products__group">
      <h2 class="products__group-title">Current accounts</h2>
      <div class="products__grid">
        <UiCard v-for="p in currentAccounts" :key="p.uuid" :title="p.name">
          <button class="products__row" @click="open(p.uuid)">
            <span class="products__bank">{{ p.bank_code }}</span>
            <UiMoney :amount-cents="balanceCents(p)" :currency="p.currency" colored />
          </button>
        </UiCard>
      </div>
    </section>

    <section v-if="creditCards.length" class="products__group">
      <h2 class="products__group-title">Credit cards</h2>
      <div class="products__grid">
        <UiCard v-for="p in creditCards" :key="p.uuid" :title="p.name">
          <button class="products__row" @click="open(p.uuid)">
            <span class="products__bank">{{ p.bank_code }}</span>
            <UiMoney :amount-cents="balanceCents(p)" :currency="p.currency" colored />
          </button>
          <div class="products__credit">
            <UiBadge variant="neutral">Available</UiBadge>
            <UiMoney :amount-cents="availableCredit(p)" :currency="p.currency" />
          </div>
        </UiCard>
      </div>
    </section>

    <section v-if="savingsProducts.length" class="products__group">
      <h2 class="products__group-title">Savings</h2>
      <div class="products__grid">
        <UiCard v-for="p in savingsProducts" :key="p.uuid" :title="p.name">
          <button class="products__row" @click="openSavings(p.uuid)">
            <span class="products__bank">{{ p.bank_code }}</span>
            <UiMoney :amount-cents="balanceCents(p)" :currency="p.currency" colored />
          </button>
          <div class="products__debt-summary">
            <div class="products__debt-row">
              <span>Target</span>
              <UiMoney
                :amount-cents="savingsStore.summaryForProduct(p).targetCents"
                :currency="p.currency"
              />
            </div>
            <div class="products__debt-row">
              <span>Progress</span>
              <strong>{{ savingsStore.summaryForProduct(p).progressPercent.toFixed(0) }}%</strong>
            </div>
          </div>
        </UiCard>
      </div>
    </section>

    <section v-if="debtProducts.length" class="products__group">
      <h2 class="products__group-title">Debt</h2>
      <div class="products__grid">
        <UiCard v-for="p in debtProducts" :key="p.uuid" :title="p.name">
          <button class="products__row" @click="openLoan(p.uuid)">
            <span class="products__bank">{{ p.bank_code }}</span>
            <UiBadge variant="neutral">{{ p.kind === 'mortgage' ? 'Mortgage' : 'Loan' }}</UiBadge>
          </button>
          <div class="products__debt-summary">
            <div class="products__debt-row">
              <span>Total principal</span>
              <UiMoney
                :amount-cents="debtSummary(p.uuid)?.original_principal_cents ?? 0"
                :currency="p.currency"
              />
            </div>
            <div class="products__debt-row">
              <span>Outstanding</span>
              <UiMoney
                :amount-cents="debtSummary(p.uuid)?.current_outstanding_cents ?? 0"
                :currency="p.currency"
              />
            </div>
            <div class="products__debt-row">
              <span>Rate valid until</span>
              <strong>{{ fmtDate(debtSummary(p.uuid)?.current_refix_end_date) }}</strong>
            </div>
            <div class="products__debt-row">
              <span>Next installment</span>
              <strong>{{ fmtDate(debtSummary(p.uuid)?.next_installment_date) }}</strong>
            </div>
          </div>
        </UiCard>
      </div>
    </section>

    <ProductFormModal v-model:open="showForm" />
  </div>
</template>

<style scoped>
.products {
  display: flex;
  flex-direction: column;
  gap: var(--space-5);
}

.products__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.products__title {
  margin: 0;
  font-size: var(--text-xl);
}

.products__group-title {
  margin: 0 0 var(--space-3);
  font-size: var(--text-lg);
  color: var(--color-text-muted);
}

.products__grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(240px, 1fr));
  gap: var(--space-4);
}

.products__row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
  background: none;
  border: none;
  color: inherit;
  cursor: pointer;
  font-size: var(--text-base);
}

.products__bank {
  color: var(--color-text-muted);
  text-transform: uppercase;
  font-size: var(--text-sm);
}

.products__credit {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: var(--space-3);
}

.products__debt-summary {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  margin-top: var(--space-3);
}

.products__debt-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-2);
  color: var(--color-text-muted);
  font-size: var(--text-sm);
}
</style>
