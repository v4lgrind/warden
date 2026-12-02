import type { ServerSummary } from '@/domain/server'

// Demonstration console output, shaped like a real Paper/NeoForge log.
export function demoConsole(s: ServerSummary): string[] {
  if (s.state === 'crashed') {
    return [
      '[09:57:41 INFO]: Loading 214 mods',
      '[09:57:52 INFO]: Preparing level "world"',
      '[09:57:58 ERROR]: Encountered an unexpected exception',
      `[09:57:58 ERROR]: ${s.crash?.reason ?? 'Unknown error'}`,
      '[09:57:58 ERROR]:   at com.simibubi.create.content.kinetics.KineticNetwork.add',
      '[09:57:58 ERROR]:   at net.neoforged.fml.ModLoader.dispatch',
      '[09:57:59 INFO]: Stopping server',
      '[09:57:59 INFO]: Saving worlds',
    ]
  }
  return [
    '[18:02:11 INFO]: Done (4.812s)! For help, type "help"',
    '[18:40:03 INFO]: Alex joined the game',
    '[18:40:09 INFO]: <Alex> salut tout le monde',
    '[19:12:44 INFO]: Steve has made the advancement [Diamonds!]',
    '[19:30:00 INFO]: Saving the game (this may take a moment!)',
    '[19:30:01 INFO]: Saved the game',
    '[20:05:17 INFO]: Noor joined the game',
    `[20:05:20 INFO]: There are ${s.players.online} of a max of ${s.players.max} players online`,
  ]
}
