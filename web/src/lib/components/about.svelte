<script lang="ts">
  // About this Host: its version and source (AGPL-3.0 §13), and the
  // third-party terms stance operators must read (ADR-0002).
  import * as Card from "$lib/components/ui/card/index.js";
  import type { About } from "$lib/api";

  let { about, sourceUrl }: { about: About | null; sourceUrl: string } = $props();
</script>

<section class="grid max-w-3xl gap-4">
  <Card.Root>
    <Card.Header>
      <Card.Title>{about ? `${about.name} ${about.version}` : "acoustic-bot"}</Card.Title>
      <Card.Description>
        A self-hosted music bot for TeamSpeak 3 and Fluxer{about ? `, licensed ${about.licence}` : ""}.
      </Card.Description>
    </Card.Header>
    <Card.Content>
      <a
        class="underline underline-offset-4"
        href={about?.sourceUrl ?? sourceUrl}
        rel="noopener noreferrer"
        target="_blank">Source code</a
      >
    </Card.Content>
  </Card.Root>

  <Card.Root>
    <Card.Header>
      <Card.Title>Third-party terms</Card.Title>
    </Card.Header>
    <Card.Content class="grid gap-3 text-sm">
      <p>
        acoustic-bot is self-hosted and non-commercial. Some of its features sit against third-party
        terms: downloading YouTube audio goes against YouTube's terms of service, and matching Spotify
        and Deezer metadata to YouTube audio goes against theirs.
        <strong>Complying with those terms is the operator's responsibility.</strong>
      </p>
      <p>
        Audio leaves acoustic-bot only into voice channels: there are no downloads, no playback in the
        browser and no web streams. The only way out is a full export, which the Host's operator runs
        on its command line.
      </p>
    </Card.Content>
  </Card.Root>
</section>
