<script lang="ts">
  // The hamburger menu: the pages the User may open, and what this Host
  // runs, with its source code (AGPL-3.0 §13), reachable even signed out.
  import MenuIcon from "@lucide/svelte/icons/menu";
  import ExternalLinkIcon from "@lucide/svelte/icons/external-link";
  import { buttonVariants } from "$lib/components/ui/button/index.js";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu/index.js";
  import type { About } from "$lib/api";

  let {
    pages,
    current,
    onOpen,
    about,
    sourceUrl,
  }: {
    pages: readonly (readonly [string, string])[];
    current: string;
    onOpen: (page: string) => void;
    about: About | null;
    sourceUrl: string;
  } = $props();
</script>

<DropdownMenu.Root>
  <DropdownMenu.Trigger class={buttonVariants({ variant: "ghost", size: "icon" })}>
    <MenuIcon />
    <span class="sr-only">Menu</span>
  </DropdownMenu.Trigger>
  <DropdownMenu.Content align="start" class="min-w-56">
    {#if pages.length > 0}
      <DropdownMenu.RadioGroup value={current} onValueChange={onOpen}>
        {#each pages as [p, label] (p)}
          <DropdownMenu.RadioItem value={p}>{label}</DropdownMenu.RadioItem>
        {/each}
      </DropdownMenu.RadioGroup>
      <DropdownMenu.Separator />
    {/if}
    {#if about}
      <DropdownMenu.Label class="font-normal text-muted-foreground">
        {about.name} {about.version} · {about.licence}
      </DropdownMenu.Label>
    {/if}
    <DropdownMenu.Item>
      {#snippet child({ props })}
        <a {...props} href={about?.sourceUrl ?? sourceUrl} rel="noopener noreferrer" target="_blank">
          <ExternalLinkIcon />
          Source code
        </a>
      {/snippet}
    </DropdownMenu.Item>
  </DropdownMenu.Content>
</DropdownMenu.Root>
