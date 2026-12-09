<script lang="ts">
  // Host settings. Anyone with edit Host settings sees the Health card,
  // turns Feature switches on and off, and, while the soundboard is on,
  // sets the maximum Sound length. An Owner also sets SMTP, for
  // invites, address confirmations and password resets by email; yt-dlp's
  // updates and YouTube cookies; the Stream cache; how many items of a
  // playlist link are saved; and how long the activity log keeps entries.
  import ActivitySettings from "$lib/components/activity-settings.svelte";
  import FeatureSettings from "$lib/components/feature-settings.svelte";
  import { isOn, type Features } from "$lib/features";
  import HealthCard from "$lib/components/health-card.svelte";
  import LinkSettings from "$lib/components/link-settings.svelte";
  import SmtpSettings from "$lib/components/smtp-settings.svelte";
  import SoundboardSettings from "$lib/components/soundboard-settings.svelte";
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
    features: Features;
    onChanged: () => void;
  } = $props();

  // A change that may start or end a Host problem opens the Health card
  // afresh.
  let checks = $state(0);
  const changed = () => {
    checks++;
    onChanged();
  };
</script>

<section class="grid max-w-2xl gap-4">
  <h1 class="text-xl font-semibold">Host settings</h1>

  {#key checks}
    <HealthCard owner={session.user.owner} />
  {/key}

  <FeatureSettings onChanged={changed} />

  {#if isOn(features, "soundboard")}
    <SoundboardSettings />
  {/if}

  {#if session.user.owner}
    <SmtpSettings email={session.email} onChanged={changed} />

    <!-- Loaded afresh when Egresses are switched on or off. -->
    {#key isOn(features, "egress")}
      <YtDlpSettings {session} {features} egressesOn={isOn(features, "egress")} />
    {/key}

    <YtDlpCookiesSettings {features} />

    <StreamCacheSettings />

    <LinkSettings />

    <ActivitySettings />
  {/if}
</section>
