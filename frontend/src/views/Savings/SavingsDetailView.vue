<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useProductsStore } from '@/stores/useProductsStore'
import { useLedgerStore } from '@/stores/useLedgerStore'
import { useSavingsStore } from '@/stores/useSavingsStore'
import type { SavingsGoalExpenseRow } from '@/db/db'
import TransactionFormModal from '@/views/Products/TransactionFormModal.vue'
import UiBadge from '@/components/ui/UiBadge.vue'
import UiButton from '@/components/ui/UiButton.vue'
import UiCard from '@/components/ui/UiCard.vue'
import UiEmptyState from '@/components/ui/UiEmptyState.vue'
import UiInput from '@/components/ui/UiInput.vue'
import UiMoney from '@/components/ui/UiMoney.vue'

const route = useRoute()
const products = useProductsStore()
const savings = useSavingsStore()
const ledger = useLedgerStore()

const uuid = computed(() => String(route.params.uuid))
const product = computed(() => products.getProduct(uuid.value))
const goal = computed(() => savings.goalForProduct(uuid.value))
const expenses = computed(() => (goal.value ? savings.expensesForGoal(goal.value.uuid) : []))
const transactions = computed(() => savings.transactionsForProduct(uuid.value))
const summary = computed(() => savings.summaryForProduct(product.value))

const showTxForm = ref(false)
const goalName = ref('')
const bufferMonths = ref('6')
const targetDate = ref('')
const targetHorizonMonths = ref('')
const expenseLabel = ref('')
const expenseAmount = ref('')
const error = ref('')
const submitting = ref(false)

onMounted(() => {
  products.start()
  savings.start()
  ledger.setProduct(uuid.value)
})

onUnmounted(() => {
  ledger.stop()
})

watch(uuid, (value) => ledger.setProduct(value))

watch(
  goal,
  (value) => {
    goalName.value = value?.name ?? ''
    bufferMonths.value = String(value?.buffer_months ?? 6)
    targetDate.value = value?.target_date ?? ''
    targetHorizonMonths.value = value?.target_horizon_months
      ? String(value.target_horizon_months)
      : ''
  },
  { immediate: true },
)

function inputToCents(value: string | number): number {
  const n = Number(String(value).replace(',', '.'))
  return Math.round(n * 100)
}

function centsToInput(cents: number): string {
  return (cents / 100).toFixed(2)
}

function statusVariant(status: string): 'neutral' | 'success' | 'warning' | 'danger' {
  if (status === 'funded' || status === 'overfunded') return 'success'
  if (status === 'building') return 'warning'
  return 'neutral'
}

function validateGoal(): string {
  if (!goalName.value.trim()) return 'Goal name is required.'
  const months = Number(bufferMonths.value)
  if (!(Number.isInteger(months) && months > 0)) return 'Buffer months must be positive.'
  if (String(targetHorizonMonths.value).trim()) {
    const horizon = Number(targetHorizonMonths.value)
    if (!(Number.isInteger(horizon) && horizon > 0)) return 'Target horizon must be positive.'
  }
  return ''
}

async function saveGoal(): Promise<void> {
  const g = goal.value
  if (!g) return
  const msg = validateGoal()
  if (msg) {
    error.value = msg
    return
  }
  submitting.value = true
  try {
    await savings.updateGoal(g.uuid, {
      name: goalName.value.trim(),
      buffer_months: Number(bufferMonths.value),
      target_date: targetDate.value || null,
      target_horizon_months: String(targetHorizonMonths.value).trim()
        ? Number(targetHorizonMonths.value)
        : null,
    })
    error.value = ''
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'Failed to save goal.'
  } finally {
    submitting.value = false
  }
}

async function addExpense(): Promise<void> {
  const g = goal.value
  const p = product.value
  if (!g || !p) return
  if (!expenseLabel.value.trim()) {
    error.value = 'Expense label is required.'
    return
  }
  const amount = inputToCents(expenseAmount.value)
  if (amount <= 0) {
    error.value = 'Expense amount must be greater than 0.'
    return
  }
  submitting.value = true
  try {
    await savings.addExpenseLine({
      goal_uuid: g.uuid,
      label: expenseLabel.value.trim(),
      amount_cents: amount,
      currency: p.currency,
      sort_order: expenses.value.length,
    })
    expenseLabel.value = ''
    expenseAmount.value = ''
    error.value = ''
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'Failed to add expense.'
  } finally {
    submitting.value = false
  }
}

async function updateExpense(expense: SavingsGoalExpenseRow): Promise<void> {
  await savings.updateExpenseLine(expense.uuid, {
    label: expense.label.trim(),
    amount_cents: expense.amount_cents,
    currency: expense.currency,
    sort_order: expense.sort_order,
  })
}

async function deleteExpense(expense: SavingsGoalExpenseRow): Promise<void> {
  await savings.deleteExpenseLine(expense.uuid)
}
</script>

<template>
  <div v-if="product && goal" class="savings">
    <header class="savings__head">
      <div>
        <h1 class="savings__title">{{ goal.name }}</h1>
        <span class="savings__bank">{{ product.name }} · {{ product.bank_code }}</span>
      </div>
      <UiButton variant="primary" @click="showTxForm = true">Add transaction</UiButton>
    </header>

    <section class="savings__summary">
      <UiCard title="Current saved">
        <UiMoney :amount-cents="summary.currentSavedCents" :currency="product.currency" colored />
      </UiCard>
      <UiCard title="Target">
        <UiMoney :amount-cents="summary.targetCents" :currency="product.currency" />
      </UiCard>
      <UiCard title="Remaining">
        <UiMoney :amount-cents="summary.remainingCents" :currency="product.currency" />
      </UiCard>
      <UiCard title="Status">
        <UiBadge :variant="statusVariant(summary.status)">{{ summary.status }}</UiBadge>
      </UiCard>
    </section>

    <UiCard title="Progress">
      <div class="savings__progress">
        <div class="savings__progress-track">
          <div
            class="savings__progress-bar"
            :style="{ width: `${summary.progressPercent}%` }"
          ></div>
        </div>
        <strong>{{ summary.progressPercent.toFixed(0) }}%</strong>
      </div>
      <p v-if="summary.suggestedMonthlyContributionCents" class="savings__hint">
        Suggested monthly contribution:
        <UiMoney
          :amount-cents="summary.suggestedMonthlyContributionCents"
          :currency="product.currency"
        />
      </p>
      <p v-else-if="summary.overfundedCents > 0" class="savings__hint">
        Overfunded by
        <UiMoney :amount-cents="summary.overfundedCents" :currency="product.currency" />.
      </p>
    </UiCard>

    <UiCard title="Goal settings">
      <form class="savings__form" @submit.prevent="saveGoal">
        <UiInput v-model="goalName" label="Goal name" />
        <UiInput v-model="bufferMonths" label="Buffer months" type="number" />
        <UiInput v-model="targetDate" label="Target date (optional)" type="date" />
        <UiInput
          v-model="targetHorizonMonths"
          label="Target horizon months (optional)"
          type="number"
        />
        <p v-if="error" class="savings__error">{{ error }}</p>
        <UiButton variant="primary" :loading="submitting" @click="saveGoal">Save goal</UiButton>
      </form>
    </UiCard>

    <UiCard title="Monthly planning expenses">
      <div class="savings__add-expense">
        <UiInput v-model="expenseLabel" label="Label" />
        <UiInput v-model="expenseAmount" label="Monthly amount" type="number" />
        <UiButton variant="primary" :loading="submitting" @click="addExpense">Add</UiButton>
      </div>

      <UiEmptyState
        v-if="expenses.length === 0"
        title="No monthly expenses"
        message="Add planning expenses to calculate the buffer target."
      />
      <table v-else class="savings__table">
        <thead>
          <tr>
            <th>Label</th>
            <th class="savings__num">Monthly amount</th>
            <th></th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="expense in expenses" :key="expense.uuid">
            <td>
              <UiInput v-model="expense.label" label="Label" @blur="updateExpense(expense)" />
            </td>
            <td>
              <UiInput
                :model-value="centsToInput(expense.amount_cents)"
                label="Amount"
                type="number"
                @update:model-value="expense.amount_cents = inputToCents($event)"
                @blur="updateExpense(expense)"
              />
            </td>
            <td class="savings__actions">
              <UiButton variant="ghost" @click="deleteExpense(expense)">Delete</UiButton>
            </td>
          </tr>
        </tbody>
      </table>
    </UiCard>

    <UiCard title="Savings ledger">
      <UiEmptyState
        v-if="transactions.length === 0"
        title="No transactions"
        message="Add account activity to track saved progress."
      />
      <table v-else class="savings__table">
        <thead>
          <tr>
            <th>Date</th>
            <th>Details</th>
            <th class="savings__num">Amount</th>
            <th>Status</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="t in transactions" :key="t.uuid">
            <td>{{ t.booked_at.slice(0, 10) }}</td>
            <td>{{ t.counterparty || t.description || '—' }}</td>
            <td class="savings__num">
              <UiMoney
                :amount-cents="t.direction === 'in' ? t.amount_cents : -t.amount_cents"
                :currency="t.currency"
                signed
                colored
              />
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
          </tr>
        </tbody>
      </table>
    </UiCard>

    <TransactionFormModal v-model:open="showTxForm" :product="product" />
  </div>
  <UiEmptyState
    v-else
    title="Savings goal not found"
    message="This savings goal may have been removed."
  />
</template>

<style scoped>
.savings {
  display: flex;
  flex-direction: column;
  gap: var(--space-5);
}

.savings__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-3);
}

.savings__title {
  margin: 0;
  font-size: var(--text-xl);
}

.savings__bank,
.savings__hint {
  color: var(--color-text-muted);
}

.savings__summary {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(160px, 1fr));
  gap: var(--space-3);
}

.savings__progress {
  display: flex;
  align-items: center;
  gap: var(--space-3);
}

.savings__progress-track {
  flex: 1;
  height: 12px;
  overflow: hidden;
  background: var(--color-border);
  border-radius: var(--radius-full);
}

.savings__progress-bar {
  height: 100%;
  background: var(--color-success);
}

.savings__form,
.savings__add-expense {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
  gap: var(--space-3);
  align-items: end;
}

.savings__error {
  margin: 0;
  color: var(--color-danger);
  font-size: var(--text-sm);
}

.savings__table {
  width: 100%;
  border-collapse: collapse;
  margin-top: var(--space-3);
}

.savings__table th,
.savings__table td {
  padding: var(--space-3);
  border-bottom: 1px solid var(--color-border);
  text-align: left;
}

.savings__num,
.savings__actions {
  text-align: right;
}
</style>
