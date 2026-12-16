<script lang="ts">
  // The Queue of the Instance picked in the sidebar: what plays next, in
  // order, and who added it. With playback control it is reordered,
  // trimmed and cleared here; without, it is read-only. With Stream from
  // links as well, a link plays, or is queued, as a Stream from here; with
  // Download to Library, Play & save saves it to the Library and plays it.
  // While streaming links is switched off, no link plays as a Stream.
  // While a link is looked up for Play, Queue or Play & save, a dialog
  // shows its Link job's phase, with Cancel. A playlist link is offered
  // there first, and nothing is queued until the User confirms it. A
  // confirmed Play & save of a playlist runs in the background: its items
  // are queued as pending items at once, and a toast follows the save. A
  // link to a video in a playlist plays only the video; the dialog then
  // asks whether to queue the rest of the playlist the same way, offer
  // first.
  // What plays now is in the player bar, not here.
  import ChevronDownIcon from "@lucide/svelte/icons/chevron-down";
  import ChevronUpIcon from "@lucide/svelte/icons/chevron-up";
  import XIcon from "@lucide/svelte/icons/x";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import ConfirmDialog from "$lib/components/confirm-dialog.svelte";
  import LinkJobDialog from "$lib/components/link-job-dialog.svelte";
  import {
    ApiError,
    cancelLinkJob,
    clearQueue,
    confirmSave,
    confirmStream,
    downloadLink,
    isOffer,
    moveInQueue,
    removeFromQueue,
    streamLink,
    type Instance,
    type LinkJob,
    type Offer,
    type PlayingTrack,
    type Saved,
  } from "$lib/api";
  import { Follower, onLinkJob, wholePlaylist } from "$lib/link-jobs";
  import { followSave } from "$lib/saves";
  import type { Instances } from "$lib/instances.svelte";
  import { isOn, type Features } from "$lib/features";
  import { toast } from "svelte-sonner";

  let { instances, features, onCreateInstance }: {
    instances: Instances;
    /** Which Feature switches are on, by key. */
    features: Features;
    /** Opens the New Instance form; unset for whoever may not add one. */
    onCreateInstance?: () => void;
  } = $props();

  // What went wrong last, on which Instance: picking another hides it.
  let failed = $state<{ instance: number; message: string } | null>(null);
  const error = $derived(failed?.instance === instances.selected?.id ? failed?.message : null);

  async function update(i: Instance, f: () => Promise<Instance>) {
    failed = null;
    try {
      instances.replace(await f());
    } catch (e) {
      failed = { instance: i.id, message: e instanceof Error ? e.message : String(e) };
    }
  }

  const trackName = (t: PlayingTrack) => {
    const name = t.artist ? `${t.artist} – ${t.title}` : t.title;
    return t.station ? `${t.title} (Station)` : t.stream ? `${name} (Stream)` : name;
  };

  // A link to play as a Stream: it needs streaming links on, and Stream
  // from links and playback control.
  let link = $state("");
  let fetching = $state(false);
  const canStream = (i: Instance) =>
    isOn(features, "streaming") &&
    i.permissions.includes("links.stream") &&
    i.permissions.includes("playback.control");

  // Play & save needs Download to Library and playback control, and
  // downloading links on.
  const canSave = (i: Instance) =>
    isOn(features, "downloads") &&
    i.permissions.includes("links.download") &&
    i.permissions.includes("playback.control");

  // The link Play, Queue or Play & save looks up now, its Link job as
  // heard of, and the playlist it offers or the question it asks while the
  // User decides.
  let running = $state<{
    title: string;
    action: string;
    /** The link shown in the dialog; "" for none. */
    link: string;
    job: LinkJob | null;
    cancelling: boolean;
    offer: Offer | null;
    ask: Ask | null;
    decide?: (yes: boolean) => void;
  } | null>(null);
  type Ask = ReturnType<typeof wholePlaylist>;

  // Runs the link typed in. If it named a video and its playlist, only the
  // video plays (or is queued or saved); then the same dialog asks whether
  // to queue the rest of the playlist, and if so carries on with it, offer
  // first, leaving out the video that played.
  async function runLink(i: Instance, kind: LinkJob["kind"], queue: boolean) {
    const url = link.trim();
    if (!url || running) return;
    running = { title: "", action: "", link: url, job: null, cancelling: false, offer: null, ask: null };
    fetching = true;
    failed = null;
    try {
      const result = await lookUp(i, kind, queue, url);
      if (result === "declined") return;
      link = "";
      if (result && (await ask(wholePlaylist(kind, result.title)))) {
        await lookUp(i, kind, true, result.playlist, url);
      }
    } catch (e) {
      if (!(e instanceof ApiError && e.code === "link-job-cancelled")) {
        failed = { instance: i.id, message: e instanceof Error ? e.message : String(e) };
      }
    } finally {
      running = null;
      fetching = false;
    }
  }

  // One request of runLink's, in its dialog: plays, queues or saves url,
  // leaving out of a playlist the video skip names. It gives the playlist
  // the link named besides its video, with the video's title; null if
  // none; "declined" if the User cancelled the playlist's offer.
  async function lookUp(
    i: Instance,
    kind: LinkJob["kind"],
    queue: boolean,
    url: string,
    skip?: string,
  ): Promise<{ playlist: string; title: string } | null | "declined"> {
    const r = running;
    if (!r) return "declined";
    r.title = kind === "save" ? "Saving the link" : queue ? "Queueing the link" : "Playing the link";
    r.action = kind === "save" ? "Play & save" : queue ? "Queue" : "Play";
    // The playlist the User didn't type isn't written out.
    r.link = skip ? "" : url;
    r.job = null;
    r.offer = null;
    r.ask = null;
    const follower = new Follower(url, kind);
    const stop = onLinkJob((j) => {
      if (running !== r || !follower.hear(j)) return;
      const first = r.job === null;
      r.job = j;
      // Cancel was asked for before the job was heard of.
      if (first && r.cancelling) cancelJob(j.id);
    });
    try {
      if (kind === "stream") {
        let answer = await streamLink(i.id, url, queue, skip);
        if (isOffer(answer)) {
          if (!(await decide(answer.offer, follower))) return "declined";
          answer = await confirmStream(i.id, answer.offer.job, queue);
        }
        const { playlistLink, ...played } = answer;
        instances.replace(played);
        const video = (queue && played.status.queue.at(-1)?.track) || played.status.playing;
        return playlistLink ? { playlist: playlistLink, title: video?.title ?? "" } : null;
      }
      const answer = await downloadLink(i.id, url, queue, skip);
      if (isOffer(answer)) {
        if (!(await decide(answer.offer, follower))) return "declined";
        // The save runs in the background: the dialog closes, and a
        // toast follows it.
        const { job } = await confirmSave(i.id, answer.offer.job, queue);
        followSave(follower.job?.id === job.id && follower.job.phase !== "offered" ? follower.job : job);
        return null;
      }
      instances.replace(answer.instance);
      tellSaved(answer);
      return answer.playlistLink ? { playlist: answer.playlistLink, title: answer.tracks[0]?.title ?? "" } : null;
    } finally {
      stop();
      follower.stop();
    }
  }

  // Shows the playlist offer and waits for the User: true to carry on,
  // following the job by the ID the offer names; false cancels the job,
  // which lets go of what it read.
  function decide(offer: Offer, follower: Follower): Promise<boolean> {
    follower.follow(offer.job);
    if (!running || running.cancelling) {
      cancelJob(offer.job);
      return Promise.resolve(false);
    }
    const r = running;
    r.job = null;
    r.offer = offer;
    return new Promise((resolve) => {
      r.decide = (yes) => {
        r.offer = null;
        r.decide = undefined;
        if (!yes) cancelJob(offer.job);
        resolve(yes);
      };
    });
  }

  // Asks the User q in the dialog and waits: true for its action, false
  // for No.
  function ask(q: Ask): Promise<boolean> {
    const r = running;
    if (!r || r.cancelling) return Promise.resolve(false);
    r.job = null;
    r.ask = q;
    return new Promise((resolve) => {
      r.decide = (yes) => {
        r.ask = null;
        r.decide = undefined;
        resolve(yes);
      };
    });
  }

  function cancelRunning() {
    if (!running || running.cancelling) return;
    if (running.decide) {
      running.decide(false);
      return;
    }
    running.cancelling = true;
    if (running.job) cancelJob(running.job.id);
  }

  // A job that ended meanwhile can't be cancelled; its request answers anyway.
  const cancelJob = (id: number) => void cancelLinkJob(id).catch(() => {});

  // What Play & save saved, in a toast.
  function tellSaved(saved: Saved) {
    const what = saved.playlist
      ? `the Playlist ${saved.playlist.name}`
      : saved.tracks.map((t) => (t.artist ? `${t.artist} – ${t.title}` : t.title)).join(", ");
    const failures =
      (saved.failed > 0 ? `; ${count(saved.failed)} couldn't be downloaded` : "") +
      (saved.stopped > 0 ? `; ${count(saved.stopped)} weren't started. ${saved.reason}` : "");
    if (saved.tracks.length === 0) toast.error(`Nothing was saved${failures}`);
    else if (saved.added > 0 || saved.playlist) toast.success(`Saved ${what} to the Library${failures}`);
    else toast.info(`${what} is in the Library already`);
  }
  const count = (n: number) => (n === 1 ? "1 item" : `${n} items`);

  async function clearAll(i: Instance) {
    const yes = await confirmDialog?.ask({
      title: `Clear ${count(i.status.queue.length)} from the Queue?`,
      description: "What plays now plays on.",
      action: "Clear all",
    });
    if (yes) await update(i, async () => (await clearQueue(i.id)).instance);
  }

  let confirmDialog = $state<ConfirmDialog>();
</script>

<section class="grid gap-4">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <h1 class="text-xl font-semibold">Queue</h1>
    {#if instances.selected?.permissions.includes("playback.control")}
      {@const i = instances.selected}
      <Button
        size="sm"
        variant="outline"
        disabled={i.status.queue.length === 0}
        onclick={() => clearAll(i)}
      >
        Clear all
      </Button>
    {/if}
  </div>

  {#if instances.selected}
    {@const i = instances.selected}
    {@const control = i.permissions.includes("playback.control")}

    {#if (canStream(i) || canSave(i)) && i.status.state !== "disconnected"}
      <form
        class="flex flex-wrap items-center gap-2"
        onsubmit={(e) => {
          e.preventDefault();
          if (canStream(i)) runLink(i, "stream", false);
          else runLink(i, "save", false);
        }}
      >
        <Input
          class="min-w-0 grow basis-80"
          type="url"
          placeholder="Play a link, such as a YouTube video or playlist"
          aria-label="Link to play"
          required
          disabled={fetching}
          bind:value={link}
        />
        <div class="flex flex-wrap gap-2">
          {#if canStream(i)}
            <Button type="submit" size="sm" disabled={fetching}>Play</Button>
            <Button type="button" size="sm" variant="outline" disabled={fetching} onclick={() => runLink(i, "stream", true)}>
              Queue
            </Button>
          {/if}
          {#if canSave(i)}
            <Button
              type={canStream(i) ? "button" : "submit"}
              size="sm"
              variant={canStream(i) ? "secondary" : "default"}
              disabled={fetching}
              onclick={canStream(i) ? () => runLink(i, "save", false) : undefined}
            >
              Play &amp; save
            </Button>
          {/if}
        </div>
        {#if fetching}
          <span class="text-sm text-muted-foreground" role="status">Fetching the link…</span>
        {/if}
      </form>
    {/if}

    {#if error}
      <p class="text-sm text-destructive" role="alert">{error}</p>
    {/if}

    {#if i.status.queue.length === 0}
      <p class="text-muted-foreground">
        The Queue is empty.{i.status.state === "disconnected" ? "" : " Add Tracks from the Library."}
      </p>
    {:else}
      <ol class="grid gap-1 text-sm">
        {#each i.status.queue as it, n (it.id)}
          <li class="flex items-center gap-2">
            <span class="w-6 text-right text-muted-foreground tabular-nums">{n + 1}.</span>
            <span class="mr-auto">
              {trackName(it.track)}
              {#if it.track.pending}
                <span class="text-muted-foreground italic" title="Not saved to the Library yet">· pending</span>
              {/if}
              <span class="text-muted-foreground">· {it.by}</span>
            </span>
            {#if control}
              <Button
                size="icon-sm"
                variant="ghost"
                aria-label="Move up"
                disabled={n === 0}
                onclick={() => update(i, () => moveInQueue(i.id, it.id, n))}
              >
                <ChevronUpIcon />
              </Button>
              <Button
                size="icon-sm"
                variant="ghost"
                aria-label="Move down"
                disabled={n === i.status.queue.length - 1}
                onclick={() => update(i, () => moveInQueue(i.id, it.id, n + 2))}
              >
                <ChevronDownIcon />
              </Button>
              <Button
                size="icon-sm"
                variant="ghost"
                aria-label="Remove from the Queue"
                onclick={() => update(i, () => removeFromQueue(i.id, it.id))}
              >
                <XIcon />
              </Button>
            {/if}
          </li>
        {/each}
      </ol>
    {/if}
  {:else if instances.list?.length === 0}
    <div class="grid justify-items-start gap-3">
      <p class="text-muted-foreground">
        No Instances yet, so there is no Queue: each Instance has its own.{onCreateInstance
          ? " Add one to start playing."
          : ""}
      </p>
      {#if onCreateInstance}
        <Button onclick={onCreateInstance}>New Instance</Button>
      {/if}
    </div>
  {:else if instances.list}
    <p class="text-muted-foreground">Select an Instance to see its Queue.</p>
  {/if}
</section>

<ConfirmDialog bind:this={confirmDialog} />
<LinkJobDialog
  title={running?.title ?? null}
  link={running?.link ?? ""}
  job={running?.job ?? null}
  cancelling={running?.cancelling ?? false}
  offer={running?.offer ?? null}
  ask={running?.ask ?? null}
  action={running?.action}
  oncancel={cancelRunning}
  onconfirm={() => running?.decide?.(true)}
/>
