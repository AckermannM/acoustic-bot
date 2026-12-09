<script lang="ts">
  // The bottom of the sidebar: the signed-in User, their profile pages,
  // the theme, and signing out.
  import ChevronsUpDownIcon from "@lucide/svelte/icons/chevrons-up-down";
  import LogOutIcon from "@lucide/svelte/icons/log-out";
  import MonitorIcon from "@lucide/svelte/icons/monitor";
  import MoonIcon from "@lucide/svelte/icons/moon";
  import SunIcon from "@lucide/svelte/icons/sun";
  import { setMode, userPrefersMode } from "mode-watcher";
  import * as Avatar from "$lib/components/ui/avatar/index.js";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu/index.js";
  import * as Sidebar from "$lib/components/ui/sidebar/index.js";
  import { useSidebar } from "$lib/components/ui/sidebar/index.js";
  import type { Session } from "$lib/api";
  import type { Page, PageInfo } from "$lib/pages";

  let {
    session,
    pages,
    onOpen,
    onSignOut,
  }: {
    session: Session;
    /** The profile pages the User may open. */
    pages: PageInfo[];
    onOpen: (p: Page) => void;
    onSignOut: () => void;
  } = $props();
  const sidebar = useSidebar();

  const initials = $derived(session.user.username.slice(0, 2).toUpperCase());
  const modes = [
    { value: "light", label: "Light", icon: SunIcon },
    { value: "dark", label: "Dark", icon: MoonIcon },
    { value: "system", label: "System", icon: MonitorIcon },
  ] as const;
</script>

{#snippet who()}
  <Avatar.Root class="size-8 rounded-lg">
    <Avatar.Fallback class="rounded-lg">{initials}</Avatar.Fallback>
  </Avatar.Root>
  <div class="grid flex-1 text-start text-sm leading-tight">
    <span class="truncate font-medium">{session.user.username}</span>
    <span class="truncate text-xs">{session.user.owner ? "Owner" : "User"}</span>
  </div>
{/snippet}

<Sidebar.Menu>
  <Sidebar.MenuItem>
    <DropdownMenu.Root>
      <DropdownMenu.Trigger>
        {#snippet child({ props })}
          <Sidebar.MenuButton
            size="lg"
            class="data-[state=open]:bg-sidebar-accent data-[state=open]:text-sidebar-accent-foreground"
            {...props}
          >
            {@render who()}
            <ChevronsUpDownIcon class="ms-auto size-4" />
          </Sidebar.MenuButton>
        {/snippet}
      </DropdownMenu.Trigger>
      <DropdownMenu.Content
        class="w-(--bits-dropdown-menu-anchor-width) min-w-56 rounded-lg"
        side={sidebar.isMobile ? "bottom" : "right"}
        align="end"
        sideOffset={4}
      >
        <DropdownMenu.Label class="p-0 font-normal">
          <div class="flex items-center gap-2 px-1 py-1.5 text-start text-sm">
            {@render who()}
          </div>
        </DropdownMenu.Label>
        <DropdownMenu.Separator />
        <DropdownMenu.Group>
          {#each pages as p (p.page)}
            <DropdownMenu.Item onSelect={() => onOpen(p.page)}>
              <p.icon />
              {p.title}
            </DropdownMenu.Item>
          {/each}
        </DropdownMenu.Group>
        <DropdownMenu.Separator />
        <DropdownMenu.Sub>
          <DropdownMenu.SubTrigger>
            <SunIcon class="dark:hidden" />
            <MoonIcon class="hidden dark:block" />
            Theme
          </DropdownMenu.SubTrigger>
          <DropdownMenu.SubContent>
            <DropdownMenu.RadioGroup
              value={userPrefersMode.current}
              onValueChange={(v) => setMode(v as (typeof modes)[number]["value"])}
            >
              {#each modes as m (m.value)}
                <DropdownMenu.RadioItem value={m.value}>
                  <m.icon />
                  {m.label}
                </DropdownMenu.RadioItem>
              {/each}
            </DropdownMenu.RadioGroup>
          </DropdownMenu.SubContent>
        </DropdownMenu.Sub>
        <DropdownMenu.Separator />
        <DropdownMenu.Item onSelect={onSignOut}>
          <LogOutIcon />
          Sign out
        </DropdownMenu.Item>
      </DropdownMenu.Content>
    </DropdownMenu.Root>
  </Sidebar.MenuItem>
</Sidebar.Menu>
