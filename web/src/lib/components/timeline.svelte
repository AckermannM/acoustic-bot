<script lang="ts">
  // How far into what plays an Instance is, and how long it is. The Host
  // reports where playback was at a given moment; between its events the
  // timeline moves on from there by itself, and snaps to each new report.
  // With onseek, a Track of known length can be dragged; it seeks on
  // release.
  import { onDestroy } from "svelte";
  import type { Instance } from "$lib/api";
  import { Slider } from "$lib/components/ui/slider/index.js";
  import { formatTime } from "$lib/utils";

  let {
    status,
    onseek,
  }: { status: Instance["status"]; onseek?: (positionMs: number) => Promise<unknown> } = $props();

  // While what plays buffers, it has no audio yet: the position holds.
  const moving = $derived(
    status.playing !== null && status.state === "connected" && !status.paused && !status.buffering,
  );
  // When playback was at the reported position. It may be a moment ahead,
  // when the audio of a new Track is about to start; until then it holds.
  const measured = $derived(Date.parse(status.positionAt) || Date.now());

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
  const total = $derived(status.playing && status.duration > 0 ? status.duration : null);

  // The position being dragged to, shown until the Host confirms the seek.
  // The slider also reports a value with nobody touching it, whenever it
  // snaps the position it's given to a step or into a shorter Track; taken
  // as a drag, that froze the timeline. So only a pointer pressed on the
  // slider drags it.
  let held = false;
  let dragging = $state<number | null>(null);
  const shown = $derived(dragging ?? elapsed);

  function drag(positionMs: number) {
    if (held) dragging = positionMs;
  }

  // On release, or a key: show the target until the seek is answered.
  function seek(positionMs: number) {
    held = false;
    if (!onseek) return;
    dragging = positionMs;
    onseek(positionMs).finally(() => {
      if (!held) dragging = null;
    });
  }
</script>

<div class="flex w-full items-center gap-2 text-xs text-muted-foreground tabular-nums">
  <span class="w-12 text-right">{formatTime(status.playing ? shown : null)}</span>
  {#if onseek && total !== null}
    <Slider
      type="single"
      class="flex-1"
      min={0}
      max={total}
      step={1000}
      thumbLabel="Position in what plays"
      value={shown}
      onpointerdown={() => (held = true)}
      onValueChange={drag}
      onValueCommit={seek}
    />
  {:else}
    <div
      class="h-1 flex-1 overflow-hidden rounded-full bg-muted"
      role="progressbar"
      aria-label="Position in what plays"
      aria-valuemin={0}
      aria-valuemax={total ?? undefined}
      aria-valuenow={status.playing ? elapsed : undefined}
      aria-valuetext={status.playing
        ? `${formatTime(elapsed)} of ${total === null ? "unknown" : formatTime(total)}`
        : "Nothing playing"}
    >
      <div
        class="h-full bg-foreground/70"
        style:width={total === null ? "0%" : `${(elapsed / total) * 100}%`}
      ></div>
    </div>
  {/if}
  <span class="w-12">{formatTime(total)}</span>
</div>
