// Shaped like GET /api/servers/:id/config (a subset of the real schema).
export const configFixture = {
  missing: false,
  worldExists: false,
  unknown: ['my-plugin-flag'],
  values: {
    difficulty: 'easy',
    'max-players': '20',
    'online-mode': 'true',
    motd: '§aBienvenue',
    'server-port': '25565',
    'entity-broadcast-range-percentage': '100',
    'level-seed': '',
    'my-plugin-flag': 'on',
  } as Record<string, string>,
  fields: [
    { key: 'difficulty', type: 'enum', default: 'easy', category: 'gameplay', advanced: false, values: ['peaceful', 'easy', 'normal', 'hard'] },
    { key: 'max-players', type: 'int', default: '20', category: 'players', advanced: false, min: 0, max: 2147483647 },
    { key: 'online-mode', type: 'bool', default: 'true', category: 'players', advanced: false },
    { key: 'motd', type: 'string', default: 'A Minecraft Server', category: 'display', advanced: false },
    { key: 'level-seed', type: 'string', default: '', category: 'world', advanced: false, worldgen: true },
    { key: 'server-port', type: 'int', default: '25565', category: 'network', advanced: true, managed: true, min: 1, max: 65534 },
    { key: 'entity-broadcast-range-percentage', type: 'int', default: '100', category: 'performance', advanced: true, min: 10, max: 1000 },
    { key: 'management-server-secret', type: 'string', default: '', category: 'management', advanced: true, secret: true },
  ],
}

export const paperFixture = {
  values: { 'bukkit.yml:spawn-limits.monsters': '70', 'config/paper-world-defaults.yml:anticheat.anti-xray.enabled': 'false' } as Record<string, string>,
  fields: [
    { key: 'bukkit.yml:spawn-limits.monsters', type: 'int', default: '', category: 'spawning', advanced: false, min: 0, max: 500 },
    { key: 'config/paper-world-defaults.yml:anticheat.anti-xray.enabled', type: 'bool', default: '', category: 'gameplay', advanced: false },
  ],
}
