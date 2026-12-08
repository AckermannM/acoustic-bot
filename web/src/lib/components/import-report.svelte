<script lang="ts">
  // The last SinusBot import's report, for Owners: what it imported,
  // skipped and found broken. Imports run from the Host's command line.
  import * as Card from "$lib/components/ui/card/index.js";
  import { getLastImportReport, type LastImport } from "$lib/api";

  // undefined while loading; null when no import has run.
  let last = $state<LastImport | null | undefined>(undefined);
  let error = $state<string | null>(null);
  getLastImportReport().then(
    (r) => (last = r),
    (e: unknown) => (error = e instanceof Error ? e.message : String(e)),
  );

  const kinds: Record<string, string> = {
    folder: "Folders",
    track: "Tracks",
    station: "Stations",
    stream: "Streams (YouTube URL entries)",
    sound: "Sounds",
    playlist: "Playlists",
    "playlist entry": "Playlist entries",
    url: "URL entries",
  };
  const actions: [string, string][] = [
    ["added", "Added"],
    ["updated", "Updated"],
    ["unchanged", "Unchanged"],
    ["kept", "Kept (edited here)"],
    ["deleted", "Deleted here"],
    ["listed", "Listed"],
    ["skipped", "Skipped"],
  ];

  const when = (at: string) => new Date(at).toLocaleString();
</script>

<section class="grid gap-4">
  {#if error}
    <p class="text-sm text-destructive" role="alert">{error}</p>
  {:else if last === null}
    <Card.Root>
      <Card.Header>
        <Card.Title>SinusBot import</Card.Title>
        <Card.Description>
          No SinusBot import has run on this Host yet. Imports run on the Host's command line with
          <code>acoustic-bot import sinusbot</code>; see the deployment guide.
        </Card.Description>
      </Card.Header>
    </Card.Root>
  {:else if last}
    {@const r = last.report}
    <Card.Root>
      <Card.Header>
        <Card.Title>
          Last SinusBot import{r.dryRun ? " (dry run: nothing was changed)" : ""}
        </Card.Title>
        <Card.Description>
          Run {when(r.at)} by {r.owner}, from <code class="break-all">{r.dataDir}</code>.
        </Card.Description>
      </Card.Header>
      <Card.Content class="grid gap-4">
        <div class="overflow-x-auto">
          <table class="w-full text-sm">
            <thead>
              <tr class="border-b text-left text-muted-foreground">
                <th class="py-1 pe-4 font-medium"></th>
                {#each actions as [, label] (label)}
                  <th class="py-1 pe-4 text-right font-medium">{label}</th>
                {/each}
              </tr>
            </thead>
            <tbody>
              {#each Object.keys(r.counts) as kind (kind)}
                <tr class="border-b last:border-0">
                  <th class="py-1 pe-4 text-left font-medium">{kinds[kind] ?? kind}</th>
                  {#each actions as [action] (action)}
                    <td class="py-1 pe-4 text-right tabular-nums">{r.counts[kind][action] ?? 0}</td>
                  {/each}
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
        <details class="text-sm">
          <summary class="cursor-pointer text-muted-foreground">
            The full report, item by item (also saved on the Host in import-reports/)
          </summary>
          <pre class="mt-2 max-h-96 overflow-auto rounded-md border p-3 text-xs whitespace-pre-wrap">{last.markdown}</pre>
        </details>
      </Card.Content>
    </Card.Root>

    {#if r.streams && r.streams.length > 0}
      <Card.Root>
        <Card.Header>
          <Card.Title>SinusBot YouTube URL entries ({r.streams.length})</Card.Title>
          <Card.Description>
            acoustic-bot plays these as Streams; save the ones you want to keep to the Library.
          </Card.Description>
        </Card.Header>
        <Card.Content>
          <ul class="grid gap-1 text-sm">
            {#each r.streams as s (s.sinusbotId)}
              <li>
                <span class="font-medium">{s.title || "(untitled)"}</span>
                <code class="break-all text-muted-foreground">{s.url}</code>
              </li>
            {/each}
          </ul>
        </Card.Content>
      </Card.Root>
    {/if}

    {#if r.rehashFailures.length > 0}
      <Card.Root>
        <Card.Header>
          <Card.Title>Blobs that failed their SHA-256 re-hash</Card.Title>
          <Card.Description>Their Tracks were skipped.</Card.Description>
        </Card.Header>
        <Card.Content>
          <ul class="grid gap-1 text-sm">
            {#each r.rehashFailures as f (f.blob)}
              <li><code class="break-all">{f.blob}</code></li>
            {/each}
          </ul>
        </Card.Content>
      </Card.Root>
    {/if}

    {#if r.skipped.length > 0}
      <Card.Root>
        <Card.Header>
          <Card.Title>Skipped ({r.skipped.length})</Card.Title>
        </Card.Header>
        <Card.Content>
          <ul class="grid gap-1 text-sm">
            {#each r.skipped as s, i (i)}
              <li>
                <span class="font-medium">{s.name || "(untitled)"}</span>
                <span class="text-muted-foreground">({kinds[s.kind] ?? s.kind}): {s.reason}</span>
              </li>
            {/each}
          </ul>
        </Card.Content>
      </Card.Root>
    {/if}

    {#if r.notes.length > 0}
      <Card.Root>
        <Card.Header>
          <Card.Title>Notes</Card.Title>
        </Card.Header>
        <Card.Content>
          <ul class="grid list-disc gap-1 ps-4 text-sm">
            {#each r.notes as n, i (i)}
              <li>{n}</li>
            {/each}
          </ul>
        </Card.Content>
      </Card.Root>
    {/if}
  {/if}
</section>
