<script lang="ts">
  // The signed-in User's menu: their profile, and signing out.
  import LogOutIcon from "@lucide/svelte/icons/log-out";
  import UserIcon from "@lucide/svelte/icons/user";
  import { buttonVariants } from "$lib/components/ui/button/index.js";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu/index.js";

  let {
    username,
    onProfile,
    onSignOut,
  }: { username: string; onProfile: () => void; onSignOut: () => void } = $props();
</script>

<DropdownMenu.Root>
  <DropdownMenu.Trigger class={buttonVariants({ variant: "ghost", size: "sm" })}>
    <UserIcon />
    <span class="hidden sm:inline">{username}</span>
    <span class="sr-only sm:hidden">{username}</span>
  </DropdownMenu.Trigger>
  <DropdownMenu.Content align="end">
    <DropdownMenu.Item onSelect={onProfile}>
      <UserIcon />
      Profile
    </DropdownMenu.Item>
    <DropdownMenu.Item onSelect={onSignOut}>
      <LogOutIcon />
      Sign out
    </DropdownMenu.Item>
  </DropdownMenu.Content>
</DropdownMenu.Root>
