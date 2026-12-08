<script lang="ts">
  // Where the open folder is: a small Up button, named after the folder it
  // goes to, and the breadcrumb from the top of the Library. Alt+↑ goes up too.
  // Rows dragged onto the Up button or a breadcrumb segment move there.
  import ArrowLeftIcon from "@lucide/svelte/icons/arrow-left";
  import type { Folder } from "$lib/api";
  import { follow } from "$lib/navigation.svelte";
  import * as Breadcrumb from "$lib/components/ui/breadcrumb/index.js";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Tooltip from "$lib/components/ui/tooltip/index.js";
  import { dropClass, type RowDrag } from "./row-drag.svelte";

  let {
    folder,
    ancestors,
    folderHref,
    onOpenFolder,
    drag = null,
  }: {
    /** The open folder, null at the top of the Library. */
    folder: Folder | null;
    /** The folders it is in, from the top down. */
    ancestors: Folder[];
    folderHref: (id: number | null) => string;
    onOpenFolder: (id: number | null) => void;
    /** Dragging rows to move them, or null when rows can't be dragged. */
    drag?: RowDrag | null;
  } = $props();

  const dropTarget = (id: number | null, where: string) => drag?.target(id, where) ?? {};
  const crumbClass = `rounded-sm ${dropClass}`;

  const parent = $derived(ancestors.at(-1) ?? null);
  const up = () => onOpenFolder(parent?.id ?? null);
  const upLabel = $derived(`Up to ${parent?.name ?? "Library"}`);

  function onKey(e: KeyboardEvent) {
    if (folder && e.altKey && e.key === "ArrowUp" && !e.ctrlKey && !e.metaKey && !e.shiftKey) {
      e.preventDefault();
      up();
    }
  }
</script>

<svelte:window onkeydown={onKey} />

<div class="flex min-w-0 items-center gap-1">
  {#if folder}
    <Tooltip.Root>
      <Tooltip.Trigger>
        {#snippet child({ props })}
          <Button
            {...props}
            {...dropTarget(parent?.id ?? null, "up")}
            class="text-muted-foreground {dropClass}"
            size="icon-sm"
            variant="ghost"
            href={folderHref(parent?.id ?? null)}
            onclick={(e: MouseEvent) => follow(e, up)}
            aria-label={upLabel}
            aria-keyshortcuts="Alt+ArrowUp"
          >
            <ArrowLeftIcon />
          </Button>
        {/snippet}
      </Tooltip.Trigger>
      <Tooltip.Content>{upLabel} (Alt+↑)</Tooltip.Content>
    </Tooltip.Root>
  {/if}
  <Breadcrumb.Root>
    <Breadcrumb.List>
      <Breadcrumb.Item>
        {#if folder === null}
          <Breadcrumb.Page>Library</Breadcrumb.Page>
        {:else}
          <Breadcrumb.Link {...dropTarget(null, "top")} class={crumbClass} href={folderHref(null)} onclick={(e) => follow(e, () => onOpenFolder(null))}>Library</Breadcrumb.Link>
        {/if}
      </Breadcrumb.Item>
      {#each ancestors as f (f.id)}
        <Breadcrumb.Separator />
        <Breadcrumb.Item>
          <Breadcrumb.Link {...dropTarget(f.id, `f${f.id}`)} class={crumbClass} href={folderHref(f.id)} onclick={(e) => follow(e, () => onOpenFolder(f.id))}>{f.name}</Breadcrumb.Link>
        </Breadcrumb.Item>
      {/each}
      {#if folder}
        <Breadcrumb.Separator />
        <Breadcrumb.Item>
          <Breadcrumb.Page>{folder.name}</Breadcrumb.Page>
        </Breadcrumb.Item>
      {/if}
    </Breadcrumb.List>
  </Breadcrumb.Root>
</div>
