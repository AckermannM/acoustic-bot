<script lang="ts">
  // The upload queue's progress: each file's name, its progress while it
  // uploads, and how it ended, with Cancel for files not started yet.
  import XIcon from "@lucide/svelte/icons/x";
  import { Button } from "$lib/components/ui/button/index.js";
  import type { Upload, Uploads } from "$lib/uploads.svelte";

  let { uploads }: { uploads: Uploads } = $props();

  const count = (state: Upload["state"]) => uploads.items.filter((u) => u.state === state).length;
  const waiting = $derived(count("waiting"));
  const finished = $derived(uploads.items.length - uploads.pending);
  const added = $derived(count("done"));

  function outcome(u: Upload) {
    switch (u.state) {
      case "waiting":
        return "Waiting";
      case "uploading":
        return `${Math.round(u.progress * 100)} %`;
      case "done":
        return "Done";
      case "duplicate":
        return `Already in ${u.folderName}`;
      case "notAudio":
        return "Not audio";
      case "failed":
        return u.error || "Failed";
      case "cancelled":
        return "Cancelled";
    }
  }
</script>

<section class="grid gap-2 rounded-xl border p-3 text-sm" aria-label="Uploads">
  <div class="flex flex-wrap items-center justify-between gap-2">
    <p role="status">
      {#if uploads.pending > 0}
        Uploading: {finished} of {uploads.items.length} finished
      {:else}
        Uploads finished: {added === 1 ? "1 Track" : `${added} Tracks`} added
      {/if}
    </p>
    <div class="flex gap-2">
      {#if waiting > 0}
        <Button size="sm" variant="outline" onclick={() => uploads.cancelWaiting()}>Cancel waiting</Button>
      {/if}
      {#if finished > 0}
        <Button size="sm" variant="ghost" onclick={() => uploads.clearFinished()}>Clear finished</Button>
      {/if}
    </div>
  </div>
  <ul class="grid max-h-64 gap-1 overflow-y-auto">
    {#each uploads.items as u (u.id)}
      <li class="grid grid-cols-[1fr_auto] items-center gap-x-3 gap-y-1">
        <span class="truncate" title={u.name}>{u.name}</span>
        <span
          class={[
            "flex items-center gap-1 justify-self-end text-right tabular-nums",
            u.state === "failed" ? "text-destructive" : u.state === "done" ? "text-foreground" : "text-muted-foreground",
          ]}
        >
          {outcome(u)}
          {#if u.state === "waiting"}
            <Button size="icon-xs" variant="ghost" aria-label="Cancel {u.name}" onclick={() => uploads.cancel(u.id)}>
              <XIcon />
            </Button>
          {/if}
        </span>
        {#if u.state === "uploading"}
          <div class="col-span-2 h-1 overflow-hidden rounded bg-muted" aria-hidden="true">
            <div class="h-full bg-primary transition-[width]" style:width="{u.progress * 100}%"></div>
          </div>
        {/if}
      </li>
    {/each}
  </ul>
</section>
