// The Feature switches as the web UI knows them from /about: what is off is
// hidden, with the reason the server gives. Pure, so it is tested on its
// own.

/** The Feature switches, by the key the API names them. */
export type FeatureKey =
    | "password-reset"
  | "egress"
  | "streaming"
  | "downloads"
  | "soundboard"
  | "companion-apps";

/** A Feature switch as /about tells of it. */
export type SwitchState = {
  on: boolean;
  /** What it turns on and off, such as "streaming links". */
  name: string;
  /** Why what it covers isn't offered while off. */
  reason: string;
  /** Whether its environment variable forces it, so no one can change it in the web UI. */
  forced: boolean;
};

/** Every Feature switch by key; one not listed, as before /about answers, counts as on. */
export type Features = Partial<Record<FeatureKey, SwitchState>>;

/** Whether the Feature switch key is on. */
export const isOn = (features: Features, key: FeatureKey) =>
  features[key]?.on !== false;

/** The names of the switches among keys that are off, in order. */
export const offNames = (features: Features, keys: FeatureKey[]) =>
  keys.flatMap((k) => (isOn(features, k) ? [] : [features[k]?.name ?? k]));
