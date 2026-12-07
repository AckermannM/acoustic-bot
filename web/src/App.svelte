<script lang="ts">
  import { getAbout, type About } from "./lib/api";

  // Shown only while /api/v1/about is unreachable, so the source link
  // (AGPL-3.0 §13) never disappears. Keep in step with
  // config.DefaultSourceURL.
  const upstreamSourceUrl = "https://github.com/AckermannM/acoustic-bot";
  import { applyTheme, loadTheme, type Theme } from "./lib/theme";

  let theme = $state<Theme>(loadTheme());
  $effect(() => applyTheme(theme));

  let about = $state<About | null>(null);
  let error = $state<string | null>(null);
  getAbout().then(
    (a) => (about = a),
    (e: unknown) => (error = e instanceof Error ? e.message : String(e)),
  );
</script>

<div class="shell">
  <header>
    <span class="brand">acoustic-bot</span>
    <label>
      <span class="visually-hidden">Theme</span>
      <select bind:value={theme} aria-label="Theme">
        <option value="system">System theme</option>
        <option value="light">Light</option>
        <option value="dark">Dark</option>
      </select>
    </label>
  </header>

  <main>
    {#if error}
      <p class="error" role="alert">The Host isn't answering: {error}</p>
    {:else}
      <p class="muted">Nothing here yet. The Library, Playlists and Instances will live here.</p>
    {/if}
  </main>

  <footer>
    {#if about}
      <span>{about.name} {about.version}</span>
      <span aria-hidden="true">·</span>
      <span>{about.licence}</span>
      <span aria-hidden="true">·</span>
      <a href={about.sourceUrl} rel="noopener noreferrer">Source code</a>
    {:else if error}
      <a href={upstreamSourceUrl} rel="noopener noreferrer">Source code</a>
    {/if}
  </footer>
</div>

<style>
  .shell {
    display: grid;
    grid-template-rows: auto 1fr auto;
    min-height: 100vh;
  }

  header,
  footer {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.75rem 1rem;
    background: var(--surface);
    border-color: var(--border);
    border-style: solid;
    border-width: 0;
  }

  header {
    justify-content: space-between;
    border-bottom-width: 1px;
  }

  footer {
    flex-wrap: wrap;
    border-top-width: 1px;
    color: var(--muted);
    font-size: 0.875rem;
  }

  .brand {
    font-weight: 600;
  }

  select {
    font: inherit;
    color: var(--text);
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 6px;
    padding: 0.25rem 0.5rem;
  }

  main {
    padding: 1.5rem 1rem;
    max-width: 60rem;
    width: 100%;
    margin: 0 auto;
  }

  .muted {
    color: var(--muted);
  }

  .error {
    color: var(--error);
  }

  .visually-hidden {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip: rect(0 0 0 0);
    white-space: nowrap;
  }
</style>
