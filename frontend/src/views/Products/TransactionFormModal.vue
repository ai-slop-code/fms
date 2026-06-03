<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useLedgerStore, type TransactionInput } from '@/stores/useLedgerStore'
import type { ProductRow, TransactionRow } from '@/db/db'
import UiButton from '@/components/ui/UiButton.vue'
import UiInput from '@/components/ui/UiInput.vue'
import UiModal from '@/components/ui/UiModal.vue'
import UiSelect from '@/components/ui/UiSelect.vue'

const props = defineProps<{ product: ProductRow; transaction?: TransactionRow | null }>()
const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{ saved: [uuid: string] }>()

const ledger = useLedgerStore()

const bookedAt = ref('')
const direction = ref<'in' | 'out'>('out')
const amount = ref('0')
const status = ref<'posted' | 'pending' | 'reverted'>('posted')
const counterparty = ref('')
const description = ref('')
const fee = ref('0')
const error = ref('')
const submitting = ref(false)

const isEdit = computed(() => Boolean(props.transaction))

const directionOptions = [
  { label: 'Money out', value: 'out' },
  { label: 'Money in', value: 'in' },
]
const statusOptions = [
  { label: 'Posted', value: 'posted' },
  { label: 'Pending', value: 'pending' },
  { label: 'Reverted', value: 'reverted' },
]

function centsToInput(cents: number | null | undefined): string {
  return ((cents ?? 0) / 100).toFixed(2)
}

function inputToCents(value: string | number): number {
  return Math.round(Number(String(value).replace(',', '.')) * 100)
}

function nowLocalDate(): string {
  return new Date().toISOString().slice(0, 10)
}

function reset(): void {
  const t = props.transaction
  bookedAt.value = t ? t.booked_at.slice(0, 10) : nowLocalDate()
  direction.value = t?.direction ?? 'out'
  amount.value = centsToInput(t?.amount_cents)
  status.value = t?.status ?? 'posted'
  counterparty.value = t?.counterparty ?? ''
  description.value = t?.description ?? ''
  fee.value = centsToInput(t?.fee_cents)
  error.value = ''
}

watch(open, (value) => {
  if (value) reset()
})

function validate(): string {
  if (!bookedAt.value) return 'Date is required.'
  if (inputToCents(amount.value) <= 0) return 'Amount must be greater than zero.'
  if (inputToCents(fee.value) < 0) return 'Fee cannot be negative.'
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
    if (isEdit.value && props.transaction) {
      await ledger.editTransaction(props.transaction.uuid, {
        booked_at: new Date(bookedAt.value).toISOString(),
        direction: direction.value,
        amount_cents: inputToCents(amount.value),
        status: status.value,
        counterparty: counterparty.value.trim() || null,
        description: description.value.trim() || null,
        fee_cents: inputToCents(fee.value),
      })
      emit('saved', props.transaction.uuid)
    } else {
      const input: TransactionInput = {
        product_uuid: props.product.uuid,
        booked_at: new Date(bookedAt.value).toISOString(),
        direction: direction.value,
        amount_cents: inputToCents(amount.value),
        currency: props.product.currency,
        status: status.value,
        counterparty: counterparty.value.trim() || null,
        description: description.value.trim() || null,
        fee_cents: inputToCents(fee.value),
      }
      const uuid = await ledger.addTransaction(input)
      emit('saved', uuid)
    }
    open.value = false
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'Failed to save transaction.'
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <UiModal v-model:open="open" :title="isEdit ? 'Edit transaction' : 'Add transaction'">
    <form class="tx-form" @submit.prevent="onSubmit">
      <UiInput v-model="bookedAt" label="Date" type="date" />
      <UiSelect v-model="direction" label="Direction" :options="directionOptions" />
      <UiInput v-model="amount" label="Amount" type="number" />
      <UiSelect v-model="status" label="Status" :options="statusOptions" />
      <UiInput v-model="counterparty" label="Counterparty (optional)" />
      <UiInput v-model="description" label="Description (optional)" />
      <UiInput v-model="fee" label="Fee" type="number" />
      <p v-if="error" class="tx-form__error">{{ error }}</p>
    </form>
    <template #footer>
      <UiButton variant="ghost" @click="open = false">Cancel</UiButton>
      <UiButton variant="primary" :loading="submitting" @click="onSubmit">Save</UiButton>
    </template>
  </UiModal>
</template>

<style scoped>
.tx-form {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
}

.tx-form__error {
  margin: 0;
  color: var(--color-danger);
  font-size: var(--text-sm);
}
</style>
