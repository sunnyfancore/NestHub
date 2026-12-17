import { createRouter, createWebHistory, type RouteLocationNormalized } from 'vue-router'
import { prefetchPortal } from '@/composables/usePortalResource'
import { AUTH_TOKEN_KEY, useAuthStore } from '@/stores/auth'
import { applySurface, resolveInitialTheme } from '@/themes/boot'
import { loadThemeSkin, type SurfaceName } from '@/themes/registry'

function resolveSurface(to: RouteLocationNormalized): SurfaceName {
  if (to.path.startsWith('/admin')) return 'admin'
  if (to.path.startsWith('/share/')) return 'share'
  if (to.name === 'portal' || to.path === '/') return 'portal'
  return 'auth'
}

const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/share/:code', name: 'share', component: () => import('@/views/ShareView.vue'), meta: { public: true } },
    {
      path: '/:pathMatch(.*)*',
      name: 'not-found',
      component: () => import('@/views/NotFoundView.vue'),
      meta: { public: true },
    },
    {
      path: '/',
      name: 'portal',
      component: () => {
        const preview = new URLSearchParams(window.location.search).get('preview')
        const initialTheme = document.documentElement.dataset.portalTheme || resolveInitialTheme(preview)
        void prefetchPortal()
        return Promise.all([
          import('@/views/PortalView.vue'),
          loadThemeSkin(initialTheme),
        ]).then(([mod]) => mod)
      },
    },
    {
      path: '/login',
      name: 'login',
      component: () => import('@/views/LoginView.vue'),
      meta: {
        public: true,
      },
    },
    {
      path: '/reset-password',
      name: 'reset-password',
      component: () => import('@/views/ResetPasswordView.vue'),
      meta: {
        public: true,
      },
    },
    {
      path: '/reset-password/confirm',
      name: 'confirm-reset-password',
      component: () => import('@/views/ConfirmResetPasswordView.vue'),
      meta: {
        public: true,
      },
    },
    {
      path: '/admin',
      component: () => import('@/layouts/admin/AdminLayout.vue'),
      meta: {
        requiresAuth: true,
      },
      children: [
        {
          path: '',
          name: 'admin-dashboard',
          component: () => import('@/views/admin/AdminDashboardView.vue'),
        },
        {
          path: 'categories',
          name: 'admin-categories',
          component: () => import('@/views/admin/AdminCategoriesView.vue'),
        },
        {
          path: 'links',
          name: 'admin-links',
          component: () => import('@/views/admin/AdminLinksView.vue'),
        },
        {
          path: 'import',
          name: 'admin-import',
          component: () => import('@/views/admin/AdminImportView.vue'),
        },
        {
          path: 'site',
          name: 'admin-site',
          component: () => import('@/views/admin/AdminSiteView.vue'),
        },
        {
          path: 'themes',
          name: 'admin-themes',
          component: () => import('@/views/admin/AdminThemesView.vue'),
        },
        {
          path: 'share',
          name: 'admin-share',
          component: () => import('@/views/admin/AdminShareView.vue'),
        },
        {
          path: 'trash',
          name: 'admin-trash',
          component: () => import('@/views/admin/AdminTrashView.vue'),
        },
        {
          path: 'submissions',
          name: 'admin-submissions',
          component: () => import('@/views/admin/AdminSubmissionsView.vue'),
        },
        {
          path: 'transition',
          name: 'admin-transition',
          component: () => import('@/views/admin/AdminTransitionView.vue'),
        },
        {
          path: 'backup',
          name: 'admin-backup',
          component: () => import('@/views/admin/AdminBackupView.vue'),
        },
        {
          path: 'api',
          name: 'admin-api',
          component: () => import('@/views/admin/AdminApiView.vue'),
        },
        {
          path: 'tenants',
          name: 'admin-tenants',
          component: () => import('@/views/admin/AdminTenantsView.vue'),
        },
        {
          path: 'security',
          name: 'admin-security',
          component: () => import('@/views/admin/AdminSecurityView.vue'),
        },
        {
          path: 'updates',
          name: 'admin-updates',
          component: () => import('@/views/admin/AdminUpdatesView.vue'),
        },
        {
          path: 'public-dashboard',
          name: 'admin-public-dashboard',
          component: () => import('@/views/admin/AdminDashboardView.vue'),
          meta: { targetTenantId: '00000000-0000-0000-0000-000000000001' },
        },
        {
          path: 'public-categories',
          name: 'admin-public-categories',
          component: () => import('@/views/admin/AdminCategoriesView.vue'),
          meta: { targetTenantId: '00000000-0000-0000-0000-000000000001' },
        },
        {
          path: 'public-links',
          name: 'admin-public-links',
          component: () => import('@/views/admin/AdminLinksView.vue'),
          meta: { targetTenantId: '00000000-0000-0000-0000-000000000001' },
        },
        {
          path: 'public-site',
          name: 'admin-public-site',
          component: () => import('@/views/admin/AdminSiteView.vue'),
          meta: { targetTenantId: '00000000-0000-0000-0000-000000000001' },
        },
        {
          path: 'public-trash',
          name: 'admin-public-trash',
          component: () => import('@/views/admin/AdminTrashView.vue'),
          meta: { targetTenantId: '00000000-0000-0000-0000-000000000001' },
        },
        {
          path: 'public-submissions',
          name: 'admin-public-submissions',
          component: () => import('@/views/admin/AdminSubmissionsView.vue'),
          meta: { targetTenantId: '00000000-0000-0000-0000-000000000001' },
        },
        {
          path: 'public-themes',
          name: 'admin-public-themes',
          component: () => import('@/views/admin/AdminThemesView.vue'),
          meta: { targetTenantId: '00000000-0000-0000-0000-000000000001' },
        },
        {
          path: 'public-transition',
          name: 'admin-public-transition',
          component: () => import('@/views/admin/AdminTransitionView.vue'),
          meta: { targetTenantId: '00000000-0000-0000-0000-000000000001' },
        },
        {
          path: 'public-import',
          name: 'admin-public-import',
          component: () => import('@/views/admin/AdminImportView.vue'),
          meta: { targetTenantId: '00000000-0000-0000-0000-000000000001' },
        },
      ],
    },
  ],
})

router.beforeEach((to) => {
  const isAuthenticated = Boolean(localStorage.getItem(AUTH_TOKEN_KEY))

  if (to.meta.requiresAuth && !isAuthenticated) {
    return { name: 'login', query: { redirect: to.fullPath } }
  }

  if (to.name === 'login' && isAuthenticated) {
    return { name: 'portal' }
  }

  if (!to.path.startsWith('/share/')) {
    const authStore = useAuthStore()
    if (isAuthenticated && !authStore.token && !authStore.isRestoring) {
      void authStore.restore()
    }
  }

  return true
})

router.afterEach((to) => {
  const surface = resolveSurface(to)
  if (surface !== 'portal') {
    delete document.documentElement.dataset.portalTheme
    delete document.documentElement.dataset.portalNav
  }
  applySurface(surface)
})

export { router }
