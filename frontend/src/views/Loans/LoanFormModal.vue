<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useLoansStore, type LoanTermInput } from '@/stores/useLoansStore'
import type { LoanTermRow, LoanMethod } from '@/db/db'
import UiButton from '@/components/ui/UiButton.vue'
import UiInput from '@/components/ui/UiInput.vue'
import UiModal from '@/components/ui/UiModal.vue'
import UiSelect from '@/components/ui/UiSelect.vue'

const props = defineProps<{ productUuid: string; term?: LoanTermRow | null }>()
const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{ saved: [uuid: string] }>()

const store = useLoansStore()

const principal = ref('0')
const annualRate = ref('')
const termMonths = ref('120')
const startDate = ref('')
const amortization = ref<LoanMethod>('annuity')
const paymentDay = ref('1')
const error = ref('')
const submitting = ref(false)

const isEdit = computed(() => Boolean(props.term))

const methodOptions = [
  { label: 'Annuity (level payment)', value: 'annuity' },
  { label: 'Linear (declining payment)', value: 'linear' },
]

function bpsToPercent(bps: number | null | undefined): string {
  return bps == null ? '' : (bps / 100).toFixed(2)
}

function percentToBps(value: string): number | null {
  const trimmed = String(value).trim()
  if (trimmed === '') return null
  return Math.round(Number(trimmed.replace(',', '.')) * 100)
}

function centsToInput(cents: number | null | undefined): string {
  return ((cents ?? 0) / 100).toFixed(2)
}

function inputToCents(value: string): number {
  return Math.round(Number(String(value).replace(',', '.')) * 100)
}

function today(): string {
  return new Date().toISOString().slice(0, 10)
}

function reset(): void {
  const t = props.term
  principal.value = centsToInput(t?.principal_cents)
  annualRate.value = bpsToPercent(t?.annual_rate_bps)
  termMonths.value = String(t?.term_months ?? 120)
  startDate.value = t?.start_date?.slice(0, 10) ?? today()
  amortization.value = t?.amortization ?? 'annuity'
  paymentDay.value = String(t?.payment_day ?? 1)
  error.value = ''
}

watch(open, (value) => {
  if (value) reset()
})

function validate(): string {
  if (inputToCents(principal.value) <= 0) return 'Principal must be greater than 0.'
  const months = Number(termMonths.value)
  if (!(Number.isInteger(months) && months > 0)) return 'Term must be a positive number of months.'
  if (!startDate.value) return 'Start date is required.'
  const day = Number(paymentDay.value)
  if (!(day >= 1 && day <= 28)) return 'Payment day must be 1–28.'
  const bps = percentToBps(annualRate.value)
  if (bps != null && bps < 0) return 'Rate cannot be negative.'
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
    const base: Omit<LoanTermInput, 'product_uuid'> = {
      principal_cents: inputToCents(principal.value),
      annual_rate_bps: percentToBps(annualRate.value),
      term_months: Number(termMonths.value),
      start_date: startDate.value,
      amortization: amortization.value,
      payment_day: Number(paymentDay.value),
    }
    if (isEdit.value && props.term) {
      await store.updateTerm(props.term.uuid, base)
      emit('saved', props.term.uuid)
    } else {
      const uuid = await store.setTerm({ product_uuid: props.productUuid, ...base })
      emit('saved', uuid)
    }
    open.value = false
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'Failed to save loan term.'
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <UiModal v-model:open="open" :title="isEdit ? 'Edit loan term' : 'Set loan term'">
    <form class="loan-form" @submit.prevent="onSubmit">
      <UiInput v-model="principal" label="Principal" type="number" />
      <UiInput v-model="annualRate" label="Annual rate % (optional for mortgages)" type="number" />
      <UiInput v-model="termMonths" label="Term (months)" type="number" />
      <UiInput v-model="startDate" label="Start date" type="date" />
      <UiSelect v-model="amortization" label="Amortization" :options="methodOptions" />
      <UiInput v-model="paymentDay" label="Payment day (1–28)" type="number" />
      <p v-if="error" class="loan-form__error">{{ error }}</p>
    </form>
    <template #footer>
      <UiButton variant="ghost" @click="open = false">Cancel</UiButton>
      <UiButton variant="primary" :loading="submitting" @click="onSubmit">Save</UiButton>
    </template>
  </UiModal>
</template>

<style scoped>
.loan-form {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
}

.loan-form__error {
  margin: 0;
  color: var(--color-danger);
  font-size: var(--text-sm);
}
</style>
