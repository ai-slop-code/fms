import { createRouter, createWebHistory } from 'vue-router'
import { useAuthStore } from '@/stores/useAuthStore'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    {
      path: '/login',
      name: 'login',
      component: () => import('@/views/Auth/LoginView.vue'),
      meta: { public: true },
    },
    {
      path: '/register',
      name: 'register',
      component: () => import('@/views/Auth/RegisterView.vue'),
      meta: { public: true },
    },
    {
      path: '/',
      component: () => import('@/views/AppShell.vue'),
      children: [
        {
          path: '',
          name: 'dashboard',
          component: () => import('@/views/DashboardView.vue'),
        },
        {
          path: 'products',
          name: 'products',
          component: () => import('@/views/Products/ProductsListView.vue'),
        },
        {
          path: 'products/:uuid',
          name: 'product-ledger',
          component: () => import('@/views/Products/ProductLedgerView.vue'),
        },
        {
          path: 'loans/:uuid',
          name: 'loan-detail',
          component: () => import('@/views/Loans/LoanDetailView.vue'),
        },
        {
          path: 'savings/:uuid',
          name: 'savings-detail',
          component: () => import('@/views/Savings/SavingsDetailView.vue'),
        },
      ],
    },
  ],
})

// Auth guard (spec §5): restore the session once on boot, then gate routes.
router.beforeEach(async (to) => {
  const auth = useAuthStore()
  if (auth.status === 'unknown') {
    await auth.fetchMe()
  }

  const authed = auth.status === 'authenticated'
  if (!to.meta.public && !authed) {
    return { name: 'login', query: { redirect: to.fullPath } }
  }
  if (to.meta.public && authed) {
    return { name: 'dashboard' }
  }
  return true
})

export default router
