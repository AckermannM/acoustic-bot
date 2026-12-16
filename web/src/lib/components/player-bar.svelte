<script lang="ts">
  // The player for the Instance picked in the header: what it plays, the
  // timeline, and, with playback control, its controls and volume. A Sound
  // playing over the music shows with a Stop for those who may play one.
  import AudioLinesIcon from "@lucide/svelte/icons/audio-lines";
  import ListMusicIcon from "@lucide/svelte/icons/list-music";
  import Loader2Icon from "@lucide/svelte/icons/loader-2";
  import LibraryIcon from "@lucide/svelte/icons/library-big";
  import PauseIcon from "@lucide/svelte/icons/pause";
  import PlayIcon from "@lucide/svelte/icons/play";
  import RepeatIcon from "@lucide/svelte/icons/repeat";
  import Repeat1Icon from "@lucide/svelte/icons/repeat-1";
  import ShuffleIcon from "@lucide/svelte/icons/shuffle";
  import SkipBackIcon from "@lucide/svelte/icons/skip-back";
  import SkipForwardIcon from "@lucide/svelte/icons/skip-forward";
  import SquareIcon from "@lucide/svelte/icons/square";
  import Volume2Icon from "@lucide/svelte/icons/volume-2";
  import { Button } from "$lib/components/ui/button/index.js";
  import Timeline from "$lib/components/timeline.svelte";
  import { Slider } from "$lib/components/ui/slider/index.js";
  import * as Tooltip from "$lib/components/ui/tooltip/index.js";
  import {
    nextOnInstance,
    previousOnInstance,
    pauseInstance,
    resumeInstance,
    saveNowPlaying,
    seekInstance,
    setInstanceVolume,
    setRepeat,
    setShuffle,
    stopInstance,
    stopSound,
    type Instance,
    type RepeatMode,
  } from "$lib/api";
  import { bufferingText } from "$lib/buffering";
  import type { Instances } from "$lib/instances.svelte";
  import { isOn, type Features } from "$lib/features";
  import { toast } from "svelte-sonner";

  let { instances, features }: { instances: Instances; /** Which Feature switches are on, by key. */ features: Features } =
    $props();

  let error = $state<string | null>(null);
  // The volume being dragged to, shown until the Host confirms it.
  let dragging = $state<number | null>(null);

  // The repeat button steps through the modes in the order !repeat does.
  const nextRepeat: Record<RepeatMode, RepeatMode> = { off: "one", one: "playlist", playlist: "off" };
  const repeatNames: Record<RepeatMode, string> = { off: "off", one: "this Track", playlist: "the Playlist" };

  // Saves the Stream that plays to the Library, from the Stream cache.
  let saving = $state(false);
  async function save(i: Instance) {
    error = null;
    saving = true;
    try {
      const { track, added } = await saveNowPlaying(i.id);
      toast.success(added ? `Saved ${track.title} to the Library` : `${track.title} is in the Library already`);
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      saving = false;
    }
  }

  async function act(f: () => Promise<Instance>) {
    error = null;
    try {
      instances.replace(await f());
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }
</script>

{#if instances.selected}
  {@const i = instances.selected}
  {@const st = i.status}
  {@const control = i.permissions.includes("playback.control") && st.state !== "disconnected"}
  {@const pausable = st.playing !== null && !st.paused}
  {@const soundStoppable = isOn(features, "soundboard") && i.permissions.includes("sounds.play")}
  <div class="grid items-center gap-x-6 gap-y-2 sm:grid-cols-[1fr_2fr_1fr]">
    <div class="min-w-0 text-sm">
      {#if st.playing}
        <p class="truncate font-medium">{st.playing.title}</p>
        <p class="truncate text-muted-foreground">
          {st.playing.station
            ? "Station · live"
            : st.playing.stream
              ? [st.playing.artist, "Stream"].filter(Boolean).join(" · ")
              : st.playing.artist}{st.paused
            ? " · paused"
            : st.state === "reconnecting"
              ? " · paused while reconnecting"
              : ""}
        </p>
        {#if st.buffering}
          <p class="flex items-center gap-1 text-xs text-muted-foreground" role="status">
            <Loader2Icon class="size-3 shrink-0 animate-spin" aria-hidden="true" />
            <span class="truncate">{bufferingText(st.buffering, st.playing.title)}</span>
          </p>
        {/if}
        {#if st.playing.stream && isOn(features, "downloads") && i.permissions.includes("links.download")}
          <Button size="sm" variant="outline" class="mt-1" disabled={saving} onclick={() => save(i)}>
            <LibraryIcon aria-hidden="true" />
            Save to Library
          </Button>
        {/if}
      {:else}
        <p class="text-muted-foreground">
          {st.state === "disconnected" ? `${i.name} isn't connected` : "Nothing playing"}
        </p>
      {/if}
      {#if st.playlist}
        <p class="flex items-center gap-1 text-xs text-muted-foreground">
          <ListMusicIcon class="size-3 shrink-0" aria-hidden="true" />
          <span class="truncate">{st.playlist.name}</span>
          {#if st.playlist.position > 0}
            <span class="shrink-0 tabular-nums">· {st.playlist.position}/{st.playlist.length}</span>
          {/if}
        </p>
      {/if}
      {#if st.sound}
        <p class="flex items-center gap-1 text-xs">
          <AudioLinesIcon class="size-3 shrink-0" aria-hidden="true" />
          <span class="truncate">Sound: {st.sound.name}</span>
          {#if soundStoppable}
            <Button
              size="icon-xs"
              variant="ghost"
              aria-label={`Stop the Sound ${st.sound.name}`}
              title="Stop the Sound"
              onclick={() => act(() => stopSound(i.id))}
            >
              <SquareIcon />
            </Button>
          {/if}
        </p>
      {/if}
    </div>

    <div class="grid justify-items-center gap-1">
      {#if control}
        <div class="flex items-center gap-1">
          <Tooltip.Root>
            <Tooltip.Trigger>
              {#snippet child({ props })}
                <Button
                  {...props}
                  size="icon-sm"
                  variant={st.shuffle ? "secondary" : "ghost"}
                  aria-label="Shuffle the Playlist"
                  aria-pressed={st.shuffle}
                  onclick={() => act(() => setShuffle(i.id, !st.shuffle))}
                >
                  <ShuffleIcon />
                </Button>
              {/snippet}
            </Tooltip.Trigger>
            <Tooltip.Content>Shuffle the Playlist: {st.shuffle ? "on" : "off"}</Tooltip.Content>
          </Tooltip.Root>
          <Tooltip.Root>
            <Tooltip.Trigger>
              {#snippet child({ props })}
                <Button
                  {...props}
                  size="icon-sm"
                  variant="ghost"
                  aria-label="Previous"
                  onclick={() => act(() => previousOnInstance(i.id))}
                >
                  <SkipBackIcon />
                </Button>
              {/snippet}
            </Tooltip.Trigger>
            <Tooltip.Content>Previous; after 3 s, from the start</Tooltip.Content>
          </Tooltip.Root>
          <Tooltip.Root>
            <Tooltip.Trigger>
              {#snippet child({ props })}
                <Button
                  {...props}
                  size="icon-sm"
                  variant="ghost"
                  aria-label="Stop"
                  disabled={!st.playing}
                  onclick={() => act(() => stopInstance(i.id))}
                >
                  <SquareIcon />
                </Button>
              {/snippet}
            </Tooltip.Trigger>
            <Tooltip.Content>Stop</Tooltip.Content>
          </Tooltip.Root>
          <Tooltip.Root>
            <Tooltip.Trigger>
              {#snippet child({ props })}
                <Button
                  {...props}
                  size="icon-sm"
                  variant="ghost"
                  aria-label={pausable ? "Pause" : "Play"}
                  disabled={!st.playing}
                  onclick={() => act(() => (pausable ? pauseInstance(i.id) : resumeInstance(i.id)))}
                >
                  {#if pausable}
                    <PauseIcon />
                  {:else}
                    <PlayIcon />
                  {/if}
                </Button>
              {/snippet}
            </Tooltip.Trigger>
            <Tooltip.Content>{pausable ? "Pause" : "Play"}</Tooltip.Content>
          </Tooltip.Root>
          <Tooltip.Root>
            <Tooltip.Trigger>
              {#snippet child({ props })}
                <Button
                  {...props}
                  size="icon-sm"
                  variant="ghost"
                  aria-label="Next"
                  disabled={!st.playing && st.queue.length === 0 && !st.playlist}
                  onclick={() => act(() => nextOnInstance(i.id))}
                >
                  <SkipForwardIcon />
                </Button>
              {/snippet}
            </Tooltip.Trigger>
            <Tooltip.Content>Next</Tooltip.Content>
          </Tooltip.Root>
          <Tooltip.Root>
            <Tooltip.Trigger>
              {#snippet child({ props })}
                <Button
                  {...props}
                  size="icon-sm"
                  variant={st.repeat === "off" ? "ghost" : "secondary"}
                  aria-label="Repeat: {repeatNames[st.repeat]}"
                  aria-pressed={st.repeat !== "off"}
                  onclick={() => act(() => setRepeat(i.id, nextRepeat[st.repeat]))}
                >
                  {#if st.repeat === "one"}
                    <Repeat1Icon />
                  {:else}
                    <RepeatIcon />
                  {/if}
                </Button>
              {/snippet}
            </Tooltip.Trigger>
            <Tooltip.Content>Repeat: {repeatNames[st.repeat]}</Tooltip.Content>
          </Tooltip.Root>
        </div>
      {:else if st.state !== "disconnected" && (st.shuffle || st.repeat !== "off")}
        <p class="text-xs text-muted-foreground">
          {[
            st.shuffle && "Shuffle",
            st.repeat === "one" && "Repeat one",
            st.repeat === "playlist" && "Repeat Playlist",
          ].filter(Boolean).join(" · ")}
        </p>
      {/if}
      <Timeline status={st} onseek={control ? (ms) => act(() => seekInstance(i.id, ms)) : undefined} />
      {#if error}
        <p class="text-xs text-destructive" role="alert">{error}</p>
      {/if}
    </div>

    <div class="flex items-center gap-2 sm:justify-end">
      {#if control}
        <Volume2Icon class="size-4 text-muted-foreground" aria-hidden="true" />
        <Slider
          type="single"
          class="w-28"
          min={0}
          max={100}
          thumbLabel="Volume"
          value={dragging ?? i.volume}
          onValueChange={(v) => (dragging = v)}
          onValueCommit={(v) => act(() => setInstanceVolume(i.id, v)).finally(() => (dragging = null))}
        />
        <span class="w-10 text-xs text-muted-foreground tabular-nums">{dragging ?? i.volume} %</span>
      {/if}
    </div>
  </div>
{/if}
