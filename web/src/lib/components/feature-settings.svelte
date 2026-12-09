<script lang="ts">
  // The Features card: every Feature switch with its one-line description,
  // turned on or off at once. A switch the environment forces is locked and
  // names its variable; one that is on but can't work says why.
  import * as Card from "$lib/components/ui/card/index.js";
  import { getFeatures, setFeature, type FeatureSwitch } from "$lib/api";
  import { featureNotes } from "$lib/features";
  import { toast } from "svelte-sonner";

  let { onChanged }: { onChanged: () => void } = $props();

  let features = $state<FeatureSwitch[]>([]);
  let busy = $state(false);
  let error = $state<string | null>(null);
  const show = (e: unknown) => (error = e instanceof Error ? e.message : String(e));

  getFeatures().then((fs) => (features = fs), show);

  async function toggle(f: FeatureSwitch, on: boolean) {
    busy = true;
    error = null;
    try {
      const saved = await setFeature(f.key, on);
      features = features.map((x) => (x.key === saved.key ? saved : x));
      toast.success(`Turned ${on ? "on" : "off"} ${saved.name}`);
      onChanged();
    } catch (e) {
      show(e);
    } finally {
      busy = false;
    }
  }
</script>

<Card.Root>
  <Card.Header>
    <Card.Title>Features</Card.Title>
    <Card.Description>
      Turn an optional feature off for everyone on this Host, Owners included.
    </Card.Description>
  </Card.Header>
  <Card.Content class="grid gap-4">
    {#each features as f (f.key)}
      <div class="grid gap-1">
        <label class="flex items-center gap-2 text-sm font-medium">
          <input
            type="checkbox"
            class="size-4 accent-primary"
            checked={f.on}
            disabled={busy || f.forced}
            onchange={(e) => toggle(f, e.currentTarget.checked)}
          />
          <span class="first-letter:uppercase">{f.name}</span>
        </label>
        <p class="pl-6 text-sm text-muted-foreground">{f.description}</p>
        {#each featureNotes(f) as note (note)}
          <p class="pl-6 text-sm text-muted-foreground">{note}</p>
        {/each}
      </div>
    {/each}
    {#if error}
      <p class="text-sm text-destructive" role="alert">{error}</p>
    {/if}
  </Card.Content>
</Card.Root>
