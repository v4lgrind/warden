import type { WardenSettings } from '@/api/wardenSettings'

export function fixtureSettings(over: Partial<WardenSettings> = {}): WardenSettings {
  return {
    values: {
      'server.public_url': 'https://warden.example.org',
      'ports.min': 25565,
      'ports.max': 25600,
      'journal.retention_days': 30,
      'oidc.enabled': true,
      'oidc.issuer': 'https://id.example.org',
      'oidc.client_id': 'warden',
      'oidc.client_secret': '',
      'oidc.display_name': 'Pocket ID',
      'notifications.language': 'fr',
      'notifications.destinations': [
        { id: 'amis', name: 'Discord des amis', type: 'discord', url: '', topic: '', token: '', secret: '', events: ['crash', 'gave_up'] },
      ],
      'defaults.memory_mb.vanilla': 2048,
      'defaults.memory_mb.paper': 2048,
      'defaults.memory_mb.fabric': 3072,
      'defaults.memory_mb.neoforge': 4096,
      'defaults.memory_mb.modpack': 6144,
      'curseforge.api_key': '',
    },
    locked: {},
    secrets: { 'oidc.client_secret': true, 'notifications.destinations.amis.url': true },
    restartRequired: false,
    configError: null,
    oidc: { redirectUrl: 'https://warden.example.org/api/auth/oidc/callback', linked: null, subjectFromFile: false },
    ...over,
  }
}
