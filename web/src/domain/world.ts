import type { ConfigField } from '@/api/config'

/**
 * Options of the world generated at the first start (server.properties keys,
 * as in the backend's schema). Fixed once the world exists.
 */
export const WORLD_FIELDS: ConfigField[] = [
  { key: 'hardcore', type: 'bool', default: 'false', category: 'gameplay', advanced: false },
  { key: 'level-seed', type: 'string', default: '', category: 'world', advanced: false },
  {
    key: 'level-type',
    type: 'enum',
    default: 'minecraft:normal',
    category: 'world',
    advanced: false,
    values: ['minecraft:normal', 'minecraft:flat', 'minecraft:large_biomes', 'minecraft:amplified', 'minecraft:single_biome_surface'],
  },
  { key: 'generate-structures', type: 'bool', default: 'true', category: 'world', advanced: false },
]

/** The options that differ from Minecraft's defaults (seed trimmed). */
export function worldChanges(values: Record<string, string>): Record<string, string> {
  const out: Record<string, string> = {}
  for (const f of WORLD_FIELDS) {
    const v = (values[f.key] ?? f.default).trim()
    if (v !== f.default) out[f.key] = v
  }
  return out
}
