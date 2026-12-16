// The User's Link jobs as the Host's live events tell of them. The one
// WebSocket belongs to Instances (instances.svelte.ts), which passes the
// jobs' events on here for whoever shows a job's progress, such as the
// Queue page while a link is looked up.
import type { LinkJob, Offer } from "$lib/api";

const listeners = new Set<(job: LinkJob) => void>();

/** Calls f on every phase a Link job of the User enters; returns a function that stops. */
export function onLinkJob(f: (job: LinkJob) => void) {
  listeners.add(f);
  return () => {
    listeners.delete(f);
  };
}

/** Tells every listener that a Link job entered a phase. */
export function linkJobChanged(job: LinkJob) {
  for (const f of listeners) f(job);
}

const items = (n: number) => (n === 1 ? "1 item" : `${n} items`);

/** Whether a job is in one of the phases it ends in. */
export const ended = (job: Pick<LinkJob, "phase">) =>
  job.phase === "done" || job.phase === "failed" || job.phase === "cancelled";

/** The line for waiting for the Egress named egress to come online. */
export const waitingText = (egress = "") => `Waiting for Egress ${egress} …`;

/** The line for fetching the audio of the item titled title. */
export const fetchingText = (title: string) => `Fetching ${title} …`;

/** What a job does now, and why it is slow, in a line; null is a job not heard of yet. */
export function phaseText(job: LinkJob | null): string {
  switch (job?.phase) {
    case "waiting-for-egress":
      return waitingText(job.egress);
    case "fetching":
      return job.item ? fetchingText(job.item) : "Fetching the first item…";
    case "saving":
      return `Saving ${job.playlist}: ${(job.saved ?? 0) + (job.failed ?? 0)} of ${job.total ?? 0}`;
    case "reading":
      if (job.playlist) return `Reading the playlist ${job.playlist} (${items(job.items ?? 0)})…`;
      break;
    case "offered":
      return `Continuing with ${job.playlist} …`;
  }
  return "Reading the link…";
}

/** How a playlist save that ended went, in a toast: its tone and text. */
export function saveSummary(job: LinkJob): { tone: "success" | "error" | "info"; text: string } {
  const name = job.playlist ?? job.link;
  const saved = job.saved ?? 0;
  if (job.phase === "failed") return { tone: "error", text: `Can't save ${name}: ${job.error ?? "it failed"}` };
  if (job.phase === "cancelled") {
    return { tone: "info", text: `Stopped saving ${name}: ${saved === 1 ? "1 item was" : `${saved} items were`} saved` };
  }
  // The reason comes whenever downloading links going off stopped the
  // save, even after its last item.
  const failures =
    (job.failed ? `; ${items(job.failed)} couldn't be downloaded` : "") +
    (job.stopped ? `; ${items(job.stopped)} weren't started` : "") +
    (job.reason ? `. ${job.reason}` : "");
  if (saved === 0) return { tone: "error", text: `Nothing of ${name} was saved${failures}` };
  return { tone: "success", text: `Saved the Playlist ${name} to the Library${failures}` };
}

/** What a playlist offer asks the User to confirm, in a few sentences. */
export function offerText(o: Offer): string {
  const where = o.kind === "save" ? "saved to the Library and queued" : "queued";
  const skipped = o.skipped ?? 0;
  const all = o.count + skipped >= o.items;
  const which = skipped
    ? all
      ? o.count === 1
        ? "The other one"
        : `The other ${o.count}`
      : `The first ${o.count} of the others`
    : o.count === 1
      ? "It"
      : all
        ? `All ${o.count}`
        : `The first ${o.count}`;
  return `${o.playlist} has ${items(o.items)}. ${which} will be ${where}. This may take a few minutes.`;
}

/**
 * What the Link job dialog asks after a link that named a video and its
 * playlist played, queued or saved only the video (titled title): whether
 * to queue the rest of the playlist as its kind did, saving it too after
 * Play & save.
 */
export function wholePlaylist(kind: LinkJob["kind"], title: string): { title: string; description: string; action: string } {
  return {
    title: `${title || "This video"} is part of a playlist`,
    description: kind === "save" ? "Save the rest of it?" : "Queue the rest of it?",
    action: kind === "save" ? "Save playlist" : "Queue playlist",
  };
}

// The jobs some Follower follows, so that two requests for the same link
// never follow the same job.
const followed = new Set<number>();

/**
 * Finds, among the User's Link jobs, the one a request of this page
 * started, and follows it by its ID. A playlist offer names its job's ID,
 * so following its confirmation is exact (follow). A lookup's request
 * learns its job's ID only when it answers, so until then a Follower
 * takes the first running job of its kind for its link that nobody else
 * follows. The User's own lookups of the same link at the same moment,
 * from another tab or from chat, may be taken for each other; nothing
 * else can.
 */
export class Follower {
  /** The job's latest state; null until heard of. */
  job: LinkJob | null = null;
  /** The ID of the job followed; null until known. */
  private id: number | null = null;

  constructor(
    readonly link: string,
    readonly kind: LinkJob["kind"],
    private readonly taken: Set<number> = followed,
  ) {}

  /** Follows the job with this ID from now on, such as the one an offer names. */
  follow(id: number) {
    if (this.id !== null && this.id !== id) this.taken.delete(this.id);
    if (this.job?.id !== id) this.job = null;
    this.id = id;
    this.taken.add(id);
  }

  /** Hears of a job's phase; true if it is the followed job's. */
  hear(j: LinkJob): boolean {
    if (this.id === null) {
      const settled = ended(j) || j.phase === "offered";
      if (settled || j.link !== this.link || j.kind !== this.kind || this.taken.has(j.id)) return false;
      this.follow(j.id);
    } else if (j.id !== this.id) {
      return false;
    }
    this.job = j;
    return true;
  }

  /** Stops following, leaving the job to others. */
  stop() {
    if (this.id !== null) this.taken.delete(this.id);
  }
}
