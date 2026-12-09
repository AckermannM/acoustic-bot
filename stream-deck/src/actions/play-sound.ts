// The Play Sound key: plays one of the Host's Sounds where the User is, or on
// a pinned Instance. Its title is the Sound's name; its image is whatever the
// User set in the app.
import type { KeyAction, KeyContext } from "../key-action";
import { pluginUuid } from "../plugin-uuid";
import { KeyRefusal } from "../refusal";
import type { JsonObject } from "../streamdeck";
import { choices } from "./target";

export const playSoundAction = `${pluginUuid}.play-sound`;

export type PlaySoundSettings = {
  /** The Sound, with its name kept for the title, or null before one is picked. */
  sound: { id: number; name: string } | null;
  /** The pinned Instance's ID, or null for "where I am". */
  instance: number | null;
};

export const playSound: KeyAction<PlaySoundSettings> = {
  uuid: playSoundAction,

  settings(stored: JsonObject): PlaySoundSettings {
    const s = stored.sound as { id?: unknown; name?: unknown } | null | undefined;
    const sound =
      s && typeof s === "object" && typeof s.id === "number"
        ? { id: s.id, name: typeof s.name === "string" ? s.name : "" }
        : null;
    const instance = typeof stored.instance === "number" ? stored.instance : null;
    return { sound, instance };
  },

  title: (settings) => settings.sound?.name ?? "",

  async press({ settings, session }) {
    const sound = settings.sound;
    if (!sound) throw new KeyRefusal("Pick the Sound this key plays in its settings.", "Pick a\nSound");
    await session.call((api) => api.playSound(sound.id, settings.instance));
  },

  async inspector(ctx: KeyContext<PlaySoundSettings>) {
    const [sounds, instances] = await Promise.all([
      choices(ctx.session, (api) => api.sounds()),
      choices(ctx.session, (api) => api.instances()),
    ]);
    // Follow a rename on the Host into the key's title.
    const picked = ctx.settings.sound;
    const now = picked && sounds.items.find((s) => s.id === picked.id);
    if (picked && now && now.name !== picked.name) {
      await ctx.setSettings({ ...ctx.settings, sound: { id: now.id, name: now.name } });
    }
    return { sounds, instances };
  },
};
