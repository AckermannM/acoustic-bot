<script lang="ts">
  // Host settings. Anyone with edit Host settings turns Feature switches
  // on and off. An Owner also sets SMTP, for invites, address
  // confirmations and password resets by email; yt-dlp's updates and
  // YouTube cookies; the Stream cache; how many items of a playlist link
  // are saved; and how long the activity log keeps entries.
  import ActivitySettings from "$lib/components/activity-settings.svelte";
  import FeatureSettings from "$lib/components/feature-settings.svelte";
  import LinkSettings from "$lib/components/link-settings.svelte";
  import SmtpSettings from "$lib/components/smtp-settings.svelte";
  import StreamCacheSettings from "$lib/components/stream-cache-settings.svelte";
  import YtDlpCookiesSettings from "$lib/components/ytdlp-cookies-settings.svelte";
  import YtDlpSettings from "$lib/components/ytdlp-settings.svelte";

  let {
    session,
    features,
    onChanged,
  }: {
    session: { email: string | null; user: { id: number; owner: boolean } };
    /** Which Feature switches are on, by key. */
    features: Record<string, boolean>;
    onChanged: () => void;
  } = $props();
</script>

<section class="grid max-w-2xl gap-4">
  <h1 class="text-xl font-semibold">Host settings</h1>

  <FeatureSettings {onChanged} />

  {#if session.user.owner}
    <SmtpSettings email={session.email} {onChanged} />

    <!-- Loaded afresh when Egresses are switched on or off. -->
    {#key features.egress !== false}
      <YtDlpSettings {session} egressesOn={features.egress !== false} />
    {/key}

    <YtDlpCookiesSettings />

    <StreamCacheSettings />

    <LinkSettings />

    <ActivitySettings />
  {/if}
</section>
