<script setup lang="ts">
defineProps<{
  label?: string
  type?: string
  placeholder?: string
  autocomplete?: string
  error?: string
  disabled?: boolean
}>()

const model = defineModel<string | number>({ default: '' })
</script>

<template>
  <label class="ui-input">
    <span v-if="label" class="ui-input__label">{{ label }}</span>
    <input
      v-model="model"
      class="ui-input__field"
      :class="{ 'ui-input__field--error': error }"
      :type="type ?? 'text'"
      :placeholder="placeholder"
      :autocomplete="autocomplete"
      :disabled="disabled"
    />
    <span v-if="error" class="ui-input__error">{{ error }}</span>
  </label>
</template>

<style scoped>
.ui-input {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}

.ui-input__label {
  font-size: var(--text-sm);
  color: var(--color-text-muted);
}

.ui-input__field {
  padding: var(--space-2) var(--space-3);
  background: var(--color-bg);
  border: 1px solid var(--color-border);
  border-radius: var(--radius-md);
  color: var(--color-text);
  font-size: var(--text-base);
}

.ui-input__field:focus {
  outline: none;
  border-color: var(--color-primary);
}

.ui-input__field--error {
  border-color: var(--color-danger);
}

.ui-input__error {
  font-size: var(--text-sm);
  color: var(--color-danger);
}
</style>
