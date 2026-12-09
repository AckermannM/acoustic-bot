<script lang="ts">
  // The note on the yt-dlp cards while features that run yt-dlp are
  // switched off: the cards stay, as their settings apply again once the
  // features are back on. A switch its variable forces off can't be turned
  // back on under Features, so for one the note gives the server's reason,
  // which names the variable.
  import { isOn, offNames, type FeatureKey, type Features } from "$lib/features";

  let { features }: { features: Features } = $props();

  /** The Feature switches whose feature runs yt-dlp. */
  const uses: FeatureKey[] = ["streaming", "downloads"];

  const off = $derived(offNames(features, uses));
  const note = $derived.by(() => {
    const them = off.length > 1 ? "them" : "it";
    const forced = uses.flatMap((k) => (!isOn(features, k) && features[k]?.forced ? [features[k].reason] : []));
    if (forced.length === 0) {
      return `Off on this Host: ${off.join(" and ")}. yt-dlp isn't used for ${them} until an Owner turns ${them} back on under Features; these settings are kept.`;
    }
    const byOwner = offNames(
      features,
      uses.filter((k) => !features[k]?.forced),
    );
    const turnBackOn = byOwner.length > 0 ? [`An Owner can turn ${byOwner.join(" and ")} back on under Features.`] : [];
    return [
      `Off on this Host: ${off.join(" and ")}. yt-dlp isn't used for ${them}; these settings are kept.`,
      ...forced,
      ...turnBackOn,
    ].join(" ");
  });
</script>

{#if off.length > 0}
  <p class="rounded-md border p-3 text-sm text-muted-foreground" role="note">{note}</p>
{/if}
