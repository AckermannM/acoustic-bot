<script lang="ts">
  // The top of the sidebar: the Instance the pages and the player bar
  // show, switched to another or a new one added from its menu.
  import ChevronsUpDownIcon from "@lucide/svelte/icons/chevrons-up-down";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import RadioIcon from "@lucide/svelte/icons/radio";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu/index.js";
  import * as Sidebar from "$lib/components/ui/sidebar/index.js";
  import { useSidebar } from "$lib/components/ui/sidebar/index.js";
  import type { Instance, InstanceState } from "$lib/api";
  import { stateDot, type Instances } from "$lib/instances.svelte";

  let {
    instances,
    canCreate,
    onCreate,
  }: { instances: Instances; canCreate: boolean; onCreate: () => void } = $props();
  const sidebar = useSidebar();

  const stateLabel: Record<InstanceState, string> = {
    disconnected: "Disconnected",
    connecting: "Connecting…",
    connected: "Connected",
    reconnecting: "Reconnecting…",
  };
  const where = (i: Instance) =>
    i.status.channel ? `in ${i.status.channel.path || i.status.channel.name}` : stateLabel[i.status.state];
</script>

<Sidebar.Menu>
  <Sidebar.MenuItem>
    <DropdownMenu.Root>
      <DropdownMenu.Trigger>
        {#snippet child({ props })}
          <Sidebar.MenuButton
            {...props}
            size="lg"
            class="data-[state=open]:bg-sidebar-accent data-[state=open]:text-sidebar-accent-foreground"
          >
            <div
              class="relative flex aspect-square size-8 items-center justify-center rounded-lg bg-sidebar-primary text-sidebar-primary-foreground"
            >
              <RadioIcon class="size-4" />
              {#if instances.selected}
                <span
                  class="absolute -right-0.5 -bottom-0.5 size-2.5 rounded-full border-2 border-sidebar {stateDot[
                    instances.selected.status.state
                  ]}"
                  aria-hidden="true"
                ></span>
              {/if}
            </div>
            <div class="grid flex-1 text-start text-sm leading-tight">
              {#if instances.selected}
                <span class="truncate font-medium">{instances.selected.name}</span>
                <span class="truncate text-xs">{where(instances.selected)}</span>
              {:else}
                <span class="truncate font-medium">acoustic-bot</span>
                <span class="truncate text-xs">{instances.list ? "No Instances yet" : "Loading…"}</span>
              {/if}
            </div>
            <ChevronsUpDownIcon class="ms-auto" />
          </Sidebar.MenuButton>
        {/snippet}
      </DropdownMenu.Trigger>
      <DropdownMenu.Content
        class="w-(--bits-dropdown-menu-anchor-width) min-w-56 rounded-lg"
        align="start"
        side={sidebar.isMobile ? "bottom" : "right"}
        sideOffset={4}
      >
        <DropdownMenu.Label class="text-xs text-muted-foreground">Instances</DropdownMenu.Label>
        {#each instances.list ?? [] as i (i.id)}
          <DropdownMenu.Item onSelect={() => instances.select(i.id)} class="gap-2 p-2">
            <div class="flex size-6 items-center justify-center rounded-md border">
              <span class="size-2 rounded-full {stateDot[i.status.state]}" aria-hidden="true"></span>
            </div>
            <span class="truncate">{i.name}</span>
            {#if i.id === instances.selected?.id}
              <span class="sr-only">(shown)</span>
            {/if}
          </DropdownMenu.Item>
        {/each}
        {#if canCreate}
          <DropdownMenu.Separator />
          <DropdownMenu.Item class="gap-2 p-2" onSelect={onCreate}>
            <div class="flex size-6 items-center justify-center rounded-md border bg-transparent">
              <PlusIcon class="size-4" />
            </div>
            <div class="font-medium text-muted-foreground">Add Instance</div>
          </DropdownMenu.Item>
        {/if}
      </DropdownMenu.Content>
    </DropdownMenu.Root>
  </Sidebar.MenuItem>
</Sidebar.Menu>
