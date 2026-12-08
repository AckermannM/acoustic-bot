<script lang="ts" module>
  /** Runs a change to a setting: busy meanwhile, its error shown, done toasted. */
  export type Run = (change: () => Promise<unknown>, done: string) => Promise<void>;
  /** What a settings card gives the snippets it shows. */
  export type SettingsContext = { busy: boolean; loaded: boolean; run: Run };
</script>

<script lang="ts">
  // One Host setting's card: what it is, its form with a Save button, and
  // an error line. It loads the setting once and saves it with the form;
  // the fields, and the state they bind, belong to whoever uses it.
  import type { Snippet } from "svelte";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import { toast } from "svelte-sonner";

  let {
    title,
    description,
    load,
    save,
    saved,
    intro,
    fields,
    actions,
    children,
    formClass = "grid gap-4",
  }: {
    title: string;
    description: Snippet;
    /** Reads the setting into the fields' state. */
    load: () => Promise<unknown>;
    /** Saves the fields' state, and reads back what was saved. */
    save: () => Promise<unknown>;
    /** The toast once saved. */
    saved: string;
    /** Shown above the form, such as the setting's state. */
    intro?: Snippet<[SettingsContext]>;
    fields: Snippet<[SettingsContext]>;
    /** More buttons beside Save. */
    actions?: Snippet<[SettingsContext]>;
    /** Shown below the form. */
    children?: Snippet<[SettingsContext]>;
    formClass?: string;
  } = $props();

  let loaded = $state(false);
  let busy = $state(false);
  let error = $state<string | null>(null);

  const show = (e: unknown) => (error = e instanceof Error ? e.message : String(e));

  // svelte-ignore state_referenced_locally
  load().then(() => (loaded = true), show);

  const run: Run = async (change, done) => {
    busy = true;
    error = null;
    try {
      await change();
      toast.success(done);
    } catch (e) {
      show(e);
    } finally {
      busy = false;
    }
  };

  function submit(e: SubmitEvent) {
    e.preventDefault();
    return run(save, saved);
  }

  const context = $derived({ busy, loaded, run });
</script>

<Card.Root>
  <Card.Header>
    <Card.Title>{title}</Card.Title>
    <Card.Description>{@render description()}</Card.Description>
  </Card.Header>
  <Card.Content class="grid gap-6">
    {#if error}
      <p class="text-sm text-destructive" role="alert">{error}</p>
    {/if}
    {@render intro?.(context)}
    <form class={formClass} onsubmit={submit}>
      {@render fields(context)}
      <div class="flex flex-wrap gap-2 sm:col-span-2">
        <Button type="submit" disabled={busy || !loaded}>Save</Button>
        {@render actions?.(context)}
      </div>
    </form>
    {@render children?.(context)}
  </Card.Content>
</Card.Root>
