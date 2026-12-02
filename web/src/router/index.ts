import { createRouter, createWebHistory, type Router, type RouteRecordRaw } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { apiEvents } from '@/api/client'
import LoginView from '@/views/LoginView.vue'
import SetupView from '@/views/SetupView.vue'
import DashboardView from '@/views/DashboardView.vue'
import ComingSoonView from '@/views/ComingSoonView.vue'
import NotFoundView from '@/views/NotFoundView.vue'
import ServerView from '@/views/ServerView.vue'
import CreateServerView from '@/views/CreateServerView.vue'

export const routes: RouteRecordRaw[] = [
  { path: '/setup', name: 'setup', component: SetupView, meta: { bare: true, public: true } },
  { path: '/login', name: 'login', component: LoginView, meta: { bare: true, public: true } },
  { path: '/', name: 'dashboard', component: DashboardView },
  { path: '/servers/new', name: 'server-new', component: CreateServerView },
  { path: '/servers/:id', name: 'server', component: ServerView, props: true },
  { path: '/servers/:id/:section', name: 'server-section', component: ServerView, props: true },
  { path: '/backups', name: 'backups', component: ComingSoonView, props: { titleKey: 'nav.backups', milestone: 'J3' } },
  { path: '/journal', name: 'journal', component: ComingSoonView, props: { titleKey: 'nav.journal', milestone: 'J3' } },
  { path: '/settings', name: 'settings', component: ComingSoonView, props: { titleKey: 'nav.settings', milestone: 'J5' } },
  { path: '/:pathMatch(.*)*', name: 'not-found', component: NotFoundView },
]

/** Sends visitors to setup or login as needed, and back to where they were going after. */
export function installGuards(router: Router): void {
  router.beforeEach(async (to) => {
    const auth = useAuthStore()
    if (auth.status === 'unknown') await auth.boot()
    if (auth.status === 'setup') return to.name === 'setup' ? true : { name: 'setup' }
    if (to.name === 'setup') return { path: '/' }
    if (auth.status === 'anonymous' && !to.meta.public) {
      return { name: 'login', query: to.fullPath === '/' ? {} : { next: to.fullPath } }
    }
    if (auth.status === 'authenticated' && to.name === 'login') return { path: '/' }
    return true
  })
  apiEvents.addEventListener('unauthenticated', () => {
    const auth = useAuthStore()
    if (auth.status !== 'authenticated') return
    auth.signedOut()
    const current = router.currentRoute.value
    void router.push({ name: 'login', query: current.meta.public ? {} : { next: current.fullPath } })
  })
}

const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes,
  scrollBehavior: () => ({ top: 0 }),
})

installGuards(router)

export default router
