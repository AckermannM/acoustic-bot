<script lang="ts">
  // A folder's name as an edit box on its row, as in a file explorer:
  // Enter or leaving the box saves, Esc cancels. What went wrong, such as a
  // name taken beside it, shows under the box and editing goes on.
  import { Input } from "$lib/components/ui/input/index.js";

  let {
    initial,
    label,
    onSave,
    onCancel,
  }: {
    /** The name the box starts with, all selected. */
    initial: string;
    /** What the box is for, for screen readers. */
    label: string;
    /** Saves name; resolves to what went wrong, or null once saved. */
    onSave: (name: string) => Promise<string | null>;
    onCancel: () => void;
  } = $props();

  const errorId = $props.id();
  // svelte-ignore state_referenced_locally
  let name = $state(initial);
  let error = $state<string | null>(null);
  let saving = false;
  // The name last refused, so leaving the box doesn't try it again.
  let refused: string | null = null;
  // Once saved or cancelled the box goes away: losing focus then is no save.
  let done = false;

  function grab(input: HTMLInputElement) {
    input.focus();
    input.select();
  }

  async function save() {
    if (saving || done) return;
    saving = true;
    try {
      const tried = name;
      error = await onSave(tried);
      done = error === null;
      refused = error === null ? null : tried;
    } finally {
      saving = false;
    }
  }

  function onkeydown(e: KeyboardEvent) {
    if (e.key === "Enter" && !e.isComposing) {
      e.preventDefault();
      save();
    } else if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      done = true;
      onCancel();
    }
  }
</script>

<div class="grid gap-1 py-0.5">
  <Input
    {@attach grab}
    class="h-7"
    aria-label={label}
    aria-invalid={error !== null}
    aria-describedby={error ? errorId : undefined}
    autocomplete="off"
    data-1p-ignore
    data-lpignore="true"
    data-bwignore
    maxlength={255}
    bind:value={name}
    oninput={() => (error = null)}
    {onkeydown}
    onblur={() => name !== refused && save()}
  />
  {#if error}
    <p id={errorId} class="text-xs font-normal text-destructive" role="alert">{error}</p>
  {/if}
</div>
