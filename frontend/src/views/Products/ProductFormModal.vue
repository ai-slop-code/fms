<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { storeToRefs } from 'pinia'
import { useProductsStore, type ProductInput } from '@/stores/useProductsStore'
import { useLoansStore, type LoanTermInput } from '@/stores/useLoansStore'
import { useSavingsStore } from '@/stores/useSavingsStore'
import type { LoanMethod, ProductRow } from '@/db/db'
import UiButton from '@/components/ui/UiButton.vue'
import UiInput from '@/components/ui/UiInput.vue'
import UiModal from '@/components/ui/UiModal.vue'
import UiSelect from '@/components/ui/UiSelect.vue'

const props = defineProps<{ product?: ProductRow | null }>()
const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{ saved: [uuid: string] }>()

const store = useProductsStore()
const loansStore = useLoansStore()
const savingsStore = useSavingsStore()
const { banks } = storeToRefs(store)

const kind = ref<'current' | 'credit_card' | 'loan' | 'mortgage' | 'savings'>('current')
const name = ref('')
const bankCode = ref('')
const currency = ref('EUR')
const iban = ref('')
const openingBalance = ref('0')
const creditLimit = ref('0')
const statementDay = ref('1')
const dueDay = ref('15')
const principal = ref('0')
const annualRate = ref('')
const termMonths = ref('240')
const startDate = ref('')
const fixUntil = ref('')
const amortization = ref<LoanMethod>('annuity')
const paymentDay = ref('1')
const bufferMonths = ref('6')
const targetHorizonMonths = ref('')
const targetDate = ref('')
const expenseLabel = ref('')
const expenseAmount = ref('')
const error = ref('')
const submitting = ref(false)

const isEdit = computed(() => Boolean(props.product))

const kindOptions = [
  { label: 'Current account', value: 'current' },
  { label: 'Credit card', value: 'credit_card' },
  { label: 'Loan', value: 'loan' },
  { label: 'Mortgage', value: 'mortgage' },
  { label: 'Savings', value: 'savings' },
]

const bankOptions = computed(() => banks.value.map((b) => ({ label: b.name, value: b.code })))

const isMortgage = computed(() => kind.value === 'mortgage')
const isSavings = computed(() => kind.value === 'savings')

const methodOptions = [
  { label: 'Annuity (level payment)', value: 'annuity' },
  { label: 'Linear (declining payment)', value: 'linear' },
]

function centsToInput(cents: number | null | undefined): string {
  return ((cents ?? 0) / 100).toFixed(2)
}

function inputToCents(value: string | number): number {
  const n = Number(String(value).replace(',', '.'))
  return Math.round(n * 100)
}

function percentToBps(value: string): number {
  return Math.round(Number(String(value).replace(',', '.')) * 100)
}

function today(): string {
  return new Date().toISOString().slice(0, 10)
}

function sameDayNextYear(value: string): string {
  const date = value ? new Date(value) : new Date()
  date.setFullYear(date.getFullYear() + 1)
  return date.toISOString().slice(0, 10)
}

function reset(): void {
  const p = props.product
  kind.value = p?.kind ?? 'current'
  name.value = p?.name ?? ''
  bankCode.value = p?.bank_code ?? banks.value[0]?.code ?? ''
  currency.value = p?.currency ?? 'EUR'
  iban.value = p?.iban ?? ''
  openingBalance.value = centsToInput(p?.opening_balance_cents)
  creditLimit.value = centsToInput(p?.credit_limit_cents)
  statementDay.value = String(p?.statement_day ?? 1)
  dueDay.value = String(p?.due_day ?? 15)
  principal.value = '0'
  annualRate.value = ''
  termMonths.value = '240'
  startDate.value = today()
  fixUntil.value = sameDayNextYear(startDate.value)
  amortization.value = 'annuity'
  paymentDay.value = '1'
  bufferMonths.value = '6'
  targetHorizonMonths.value = ''
  targetDate.value = ''
  expenseLabel.value = ''
  expenseAmount.value = ''
  error.value = ''
}

watch(open, (value) => {
  if (value) reset()
})

function validate(): string {
  if (!name.value.trim()) return 'Name is required.'
  if (!bankCode.value.trim()) return 'Bank is required.'
  if (!/^[A-Za-z]{3}$/.test(currency.value)) return 'Currency must be a 3-letter code.'
  if (kind.value === 'credit_card') {
    const sd = Number(statementDay.value)
    const dd = Number(dueDay.value)
    if (!(sd >= 1 && sd <= 28)) return 'Statement day must be 1–28.'
    if (!(dd >= 1 && dd <= 28)) return 'Due day must be 1–28.'
    if (inputToCents(creditLimit.value) < 0) return 'Credit limit cannot be negative.'
  }
  if (!isEdit.value && isMortgage.value) {
    if (inputToCents(principal.value) <= 0) return 'Principal must be greater than 0.'
    const months = Number(termMonths.value)
    if (!(Number.isInteger(months) && months > 0))
      return 'Term must be a positive number of months.'
    if (!startDate.value) return 'Start date is required.'
    if (!fixUntil.value) return 'Fix until is required.'
    if (startDate.value >= fixUntil.value) return 'Fix until must be after the start date.'
    const day = Number(paymentDay.value)
    if (!(day >= 1 && day <= 28)) return 'Payment day must be 1–28.'
    if (String(annualRate.value).trim() === '') return 'Annual rate is required.'
    if (percentToBps(annualRate.value) < 0) return 'Rate cannot be negative.'
  }
  if (!isEdit.value && isSavings.value) {
    const months = Number(bufferMonths.value)
    if (!(Number.isInteger(months) && months > 0)) return 'Buffer months must be positive.'
    if (String(targetHorizonMonths.value).trim()) {
      const horizon = Number(targetHorizonMonths.value)
      if (!(Number.isInteger(horizon) && horizon > 0)) return 'Target horizon must be positive.'
    }
    if (expenseLabel.value.trim() || String(expenseAmount.value).trim()) {
      if (!expenseLabel.value.trim()) return 'Expense label is required.'
      if (inputToCents(expenseAmount.value) <= 0) return 'Expense amount must be greater than 0.'
    }
  }
  return ''
}

async function onSubmit(): Promise<void> {
  const msg = validate()
  if (msg) {
    error.value = msg
    return
  }
  submitting.value = true
  try {
    const isCard = kind.value === 'credit_card'
    const openingCents = isMortgage.value ? 0 : inputToCents(openingBalance.value)
    if (isEdit.value && props.product) {
      const patch: Partial<ProductInput> = {
        name: name.value.trim(),
        bank_code: bankCode.value.trim(),
        iban: iban.value.trim() || null,
        opening_balance_cents: openingCents,
        credit_limit_cents: isCard ? inputToCents(creditLimit.value) : null,
        statement_day: isCard ? Number(statementDay.value) : null,
        due_day: isCard ? Number(dueDay.value) : null,
      }
      await store.updateProduct(props.product.uuid, patch)
      emit('saved', props.product.uuid)
    } else {
      const input: ProductInput = {
        kind: kind.value,
        name: name.value.trim(),
        bank_code: bankCode.value.trim(),
        currency: currency.value.toUpperCase(),
        iban: iban.value.trim() || null,
        opening_balance_cents: openingCents,
        credit_limit_cents: isCard ? inputToCents(creditLimit.value) : null,
        statement_day: isCard ? Number(statementDay.value) : null,
        due_day: isCard ? Number(dueDay.value) : null,
      }
      let uuid: string
      if (isSavings.value) {
        uuid = await savingsStore.createSavingsProductWithGoal({
          product: { ...input, kind: 'savings' },
          goal: {
            name: name.value.trim(),
            buffer_months: Number(bufferMonths.value),
            target_date: targetDate.value || null,
            target_horizon_months: String(targetHorizonMonths.value).trim()
              ? Number(targetHorizonMonths.value)
              : null,
          },
          expenses:
            expenseLabel.value.trim() && String(expenseAmount.value).trim()
              ? [
                  {
                    label: expenseLabel.value.trim(),
                    amount_cents: inputToCents(expenseAmount.value),
                  },
                ]
              : [],
        })
      } else {
        uuid = await store.createProduct(input)
      }
      if (isMortgage.value) {
        const term: LoanTermInput = {
          product_uuid: uuid,
          principal_cents: inputToCents(principal.value),
          annual_rate_bps: null,
          term_months: Number(termMonths.value),
          start_date: startDate.value,
          amortization: amortization.value,
          payment_day: Number(paymentDay.value),
        }
        await loansStore.setTerm(term)
        await loansStore.addRefix({
          product_uuid: uuid,
          from_date: startDate.value,
          to_date: fixUntil.value,
          annual_rate_bps: percentToBps(annualRate.value),
        })
      }
      emit('saved', uuid)
    }
    open.value = false
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'Failed to save product.'
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <UiModal v-model:open="open" :title="isEdit ? 'Edit product' : 'Add product'">
    <form class="product-form" @submit.prevent="onSubmit">
      <UiSelect v-if="!isEdit" v-model="kind" label="Type" :options="kindOptions" />
      <UiInput v-model="name" label="Name" />
      <UiInput v-if="isMortgage" v-model="bankCode" label="Bank name" />
      <UiSelect v-else v-model="bankCode" label="Bank" :options="bankOptions" />
      <UiInput v-if="!isEdit" v-model="currency" label="Currency" />
      <UiInput v-model="iban" label="IBAN (optional)" />
      <UiInput v-if="!isMortgage" v-model="openingBalance" label="Opening balance" type="number" />
      <template v-if="kind === 'credit_card'">
        <UiInput v-model="creditLimit" label="Credit limit" type="number" />
        <UiInput v-model="statementDay" label="Statement day (1–28)" type="number" />
        <UiInput v-model="dueDay" label="Due day (1–28)" type="number" />
      </template>
      <template v-if="!isEdit && isMortgage">
        <UiInput v-model="principal" label="Principal" type="number" />
        <UiInput v-model="annualRate" label="Annual rate %" type="number" />
        <UiInput v-model="termMonths" label="Term (months)" type="number" />
        <UiInput v-model="startDate" label="Start date" type="date" />
        <UiInput v-model="fixUntil" label="Fix until" type="date" />
        <UiSelect v-model="amortization" label="Amortization" :options="methodOptions" />
        <UiInput v-model="paymentDay" label="Payment day (1–28)" type="number" />
      </template>
      <template v-if="!isEdit && isSavings">
        <UiInput v-model="bufferMonths" label="Buffer months" type="number" />
        <UiInput v-model="targetDate" label="Target date (optional)" type="date" />
        <UiInput
          v-model="targetHorizonMonths"
          label="Target horizon months (optional)"
          type="number"
        />
        <UiInput v-model="expenseLabel" label="First monthly expense label (optional)" />
        <UiInput v-model="expenseAmount" label="First monthly expense amount" type="number" />
      </template>
      <p v-if="error" class="product-form__error">{{ error }}</p>
    </form>
    <template #footer>
      <UiButton variant="ghost" @click="open = false">Cancel</UiButton>
      <UiButton variant="primary" :loading="submitting" @click="onSubmit">Save</UiButton>
    </template>
  </UiModal>
</template>

<style scoped>
.product-form {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
}

.product-form__error {
  margin: 0;
  color: var(--color-danger);
  font-size: var(--text-sm);
}
</style>
