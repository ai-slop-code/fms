<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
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
    await auth.register({ email: form.value.email, password: form.value.password })
    resetForm()
    await router.push('/')
  } catch (e) {
    error(e instanceof Error ? e.message : 'Failed to register')
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div class="auth">
    <UiCard title="Create account" class="auth__card">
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
          autocomplete="new-password"
        />
        <UiButton type="submit" block :loading="submitting">Create account</UiButton>
      </form>
      <template #footer>
        <span class="auth__alt">
          Already registered? <RouterLink to="/login">Sign in</RouterLink>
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
