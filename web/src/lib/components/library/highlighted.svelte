<script lang="ts">
  // Text with the letters a search matched in bold, at the positions the
  // Host returned; plain text without them.
  import { highlight } from "$lib/highlight";

  let { text, matches }: { text: string; matches?: number[] } = $props();
</script>

{#if matches && matches.length > 0}
  <!-- On one line: whitespace between the runs would show as spaces. -->
  {#each highlight(text, matches) as run, i (i)}{#if run.matched}<strong class="font-bold">{run.text}</strong>{:else}{run.text}{/if}{/each}
{:else}
  {text}
{/if}
