<script lang="ts">
  // A link the User asked to play, queue or save, while its Link job runs:
  // the phase it is in, with a spinner, and Cancel. It shows until the
  // request answers, which is when the first item can play, the job failed
  // or it was cancelled. A playlist is offered first: its name, how many
  // items it has and how many will be queued, with Cancel and the action
  // to confirm it; once confirmed, the phase shows again.
  import Loader2Icon from "@lucide/svelte/icons/loader-2";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import type { LinkJob, Offer } from "$lib/api";
  import { offerText, phaseText } from "$lib/link-jobs";

  let { title, link, job, cancelling, offer = null, action = "Continue", oncancel, onconfirm }: {
    /** What the request does, such as "Playing the link"; null while none runs. */
    title: string | null;
    link: string;
    /** The job's latest state, null until heard of. */
    job: LinkJob | null;
    /** Whether Cancel was asked for and the request hasn't answered yet. */
    cancelling: boolean;
    /** The playlist the job offers, while it waits for the User to confirm it. */
    offer?: Offer | null;
    /** What confirming the offer does, such as "Queue". */
    action?: string;
    oncancel: () => void;
    onconfirm?: () => void;
  } = $props();
</script>

<Dialog.Root open={title !== null} onOpenChange={(o) => !o && oncancel()}>
  <Dialog.Content showCloseButton={false}>
    {#if offer}
      <Dialog.Header>
        <Dialog.Title>{action} the playlist {offer.playlist}?</Dialog.Title>
        <Dialog.Description>{offerText(offer)}</Dialog.Description>
      </Dialog.Header>
      <p class="text-sm break-all text-muted-foreground">{link}</p>
      <Dialog.Footer>
        <Button type="button" variant="outline" onclick={oncancel}>Cancel</Button>
        <Button type="button" onclick={onconfirm}>{action}</Button>
      </Dialog.Footer>
    {:else}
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
    {/if}
  </Dialog.Content>
</Dialog.Root>
