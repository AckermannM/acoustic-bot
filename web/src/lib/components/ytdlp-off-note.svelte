<script lang="ts">
  // The note on the yt-dlp cards while features that run yt-dlp are
  // switched off: the cards stay, as their settings apply again once the
  // features are back on.
  import type { Features } from "$lib/pages";

  let { features }: { features: Features } = $props();

  /** The Feature switches whose feature runs yt-dlp, by key. */
  const uses: { key: string; name: string }[] = [
    { key: "streaming", name: "streaming links" },
    { key: "downloads", name: "downloading links" },
  ];

  const off = $derived(uses.filter((u) => features[u.key] === false).map((u) => u.name));
  const them = $derived(off.length > 1 ? "them" : "it");
</script>

{#if off.length > 0}
  <p class="rounded-md border p-3 text-sm text-muted-foreground" role="note">
    Off on this Host: {off.join(" and ")}. yt-dlp isn't used for {them} until an Owner turns {them} back on under Features;
    these settings are kept.
  </p>
{/if}
