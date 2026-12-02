import { Archive, Server, ScrollText, Settings } from 'lucide-vue-next'

export const navItems = [
  { to: '/', key: 'nav.servers', icon: Server, exact: true },
  { to: '/backups', key: 'nav.backups', icon: Archive, exact: false },
  { to: '/journal', key: 'nav.journal', icon: ScrollText, exact: false },
  { to: '/settings', key: 'nav.settings', icon: Settings, exact: false },
] as const
