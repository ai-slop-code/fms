<script setup lang="ts">
import { ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/useAuthStore'
import { useToast } from '@/composables/useToast'
import UiButton from '@/components/ui/UiButton.vue'
import UiCard from '@/components/ui/UiCard.vue'
import UiInput from '@/components/ui/UiInput.vue'

interface FormState {
  email: string
  password: string
}

const auth = useAuthStore()
const router = useRouter()
const route = useRoute()
const { error } = useToast()

const form = ref<FormState>({ email: '', password: '' })
const fieldError = ref('')
const submitting = ref(false)

function resetForm() {
  form.value = { email: '', password: '' }
}

async function onSubmit() {
  fieldError.value = ''
  if (!form.value.email || !form.value.password) {
    fieldError.value = 'Email and password are required'
    return
  }

  submitting.value = true
  try {
    await auth.login({ email: form.value.email, password: form.value.password })
    resetForm()
    const redirect = typeof route.query.redirect === 'string' ? route.query.redirect : '/'
    await router.push(redirect)
  } catch (e) {
    error(e instanceof Error ? e.message : 'Failed to sign in')
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div class="auth">
    <UiCard title="Sign in" class="auth__card">
      <form class="auth__form" @submit.prevent="onSubmit">
        <UiInput
          v-model="form.email"
          label="Email"
          type="email"
          autocomplete="username"
          :error="fieldError"
        />
        <UiInput
          v-model="form.password"
          label="Password"
          type="password"
          autocomplete="current-password"
        />
        <UiButton type="submit" block :loading="submitting">Sign in</UiButton>
      </form>
      <template #footer>
        <span class="auth__alt">
          No account? <RouterLink to="/register">Create one</RouterLink>
        </span>
      </template>
    </UiCard>
  </div>
</template>

<style scoped>
.auth {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 100vh;
  padding: var(--space-4);
}

.auth__card {
  width: 100%;
  max-width: 380px;
}

.auth__form {
  display: flex;
  flex-direction: column;
  gap: var(--space-4);
}

.auth__alt {
  font-size: var(--text-sm);
  color: var(--color-text-muted);
}
</style>
