import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import DashboardView from '@/views/DashboardView.vue'
import ComingSoonView from '@/views/ComingSoonView.vue'
import NotFoundView from '@/views/NotFoundView.vue'
import ServerView from '@/views/ServerView.vue'

export const routes: RouteRecordRaw[] = [
  { path: '/', name: 'dashboard', component: DashboardView },
  { path: '/servers/new', name: 'server-new', component: ComingSoonView, props: { titleKey: 'actions.create', milestone: 'J1' } },
  { path: '/servers/:id', name: 'server', component: ServerView, props: true },
  { path: '/servers/:id/:section', name: 'server-section', component: ServerView, props: true },
  { path: '/backups', name: 'backups', component: ComingSoonView, props: { titleKey: 'nav.backups', milestone: 'J3' } },
  { path: '/journal', name: 'journal', component: ComingSoonView, props: { titleKey: 'nav.journal', milestone: 'J3' } },
  { path: '/settings', name: 'settings', component: ComingSoonView, props: { titleKey: 'nav.settings', milestone: 'J5' } },
  { path: '/:pathMatch(.*)*', name: 'not-found', component: NotFoundView },
]

const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes,
  scrollBehavior: () => ({ top: 0 }),
})

export default router
