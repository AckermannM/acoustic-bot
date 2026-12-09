<script lang="ts">
  // Adding Sounds by upload: files browsed or dropped anywhere on the page,
  // each in its own request so each shows its progress, 3 at a time. Files
  // the Host rejects, as no audio or longer than the maximum Sound length,
  // are listed with the reason. The Sounds list itself updates through the
  // Host's live events.
  import UploadIcon from "@lucide/svelte/icons/upload";
  import { uploadSound } from "$lib/api";
  import { Button } from "$lib/components/ui/button/index.js";

  type Item = {
    id: number;
    name: string;
    file: File | null;
    state: "waiting" | "uploading" | "added" | "rejected" | "failed";
    /** The fraction sent, while uploading. */
    progress: number;
    /** Why it was rejected or failed. */
    reason: string;
  };

  /** How many files upload at a time. */
  const parallel = 3;

  let items = $state<Item[]>([]);
  let nextId = 0;
  let running = 0;
  let dragging = $state(false);
  let input = $state<HTMLInputElement>();

  const pending = $derived(items.filter((i) => i.state === "waiting" || i.state === "uploading").length);

  function add(files: Iterable<File>) {
    for (const file of files) {
      items.push({ id: nextId++, name: file.name, file, state: "waiting", progress: 0, reason: "" });
    }
    pump();
  }

  function pump() {
    while (running < parallel) {
      const item = items.find((i) => i.state === "waiting");
      if (!item) return;
      item.state = "uploading";
      running++;
      void send(item).finally(() => {
        running--;
        pump();
      });
    }
  }

  async function send(item: Item) {
    if (!item.file) return;
    try {
      const res = await uploadSound(item.file, (sent) => (item.progress = sent));
      if (res.added.length > 0) {
        item.state = "added";
      } else {
        item.state = "rejected";
        item.reason = res.rejected[0]?.reason ?? "";
      }
    } catch (e) {
      item.state = "failed";
      item.reason = e instanceof Error ? e.message : String(e);
    }
    item.file = null;
  }

  function clearFinished() {
    items = items.filter((i) => i.state === "waiting" || i.state === "uploading");
  }

  function outcome(i: Item) {
    switch (i.state) {
      case "waiting":
        return "Waiting";
      case "uploading":
        return `${Math.round(i.progress * 100)} %`;
      case "added":
        return "Added";
      default:
        return i.reason || "Failed";
    }
  }

  // Dropping files anywhere on the page uploads them. dragover repeats
  // while files are over the page; once it stops, the drag has left.
  let timer: ReturnType<typeof setTimeout> | undefined;
  const carriesFiles = (e: DragEvent) => e.dataTransfer?.types.includes("Files") ?? false;

  function over(e: DragEvent) {
    if (!carriesFiles(e)) return;
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = "copy";
    dragging = true;
    clearTimeout(timer);
    timer = setTimeout(() => (dragging = false), 400);
  }

  function drop(e: DragEvent) {
    if (!carriesFiles(e) || !e.dataTransfer) return;
    e.preventDefault();
    clearTimeout(timer);
    dragging = false;
    add(e.dataTransfer.files);
  }

  $effect(() => () => clearTimeout(timer));
</script>

<svelte:window ondragenter={over} ondragover={over} ondrop={drop} />

<div class="flex flex-wrap items-center gap-2">
  <Button size="sm" onclick={() => input?.click()}>
    <UploadIcon aria-hidden="true" />
    Upload Sounds
  </Button>
  <span class="text-sm text-muted-foreground">or drop audio files on the page.</span>
  <input
    bind:this={input}
    class="hidden"
    type="file"
    accept="audio/*"
    multiple
    onchange={(e) => {
      const el = e.currentTarget;
      if (el.files) add(el.files);
      el.value = "";
    }}
  />
</div>

{#if items.length > 0}
  <section class="grid gap-2 rounded-xl border p-3 text-sm" aria-label="Sound uploads">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <p role="status">
        {#if pending > 0}
          Uploading: {items.length - pending} of {items.length} finished
        {:else}
          Uploads finished: {items.filter((i) => i.state === "added").length} added,
          {items.filter((i) => i.state !== "added").length} rejected
        {/if}
      </p>
      {#if items.length > pending}
        <Button size="sm" variant="ghost" onclick={clearFinished}>Clear finished</Button>
      {/if}
    </div>
    <ul class="grid max-h-64 gap-1 overflow-y-auto">
      {#each items as i (i.id)}
        <li class="grid grid-cols-[1fr_auto] items-center gap-x-3 gap-y-1">
          <span class="truncate" title={i.name}>{i.name}</span>
          <span
            class={[
              "justify-self-end text-right tabular-nums",
              i.state === "rejected" || i.state === "failed"
                ? "text-destructive"
                : i.state === "added"
                  ? "text-foreground"
                  : "text-muted-foreground",
            ]}
          >
            {outcome(i)}
          </span>
          {#if i.state === "uploading"}
            <div class="col-span-2 h-1 overflow-hidden rounded bg-muted" aria-hidden="true">
              <div class="h-full bg-primary transition-[width]" style:width="{i.progress * 100}%"></div>
            </div>
          {/if}
        </li>
      {/each}
    </ul>
  </section>
{/if}

{#if dragging}
  <div
    class="pointer-events-none fixed inset-0 z-50 flex items-end justify-center bg-primary/5 p-6 ring-4 ring-primary/40 ring-inset"
    role="status"
  >
    <div class="flex items-center gap-2 rounded-lg bg-primary px-4 py-3 text-sm font-medium text-primary-foreground shadow-lg">
      <UploadIcon class="size-4" aria-hidden="true" />
      Drop to add as Sounds
    </div>
  </div>
{/if}
