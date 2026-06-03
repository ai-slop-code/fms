<script setup lang="ts">
interface Option {
  label: string
  value: string
}

defineProps<{
  label?: string
  options: Option[]
  disabled?: boolean
}>()

const model = defineModel<string>({ default: '' })
</script>

<template>
  <label class="ui-select">
    <span v-if="label" class="ui-select__label">{{ label }}</span>
    <select v-model="model" class="ui-select__field" :disabled="disabled">
      <option v-for="opt in options" :key="opt.value" :value="opt.value">{{ opt.label }}</option>
    </select>
  </label>
</template>

<style scoped>
.ui-select {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}

.ui-select__label {
  font-size: var(--text-sm);
  color: var(--color-text-muted);
}

.ui-select__field {
  padding: var(--space-2) var(--space-3);
  background: var(--color-bg);
  border: 1px solid var(--color-border);
  border-radius: var(--radius-md);
  color: var(--color-text);
  font-size: var(--text-base);
}
</style>
