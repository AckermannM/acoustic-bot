<script lang="ts">
  // The activity log: who changed the Library, skipped or removed Queue
  // items, changed Roles and Grants, or signed in. Newest first, a page at
  // a time. How long entries are kept is set in Host settings.
  import { Button } from "$lib/components/ui/button/index.js";
  import { getActivity, type ActivityEntry } from "$lib/api";
  import { whatHappened } from "$lib/activity";

  // The Host answers at most this many entries at a time.
  const pageSize = 100;

  let entries = $state<ActivityEntry[] | null>(null);
  let more = $state(false);
  let loading = $state(false);
  let retentionDays = $state<number | null>(null);
  let error = $state<string | null>(null);

  const show = (e: unknown) => (error = e instanceof Error ? e.message : String(e));

  /** Loads the newest entries, or with older those after the ones shown. */
  async function load(older = false) {
    loading = true;
    error = null;
    try {
      const last = older && entries?.length ? entries[entries.length - 1].id : undefined;
      const page = await getActivity(last);
      entries = last === undefined ? page.entries : [...(entries ?? []), ...page.entries];
      more = page.entries.length === pageSize;
      retentionDays = page.retentionDays;
    } catch (e) {
      show(e);
    } finally {
      loading = false;
    }
  }
  load();

  const when = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });
</script>

<section class="grid gap-4">
  <h1 class="text-xl font-semibold">Activity log</h1>

  {#if error}
    <p class="text-sm text-destructive" role="alert">{error}</p>
  {/if}

  {#if retentionDays !== null}
    <p class="text-sm text-muted-foreground">Entries are kept {retentionDays} days.</p>
  {/if}

  {#if entries && entries.length === 0}
    <p class="text-muted-foreground" role="status">Nothing has been logged yet.</p>
  {:else if entries}
    <div class="overflow-x-auto">
      <table class="w-full text-sm">
        <thead class="text-left text-muted-foreground">
          <tr>
            <th class="py-1 pr-4 font-normal">When</th>
            <th class="py-1 pr-4 font-normal">Who</th>
            <th class="py-1 font-normal">What</th>
          </tr>
        </thead>
        <tbody>
          {#each entries as e (e.id)}
            <tr class="border-t align-top">
              <td class="whitespace-nowrap py-1 pr-4 text-muted-foreground">
                <time datetime={e.at}>{when.format(new Date(e.at))}</time>
              </td>
              <td class="py-1 pr-4">
                {e.actor}{#if e.userId === null}<span class="text-muted-foreground"> (not a User)</span>{/if}
              </td>
              <td class="py-1">{whatHappened(e)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    {#if more}
      <div>
        <Button size="sm" variant="outline" disabled={loading} onclick={() => load(true)}>Load older</Button>
      </div>
    {/if}
  {/if}
</section>
