<script lang="ts">
  // Asking the User to confirm what can't be undone, such as a delete, in
  // the look of the Library's delete dialog rather than the browser's own
  // confirm box.
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";

  /** What the dialog asks: the question, what follows, and the button that confirms. */
  type Question = { title: string; description: string; action: string };

  let asked = $state<(Question & { answer: (yes: boolean) => void }) | null>(null);

  /** Opens the dialog; resolves true once the User confirms, false if they don't. */
  export function ask(q: Question): Promise<boolean> {
    asked?.answer(false);
    return new Promise((answer) => (asked = { ...q, answer }));
  }

  function close(yes: boolean) {
    const q = asked;
    asked = null;
    q?.answer(yes);
  }
</script>

<Dialog.Root open={asked !== null} onOpenChange={(o) => !o && close(false)}>
  <Dialog.Content>
    {#if asked}
      <Dialog.Header>
        <Dialog.Title>{asked.title}</Dialog.Title>
        <Dialog.Description>{asked.description}</Dialog.Description>
      </Dialog.Header>
      <Dialog.Footer>
        <Button type="button" variant="outline" onclick={() => close(false)}>Cancel</Button>
        <Button type="button" variant="destructive" onclick={() => close(true)}>{asked.action}</Button>
      </Dialog.Footer>
    {/if}
  </Dialog.Content>
</Dialog.Root>
