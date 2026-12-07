<script lang="ts">
  // How far into what plays an Instance is, and how long it is. The Host
  // reports where playback was at a given moment; between its events the
  // timeline moves on from there by itself, and snaps to each new report.
  import { onDestroy } from "svelte";
  import type { Instance } from "$lib/api";

  let { status }: { status: Instance["status"] } = $props();

  const moving = $derived(status.playing !== null && status.state === "connected" && !status.paused);
  // When the reported position was measured, by this browser's clock; a
  // Host clock ahead of it counts from now.
  const measured = $derived(Math.min(Date.parse(status.positionAt) || Date.now(), Date.now()));

  let now = $state(Date.now());
  let frame = 0;
  function tick() {
    now = Date.now();
    frame = requestAnimationFrame(tick);
  }
  $effect(() => {
    if (!moving) return;
    frame = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(frame);
  });
  onDestroy(() => cancelAnimationFrame(frame));

  const elapsed = $derived.by(() => {
    if (!status.playing) return 0;
    const at = status.position + (moving ? Math.max(now - measured, 0) : 0);
    return status.duration > 0 ? Math.min(at, status.duration) : at;
  });

  function format(ms: number) {
    const s = Math.floor(ms / 1000);
    const h = Math.floor(s / 3600);
    const m = Math.floor((s % 3600) / 60);
    const ss = String(s % 60).padStart(2, "0");
    return h > 0 ? `${h}:${String(m).padStart(2, "0")}:${ss}` : `${m}:${ss}`;
  }
</script>

<div class="flex w-full items-center gap-2 text-xs text-muted-foreground tabular-nums">
  <span class="w-12 text-right">{status.playing ? format(elapsed) : "–:––"}</span>
  <div
    class="h-1 flex-1 overflow-hidden rounded-full bg-muted"
    role="progressbar"
    aria-label="Position in the Track"
    aria-valuemin={0}
    aria-valuemax={status.duration || undefined}
    aria-valuenow={status.playing ? elapsed : undefined}
    aria-valuetext={status.playing ? `${format(elapsed)} of ${status.duration ? format(status.duration) : "unknown"}` : "Nothing playing"}
  >
    <div
      class="h-full bg-foreground/70"
      style:width={status.duration > 0 ? `${(elapsed / status.duration) * 100}%` : "0%"}
    ></div>
  </div>
  <span class="w-12">{status.playing && status.duration > 0 ? format(status.duration) : "–:––"}</span>
</div>
