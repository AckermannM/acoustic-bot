<script lang="ts">
  // The Health card: the Host problems there are now, each with a link to
  // the card that fixes it, or "No problems found". It works them out once
  // as it opens.
  import * as Card from "$lib/components/ui/card/index.js";
  import { getProblems } from "$lib/api";
  import { follow } from "$lib/navigation.svelte";
  import { problemLines, type ProblemLine } from "$lib/problems";

  let { owner }: { owner: boolean } = $props();

  let lines = $state<ProblemLine[] | null>(null);
  let error = $state<string | null>(null);

  getProblems().then(
    (ps) => (lines = problemLines(ps, owner)),
    (e: unknown) => (error = e instanceof Error ? e.message : String(e)),
  );

  // Scrolls to the card in place of a fragment URL, which the web UI's
  // routes don't keep.
  const reveal = (card: string) => document.getElementById(card)?.scrollIntoView({ behavior: "smooth" });
</script>

<Card.Root>
  <Card.Header>
    <Card.Title>Health</Card.Title>
    <Card.Description>What keeps this Host from doing what it should.</Card.Description>
  </Card.Header>
  <Card.Content class="grid gap-3 text-sm">
    {#if error}
      <p class="text-destructive" role="alert">{error}</p>
    {:else if lines?.length === 0}
      <p class="text-muted-foreground">No problems found</p>
    {:else if lines}
      <ul class="grid gap-3">
        {#each lines as line (line.kind)}
          <li class="grid gap-1">
            <p>{line.message}</p>
            {#if line.link}
              {@const card = line.link.card}
              <a
                href={`#${card}`}
                class="w-fit text-primary underline-offset-4 hover:underline"
                onclick={(e) => follow(e, () => reveal(card))}>{line.link.text}</a
              >
            {:else if line.note}
              <p class="text-muted-foreground">{line.note}</p>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  </Card.Content>
</Card.Root>
