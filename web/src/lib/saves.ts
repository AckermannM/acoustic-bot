// Playlist saves the User confirmed on this page, each followed in a
// persistent toast ("Saving ‹Name›: 12 of 87") with Cancel, which turns
// into the save's summary once it ends. A save runs in the background on
// the Host, so this outlives the Queue page, as the toasts do.
import { toast } from "svelte-sonner";
import { cancelLinkJob, type LinkJob } from "./api";
import { onLinkJob, phaseText, saveSummary } from "./link-jobs";

const ended = (j: LinkJob) => j.phase === "done" || j.phase === "failed" || j.phase === "cancelled";

/** Follows the playlist save job in a toast, from its latest state known. */
export function followSave(latest: LinkJob) {
  const id = `link-job-${latest.id}`;
  let stop = () => {};
  const show = (j: LinkJob) => {
    if (ended(j)) {
      stop();
      const s = saveSummary(j);
      toast[s.tone](s.text, { id, duration: 10000, action: undefined });
      return;
    }
    toast.loading(j.phase === "saving" ? phaseText(j) : `Saving ${j.playlist ?? j.link}…`, {
      id,
      duration: Infinity,
      action: {
        label: "Cancel",
        // A save that ended meanwhile can't be cancelled; its summary follows anyway.
        onClick: () => void cancelLinkJob(latest.id).catch(() => {}),
      },
    });
  };
  stop = onLinkJob((j) => {
    if (j.id === latest.id) show(j);
  });
  show(latest);
}
