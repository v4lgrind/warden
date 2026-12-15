import type { InstalledMod, ModEntry } from '@/api/mods'

/** A requested mod, pinned; override what the test is about. */
export const entry = (over: Partial<ModEntry> = {}): ModEntry => ({
  id: 1, source: 'modrinth', ref: 'sodium:sod-1', label: 'Sodium', pageUrl: '', fixed: false, enabled: true,
  addedAt: '2026-12-01T09:00:00Z', kind: 'entry', projectId: 'AANobbMI', versionId: 'sod-1', versionLabel: '0.9.1',
  versionType: 'release', fileName: 'sodium-0.9.1.jar', incompatibleFor: '', update: null, requiredBy: null, ...over,
})

/** A jar found in the mods folder. */
export const jar = (over: Partial<InstalledMod> = {}): InstalledMod => ({
  file: 'x.jar', enabled: true, origin: 'manual', dependencyOf: [], unreadable: false, hasIcon: false,
  loader: 'fabric', id: '', name: '', version: '', description: '', authors: null, homepage: '', depends: null,
  project: null, pinDiffers: false, ...over,
})
