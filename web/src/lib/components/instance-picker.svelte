<script lang="ts">
  // Picks the Instance the page and the player bar show.
  import ChevronsUpDownIcon from "@lucide/svelte/icons/chevrons-up-down";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import { buttonVariants } from "$lib/components/ui/button/index.js";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu/index.js";
  import type { InstanceState } from "$lib/api";
  import type { Instances } from "$lib/instances.svelte";

  let {
    instances,
    canCreate,
    onCreate,
  }: { instances: Instances; canCreate: boolean; onCreate: () => void } = $props();

  const stateDot: Record<InstanceState, string> = {
    disconnected: "bg-muted-foreground",
    connecting: "bg-yellow-500",
    connected: "bg-green-500",
    reconnecting: "bg-yellow-500",
  };
</script>

<DropdownMenu.Root>
  <DropdownMenu.Trigger
    class={buttonVariants({ variant: "outline", size: "sm", class: "max-w-56 justify-between" })}
    aria-label="Instance"
  >
    {#if instances.selected}
      <span class="size-2 shrink-0 rounded-full {stateDot[instances.selected.status.state]}" aria-hidden="true"
      ></span>
      <span class="truncate">{instances.selected.name}</span>
    {:else}
      <span class="text-muted-foreground">{instances.list ? "No Instances" : "Loading…"}</span>
    {/if}
    <ChevronsUpDownIcon class="opacity-50" />
  </DropdownMenu.Trigger>
  <DropdownMenu.Content align="start" class="min-w-56">
    {#if instances.list?.length}
      <DropdownMenu.RadioGroup
        value={String(instances.selected?.id ?? "")}
        onValueChange={(v) => instances.select(Number(v))}
      >
        {#each instances.list as i (i.id)}
          <DropdownMenu.RadioItem value={String(i.id)}>
            <span class="size-2 rounded-full {stateDot[i.status.state]}" aria-hidden="true"></span>
            {i.name}
          </DropdownMenu.RadioItem>
        {/each}
      </DropdownMenu.RadioGroup>
    {:else}
      <DropdownMenu.Label class="font-normal text-muted-foreground">No Instances yet</DropdownMenu.Label>
    {/if}
    {#if canCreate}
      <DropdownMenu.Separator />
      <DropdownMenu.Item onSelect={onCreate}>
        <PlusIcon />
        New Instance
      </DropdownMenu.Item>
    {/if}
  </DropdownMenu.Content>
</DropdownMenu.Root>
