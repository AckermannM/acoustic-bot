// What a key shows when a press fails: the full sentence for the property
// inspector, and a few words for the key's title.
import { ApiError } from "./api";
import { NotPaired, revokedReason } from "./session";

export type Refusal = {
  /** The sentence for the inspector, as the Host said it where it did. */
  reason: string;
  /** A short title for the key itself: about 7 characters a line. */
  title: string;
};

/** The Host's 409 sentences the key can name in a word or two. */
const conflictTitles: [RegExp, string][] = [
  [/^You aren't in a channel with an Instance/, "Not in a\nchannel"],
  [/^The Instance isn't connected\./, "Offline"],
  [/^Nothing is playing\./, "Nothing\nplays"],
  [/^Nothing is paused\./, "Not\npaused"],
  // A Feature switch: "An Owner turned off … in Host settings." or
  // "ACOUSTIC_BOT_… turns off … on this Host."
  [/ turn(?:ed|s) off /, "Off"],
];

/** A refusal a key raises itself, before calling the Host. */
export class KeyRefusal extends Error {
  constructor(
    reason: string,
    readonly title: string,
  ) {
    super(reason);
    this.name = "KeyRefusal";
  }
}

/** The refusal to show for an error a press threw. */
export function refusalFor(e: unknown): Refusal {
  if (e instanceof KeyRefusal) return { reason: e.message, title: e.title };
  if (e instanceof NotPaired) {
    return { reason: e.message, title: e.message === revokedReason ? "Pair\nagain" : "Not\npaired" };
  }
  if (!(e instanceof ApiError)) {
    return { reason: `Something went wrong: ${e instanceof Error ? e.message : String(e)}`, title: "Error" };
  }
  switch (e.status) {
    case 0:
      return { reason: e.message, title: "No\nHost" };
    case 403:
      return { reason: e.message, title: "Not\nallowed" };
    case 404:
      return { reason: e.message, title: "Not\nfound" };
    case 409:
      for (const [pattern, title] of conflictTitles) {
        if (pattern.test(e.message)) return { reason: e.message, title };
      }
      return { reason: e.message, title: "Refused" };
    case 429:
      return { reason: e.message, title: e.retryAfter ? `Wait\n${e.retryAfter} s` : "Wait" };
  }
  return { reason: e.message, title: "Error" };
}
