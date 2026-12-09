// The plugin, wired to whatever runs it: main.ts passes Elgato's SDK, tests
// pass a fake.
import { nowPlaying } from "./actions/now-playing";
import { pauseResume } from "./actions/pause-resume";
import { playSound } from "./actions/play-sound";
import { skip } from "./actions/skip";
import { stopSounds } from "./actions/stop-sounds";
import { volumeDown, volumeUp } from "./actions/volume";
import type { Clock } from "./clock";
import { registerKeyAction, type KeyAction } from "./key-action";
import { Live } from "./live";
import { Session } from "./session";
import type { JsonObject, StreamDeck } from "./streamdeck";

export type PluginOptions = { clock: Clock; fetch?: typeof fetch };

export type Plugin = {
  session: Session;
  live: Live;
  /** Closes the WebSocket and stops every wait, as the tests need. */
  stop(): void;
};

/**
 * Registers the plugin's actions with deck and reads its global settings.
 * Actions are registered before the returned promise waits on anything, as
 * Elgato's SDK wants them registered before it connects.
 */
export async function startPlugin(deck: StreamDeck, opts: PluginOptions): Promise<Plugin> {
  const session = new Session(deck, opts);
  const live = new Live(session, opts.clock);
  const register = <S extends JsonObject>(action: KeyAction<S>) =>
    registerKeyAction(deck, session, opts.clock, action);
  register(playSound);
  register(stopSounds);
  register(skip(live));
  register(volumeUp(live));
  register(volumeDown(live));
  const shown = [register(pauseResume(live)), register(nowPlaying(live))];
  live.onUpdate(() => {
    for (const keys of shown) void keys.refresh();
  });
  live.start();
  await session.load();
  return { session, live, stop: () => live.stop() };
}
