<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{
  amountCents: number
  currency: string
  signed?: boolean
  colored?: boolean
}>()

const formatted = computed(() => {
  const value = props.amountCents / 100
  return new Intl.NumberFormat(undefined, {
    style: 'currency',
    currency: props.currency,
    signDisplay: props.signed ? 'always' : 'auto',
  }).format(value)
})

const tone = computed(() => {
  if (!props.colored) return 'neutral'
  if (props.amountCents > 0) return 'positive'
  if (props.amountCents < 0) return 'negative'
  return 'neutral'
})
</script>

<template>
  <span class="ui-money" :class="`ui-money--${tone}`">{{ formatted }}</span>
</template>

<style scoped>
.ui-money {
  font-variant-numeric: tabular-nums;
}

.ui-money--positive {
  color: var(--color-success);
}

.ui-money--negative {
  color: var(--color-danger);
}
</style>
