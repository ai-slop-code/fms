<script setup lang="ts">
import UiCard from '@/components/ui/UiCard.vue'
import UiEmptyState from '@/components/ui/UiEmptyState.vue'
</script>

<template>
  <UiCard title="Dashboard">
    <UiEmptyState
      title="Your financial overview will live here"
      message="Products, balances and the transaction ledger arrive in upcoming features."
    />
  </UiCard>
</template>
