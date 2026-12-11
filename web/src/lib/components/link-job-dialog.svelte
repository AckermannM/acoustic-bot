<script lang="ts">
  // A link the User asked to play or queue, while its Link job runs: the
  // phase it is in, with a spinner, and Cancel. It shows until the request
  // answers, which is when the first item can play, the job failed or it
  // was cancelled.
  import Loader2Icon from "@lucide/svelte/icons/loader-2";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import type { LinkJob } from "$lib/api";
  import { phaseText } from "$lib/link-jobs";

  let { title, link, job, cancelling, oncancel }: {
    /** What the request does, such as "Playing the link"; null while none runs. */
    title: string | null;
    link: string;
    /** The job's latest state, null until heard of. */
    job: LinkJob | null;
    /** Whether Cancel was asked for and the request hasn't answered yet. */
    cancelling: boolean;
    oncancel: () => void;
  } = $props();
</script>

<Dialog.Root open={title !== null} onOpenChange={(o) => !o && oncancel()}>
  <Dialog.Content showCloseButton={false}>
    <Dialog.Header>
      <Dialog.Title>{title}</Dialog.Title>
      <Dialog.Description class="break-all">{link}</Dialog.Description>
    </Dialog.Header>
    <p class="flex items-center gap-2 text-sm" role="status">
      <Loader2Icon class="size-4 shrink-0 animate-spin" />
      {cancelling ? "Cancelling…" : phaseText(job)}
    </p>
    <Dialog.Footer>
      <Button type="button" variant="outline" disabled={cancelling} onclick={oncancel}>Cancel</Button>
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>
