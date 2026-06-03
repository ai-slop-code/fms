<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { storeToRefs } from 'pinia'
import { useProductsStore, type ProductInput } from '@/stores/useProductsStore'
import type { ProductRow } from '@/db/db'
import UiButton from '@/components/ui/UiButton.vue'
import UiInput from '@/components/ui/UiInput.vue'
import UiModal from '@/components/ui/UiModal.vue'
import UiSelect from '@/components/ui/UiSelect.vue'

const props = defineProps<{ product?: ProductRow | null }>()
const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{ saved: [uuid: string] }>()

const store = useProductsStore()
const { banks } = storeToRefs(store)

const kind = ref<'current' | 'credit_card' | 'loan' | 'mortgage'>('current')
const name = ref('')
const bankCode = ref('')
const currency = ref('EUR')
const iban = ref('')
const openingBalance = ref('0')
const creditLimit = ref('0')
const statementDay = ref('1')
const dueDay = ref('15')
const error = ref('')
const submitting = ref(false)

const isEdit = computed(() => Boolean(props.product))

const kindOptions = [
  { label: 'Current account', value: 'current' },
  { label: 'Credit card', value: 'credit_card' },
  { label: 'Loan', value: 'loan' },
  { label: 'Mortgage', value: 'mortgage' },
]

const bankOptions = computed(() => banks.value.map((b) => ({ label: b.name, value: b.code })))

function centsToInput(cents: number | null | undefined): string {
  return ((cents ?? 0) / 100).toFixed(2)
}

function inputToCents(value: string | number): number {
  const n = Number(String(value).replace(',', '.'))
  return Math.round(n * 100)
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
  error.value = ''
}

watch(open, (value) => {
  if (value) reset()
})

function validate(): string {
  if (!name.value.trim()) return 'Name is required.'
  if (!bankCode.value) return 'Bank is required.'
  if (!/^[A-Za-z]{3}$/.test(currency.value)) return 'Currency must be a 3-letter code.'
  if (kind.value === 'credit_card') {
    const sd = Number(statementDay.value)
    const dd = Number(dueDay.value)
    if (!(sd >= 1 && sd <= 28)) return 'Statement day must be 1–28.'
    if (!(dd >= 1 && dd <= 28)) return 'Due day must be 1–28.'
    if (inputToCents(creditLimit.value) < 0) return 'Credit limit cannot be negative.'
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
    if (isEdit.value && props.product) {
      const patch: Partial<ProductInput> = {
        name: name.value.trim(),
        bank_code: bankCode.value,
        iban: iban.value.trim() || null,
        opening_balance_cents: inputToCents(openingBalance.value),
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
        bank_code: bankCode.value,
        currency: currency.value.toUpperCase(),
        iban: iban.value.trim() || null,
        opening_balance_cents: inputToCents(openingBalance.value),
        credit_limit_cents: isCard ? inputToCents(creditLimit.value) : null,
        statement_day: isCard ? Number(statementDay.value) : null,
        due_day: isCard ? Number(dueDay.value) : null,
      }
      const uuid = await store.createProduct(input)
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
      <UiSelect v-model="bankCode" label="Bank" :options="bankOptions" />
      <UiInput v-if="!isEdit" v-model="currency" label="Currency" />
      <UiInput v-model="iban" label="IBAN (optional)" />
      <UiInput v-model="openingBalance" label="Opening balance" type="number" />
      <template v-if="kind === 'credit_card'">
        <UiInput v-model="creditLimit" label="Credit limit" type="number" />
        <UiInput v-model="statementDay" label="Statement day (1–28)" type="number" />
        <UiInput v-model="dueDay" label="Due day (1–28)" type="number" />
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
