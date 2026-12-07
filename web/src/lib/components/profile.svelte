<script lang="ts">
  // The signed-in User's own profile, one section at a time: a settings
  // page with its sections listed beside it (above it on narrow screens).
  import { Button } from "$lib/components/ui/button/index.js";
  import VoiceIdentities from "$lib/components/voice-identities.svelte";
  import type { Session } from "$lib/api";

  let { session, onSignOut }: { session: Session; onSignOut: () => void } = $props();

  const sections = [
    ["account", "Account"],
    ["voice", "Voice identities"],
  ] as const;
  let section = $state<(typeof sections)[number][0]>("account");
</script>

<section class="grid gap-6">
  <div>
    <h1 class="text-xl font-semibold">Profile</h1>
    <p class="text-sm text-muted-foreground">Your account on this Host.</p>
  </div>
  <div class="grid gap-6 md:grid-cols-[12rem_1fr]">
    <nav class="flex gap-1 overflow-x-auto md:flex-col" aria-label="Profile">
      {#each sections as [s, label] (s)}
        <Button
          variant={section === s ? "secondary" : "ghost"}
          class="justify-start"
          aria-current={section === s ? "page" : undefined}
          onclick={() => (section = s)}
        >
          {label}
        </Button>
      {/each}
    </nav>
    <div class="min-w-0">
      {#if section === "voice"}
        <VoiceIdentities />
      {:else}
        <div class="grid gap-4">
          <h2 class="text-lg font-semibold">Account</h2>
          <dl class="grid gap-x-4 gap-y-1 text-sm sm:grid-cols-[auto_1fr]">
            <dt class="text-muted-foreground">Username</dt>
            <dd>{session.user.username}</dd>
            <dt class="text-muted-foreground">Owner</dt>
            <dd>{session.user.owner ? "Yes: holds every Permission on this Host" : "No"}</dd>
          </dl>
          <div>
            <Button variant="outline" onclick={onSignOut}>Sign out</Button>
          </div>
        </div>
      {/if}
    </div>
  </div>
</section>
