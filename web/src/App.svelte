<script lang="ts">
  import { ModeWatcher } from "mode-watcher";
  import ThemeMenu from "$lib/components/theme-menu.svelte";
  import { getAbout, type About } from "$lib/api";

  // Shown only while /api/v1/about is unreachable, so the source link
  // (AGPL-3.0 §13) never disappears. Keep in step with
  // config.DefaultSourceURL.
  const upstreamSourceUrl = "https://github.com/AckermannM/acoustic-bot";

  let about = $state<About | null>(null);
  let error = $state<string | null>(null);
  getAbout().then(
    (a) => (about = a),
    (e: unknown) => (error = e instanceof Error ? e.message : String(e)),
  );
</script>

<ModeWatcher />

<div class="grid min-h-svh grid-rows-[auto_1fr_auto]">
  <header class="flex items-center justify-between border-b px-4 py-2">
    <span class="font-semibold">acoustic-bot</span>
    <ThemeMenu />
  </header>

  <main class="mx-auto w-full max-w-5xl px-4 py-6">
    {#if error}
      <p class="text-destructive" role="alert">The Host isn't answering: {error}</p>
    {:else}
      <p class="text-muted-foreground">
        Nothing here yet. The Library, Playlists and Instances will live here.
      </p>
    {/if}
  </main>

  <footer class="flex flex-wrap items-center gap-2 border-t px-4 py-3 text-sm text-muted-foreground">
    {#if about}
      <span>{about.name} {about.version}</span>
      <span aria-hidden="true">·</span>
      <span>{about.licence}</span>
      <span aria-hidden="true">·</span>
      <a class="underline-offset-4 hover:underline" href={about.sourceUrl} rel="noopener noreferrer">Source code</a>
    {:else if error}
      <a class="underline-offset-4 hover:underline" href={upstreamSourceUrl} rel="noopener noreferrer">Source code</a>
    {/if}
  </footer>
</div>
