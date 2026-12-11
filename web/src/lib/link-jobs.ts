// The User's Link jobs as the Host's live events tell of them. The one
// WebSocket belongs to Instances (instances.svelte.ts), which passes the
// jobs' events on here for whoever shows a job's progress, such as the
// Queue page while a link is looked up.
import type { LinkJob } from "$lib/api";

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

/** What a job does now, and why it is slow, in a line; null is a job not heard of yet. */
export function phaseText(job: LinkJob | null): string {
  switch (job?.phase) {
    case "waiting-for-egress":
      return `Waiting for Egress ${job.egress} …`;
    case "fetching":
      return job.item ? `Fetching ${job.item} …` : "Fetching the first item…";
    case "saving":
      return `Saving ${job.playlist}: ${job.saved ?? 0} of ${job.total ?? 0}`;
    case "reading":
      if (job.playlist) return `Reading the playlist ${job.playlist} (${items(job.items ?? 0)})…`;
  }
  return "Reading the link…";
}

// The jobs some Follower follows, so that two requests for the same link
// never follow the same job.
const followed = new Set<number>();

/**
 * Finds, among the User's Link jobs, the one a request of this page
 * started, and follows it. A request learns its job's ID only when it
 * answers, so a Follower takes the first running job of its kind for its
 * link that nobody else follows. The User's own requests for the same
 * link at the same moment, from another tab or from chat, may be taken
 * for each other; nothing else can.
 */
export class Follower {
  /** The job's latest state; null until heard of. */
  job: LinkJob | null = null;

  constructor(
    readonly link: string,
    readonly kind: LinkJob["kind"],
    private readonly taken: Set<number> = followed,
  ) {}

  /** Hears of a job's phase; true if it is the followed job's. */
  hear(j: LinkJob): boolean {
    if (this.job === null) {
      const ended = j.phase === "done" || j.phase === "failed" || j.phase === "cancelled";
      if (ended || j.link !== this.link || j.kind !== this.kind || this.taken.has(j.id)) return false;
      this.taken.add(j.id);
    } else if (j.id !== this.job.id) {
      return false;
    }
    this.job = j;
    return true;
  }

  /** Stops following, leaving the job to others. */
  stop() {
    if (this.job) this.taken.delete(this.job.id);
  }
}
