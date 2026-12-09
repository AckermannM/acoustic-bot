// The plugin, wired to whatever runs it: main.ts passes Elgato's SDK, tests
// pass a fake.
import { playSound } from "./actions/play-sound";
import type { Clock } from "./clock";
import { registerKeyAction } from "./key-action";
import { Session } from "./session";
import type { StreamDeck } from "./streamdeck";

export type PluginOptions = { clock: Clock; fetch?: typeof fetch };

/**
 * Registers the plugin's actions with deck and reads its global settings.
 * Actions are registered before the returned promise waits on anything, as
 * Elgato's SDK wants them registered before it connects.
 */
export async function startPlugin(deck: StreamDeck, opts: PluginOptions): Promise<Session> {
  const session = new Session(deck, opts);
  registerKeyAction(deck, session, opts.clock, playSound);
  await session.load();
  return session;
}
