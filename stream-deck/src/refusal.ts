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

/**
 * The Host's refusal codes the key can name in a word or two
 * (docs/companion-app-api.md, Errors). Any other refusal is "Refused".
 */
const codeTitles = new Map<string, string>([
  ["not-where-i-am", "Not in a\nchannel"],
  ["not-in-that-channel", "Not in\nits\nchannel"],
  ["instance-offline", "Offline"],
  ["nothing-playing", "Nothing\nplays"],
  ["nothing-paused", "Not\npaused"],
  ["feature-off", "Off"],
]);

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
  if (e.code === "sound-cooldown") {
    return { reason: e.message, title: e.retryAfter ? `Wait\n${e.retryAfter} s` : "Wait" };
  }
  const title = e.code === null ? undefined : codeTitles.get(e.code);
  if (title) return { reason: e.message, title };
  switch (e.status) {
    case 0:
      return { reason: e.message, title: "No\nHost" };
    case 403:
      return { reason: e.message, title: "Not\nallowed" };
    case 404:
      return { reason: e.message, title: "Not\nfound" };
    case 409:
    case 429:
      return { reason: e.message, title: "Refused" };
  }
  return { reason: e.message, title: "Error" };
}
