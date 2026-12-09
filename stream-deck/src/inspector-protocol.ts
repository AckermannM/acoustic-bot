// The messages between the plugin and a key's property inspector. The plugin
// owns all state; the inspector renders the last InspectorState it got and
// sends the User's requests back. Key settings themselves are written by the
// inspector with the app's own setSettings, which the plugin hears as
// settingsChanged.

/** Where the plugin stands with the Host. */
export type PairingView =
  /** No token. reason says why, e.g. the Host revoked the last one. */
  | { state: "unpaired"; host: string; reason: string | null }
  /** Asking the Host for a code. */
  | { state: "asking"; host: string }
  /** Waiting for the User to approve userCode at verificationUrl. */
  | { state: "waiting"; host: string; userCode: string; verificationUrl: string }
  | { state: "paired"; host: string };

/** A list the inspector offers, or why it couldn't be had. */
export type Choices = { items: { id: number; name: string }[]; error: string | null };

/** Everything a key's inspector shows. */
export type InspectorState = {
  type: "state";
  pairing: PairingView;
  /** Why the key's last press failed, or null. */
  refusal: string | null;
  /** The Host's Sounds, for actions that pick one. */
  sounds?: Choices;
  /** The Instances the app may use, for actions that target one. */
  instances?: Choices;
};

/** What an inspector asks of the plugin. */
export type InspectorRequest =
  /** Send the state again (the inspector just connected). */
  | { type: "refresh" }
  /** Pair with the Host at this URL, as typed. */
  | { type: "pair"; host: string }
  /** Forget the token. */
  | { type: "unpair" };

export function isInspectorRequest(m: unknown): m is InspectorRequest {
  if (typeof m !== "object" || m === null) return false;
  const r = m as { type?: unknown; host?: unknown };
  switch (r.type) {
    case "refresh":
    case "unpair":
      return true;
    case "pair":
      return typeof r.host === "string";
  }
  return false;
}
