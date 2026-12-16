import { fetchingText, waitingText } from "./link-jobs";

/**
 * Why the item an Instance plays has no audio yet: its audio is being
 * fetched (a Stream) or downloaded into the Library (a pending item), or it
 * waits for one of its requester's Egresses, named by egress, to come
 * online. Its position holds still meanwhile.
 */
export type Buffering = {
  reason: "fetching" | "downloading" | "waiting-for-egress";
  egress?: string;
};

/** What the player bar says while the item titled title buffers, in a Link job's words. */
export function bufferingText(b: Buffering, title: string): string {
  switch (b.reason) {
    case "waiting-for-egress":
      return waitingText(b.egress);
    case "downloading":
      return `Downloading ${title} …`;
    default:
      return fetchingText(title);
  }
}
