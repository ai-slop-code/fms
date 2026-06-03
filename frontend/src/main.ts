import { createApp } from 'vue'
import { createPinia } from 'pinia'

import '@/assets/tokens.css'
import App from '@/App.vue'
import router from '@/router'
import { setUnauthorizedHandler } from '@/api/http'
import { useAuthStore } from '@/stores/useAuthStore'
import { triggerAfterWrite } from '@/sync/engine'
import { registerDomainProjectors } from '@/sync/projectors'
import { registerPwa } from '@/sw/register'

const app = createApp(App)
const pinia = createPinia()

app.use(pinia)
app.use(router)

// Wire the product/transaction projectors so pulled ops hydrate Dexie and
// rejected optimistic writes roll back (05-products-and-ledger §6.2).
registerDomainProjectors()

// 401 from any request clears the session and bounces to the login route
// (spec §3). Wired after Pinia is installed so the store is available.
setUnauthorizedHandler(() => {
  const auth = useAuthStore()
  auth.clear()
  if (router.currentRoute.value.name !== 'login') {
    void router.push({ name: 'login' })
  }
})

// Background-sync nudge from the service worker (spec §7).
if ('serviceWorker' in navigator) {
  navigator.serviceWorker.addEventListener('message', (event) => {
    if (event.data?.type === 'SYNC_NOW') {
      triggerAfterWrite()
    }
  })
}

app.mount('#app')

registerPwa()
