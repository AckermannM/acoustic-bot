<script lang="ts">
  // The collapsible sidebar: the Instance switcher, the pages the User may
  // open, About, the source code (AGPL-3.0 §13), and the User's own menu.
  import CodeIcon from "@lucide/svelte/icons/code";
  import InfoIcon from "@lucide/svelte/icons/info";
  import * as Sidebar from "$lib/components/ui/sidebar/index.js";
  import InstanceSwitcher from "$lib/components/instance-switcher.svelte";
  import NavUser from "$lib/components/nav-user.svelte";
  import type { About, Session } from "$lib/api";
  import type { Instances } from "$lib/instances.svelte";
  import { mayOpen, pages, profilePages, type Page } from "$lib/pages";
  import { follow } from "$lib/navigation.svelte";

  let {
    session,
    instances,
    current,
    onOpen,
    href,
    onCreateInstance,
    onSignOut,
    about,
    sourceUrl,
  }: {
    session: Session;
    instances: Instances;
    /** The page shown; null for none of them. */
    current: Page | null;
    onOpen: (p: Page) => void;
    /** The URL of a page, for its link. */
    href: (p: Page) => string;
    onCreateInstance: () => void;
    onSignOut: () => void;
    about: About | null;
    sourceUrl: string;
  } = $props();

  const sections = $derived(
    ["Music", "Administration"]
      .map((section) => ({
        section,
        items: pages.filter((p) => p.section === section && mayOpen(p, session, about?.features, instances.permissions)),
      }))
      .filter((s) => s.items.length > 0),
  );
  const profile = $derived(profilePages.filter((p) => mayOpen(p, session, about?.features, instances.permissions)));
  const version = $derived(about ? `${about.name} ${about.version} · ${about.licence}` : "Source code");
</script>

<Sidebar.Root collapsible="icon">
  <Sidebar.Header>
    <InstanceSwitcher
      {instances}
      canCreate={session.permissions.includes("instances.manage")}
      onCreate={onCreateInstance}
    />
  </Sidebar.Header>
  <Sidebar.Content>
    {#each sections as s (s.section)}
      <Sidebar.Group>
        <Sidebar.GroupLabel>{s.section}</Sidebar.GroupLabel>
        <Sidebar.Menu>
          {#each s.items as p (p.page)}
            <Sidebar.MenuItem>
              <Sidebar.MenuButton
                isActive={current === p.page}
                tooltipContent={p.title}
              >
                {#snippet child({ props })}
                  <a {...props} href={href(p.page)} onclick={(e) => follow(e, () => onOpen(p.page))}>
                    <p.icon />
                    <span>{p.title}</span>
                  </a>
                {/snippet}
              </Sidebar.MenuButton>
            </Sidebar.MenuItem>
          {/each}
        </Sidebar.Menu>
      </Sidebar.Group>
    {/each}
  </Sidebar.Content>
  <Sidebar.Footer>
    <Sidebar.Menu>
      <Sidebar.MenuItem>
        <Sidebar.MenuButton size="sm" isActive={current === "about"} tooltipContent="About" class="text-muted-foreground">
          {#snippet child({ props })}
            <a {...props} href={href("about")} onclick={(e) => follow(e, () => onOpen("about"))}>
              <InfoIcon />
              <span>About</span>
            </a>
          {/snippet}
        </Sidebar.MenuButton>
      </Sidebar.MenuItem>
      <Sidebar.MenuItem>
        <Sidebar.MenuButton size="sm" tooltipContent={version} class="text-muted-foreground">
          {#snippet child({ props })}
            <a {...props} href={about?.sourceUrl ?? sourceUrl} rel="noopener noreferrer" target="_blank">
              <CodeIcon />
              <span class="truncate">Source code{about ? ` · ${about.version}` : ""}</span>
            </a>
          {/snippet}
        </Sidebar.MenuButton>
      </Sidebar.MenuItem>
    </Sidebar.Menu>
    <NavUser {session} pages={profile} {onOpen} {onSignOut} />
  </Sidebar.Footer>
  <Sidebar.Rail />
</Sidebar.Root>
