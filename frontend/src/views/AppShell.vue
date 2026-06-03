<script setup lang="ts">
import { computed, onMounted, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/useAuthStore'
import { start, syncStatus } from '@/sync/engine'
import UiBadge from '@/components/ui/UiBadge.vue'
import UiButton from '@/components/ui/UiButton.vue'

const auth = useAuthStore()
const router = useRouter()

let stopSync: (() => void) | null = null

const statusVariant = computed(() => {
  switch (syncStatus.value) {
    case 'idle':
      return 'success'
    case 'syncing':
      return 'neutral'
    case 'offline':
      return 'warning'
    default:
      return 'danger'
  }
})

async function onLogout() {
  await auth.logout()
  await router.push('/login')
}

onMounted(() => {
  stopSync = start()
})

onUnmounted(() => {
  stopSync?.()
})
</script>

<template>
  <div class="shell">
    <header class="shell__bar">
      <span class="shell__brand">FMS</span>
      <nav class="shell__nav">
        <RouterLink to="/">Dashboard</RouterLink>
        <RouterLink to="/products">Products</RouterLink>
      </nav>
      <div class="shell__right">
        <UiBadge :variant="statusVariant">{{ syncStatus }}</UiBadge>
        <span class="shell__user">{{ auth.user?.email }}</span>
        <UiButton variant="ghost" @click="onLogout">Sign out</UiButton>
      </div>
    </header>
    <main class="shell__main">
      <RouterView />
    </main>
  </div>
</template>

<style scoped>
.shell {
  display: flex;
  flex-direction: column;
  min-height: 100vh;
}

.shell__bar {
  display: flex;
  align-items: center;
  gap: var(--space-5);
  padding: var(--space-3) var(--space-5);
  background: var(--color-surface);
  border-bottom: 1px solid var(--color-border);
}

.shell__brand {
  font-weight: 700;
  font-size: var(--text-lg);
}

.shell__nav {
  display: flex;
  gap: var(--space-4);
}

.shell__right {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: var(--space-3);
}

.shell__user {
  font-size: var(--text-sm);
  color: var(--color-text-muted);
}

.shell__main {
  flex: 1;
  padding: var(--space-5);
}
</style>
