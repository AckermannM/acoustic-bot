<script lang="ts">
  // YouTube cookies for yt-dlp, an optional Owner setting, off by default
  // (PRD 3.1). Once saved they are never shown again, only replaced or
  // removed.
  import SettingsCard from "$lib/components/settings-card.svelte";
  import YtDlpOffNote from "$lib/components/ytdlp-off-note.svelte";
  import type { Features } from "$lib/features";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { getYtDlpCookies, removeYtDlpCookies, saveYtDlpCookies } from "$lib/api";

  let { features }: { features: Features } = $props();

  let set = $state(false);
  let cookies = $state("");

  function fill(c: { set: boolean }) {
    set = c.set;
    cookies = "";
  }
</script>

<SettingsCard
  title="YouTube cookies"
  saved="YouTube cookies saved"
  load={async () => fill(await getYtDlpCookies())}
  save={async () => fill(await saveYtDlpCookies(cookies))}
>
  {#snippet description()}
    Optional, and off unless you paste some. yt-dlp then sends them with every download, which can get past some of
    YouTube's checks.
  {/snippet}
  {#snippet intro({ loaded })}
    <YtDlpOffNote {features} />
    <p class="rounded-md border border-destructive/50 p-3 text-sm" role="note">
      <strong>Throwaway account only, it can be banned.</strong> Never use your own Google account: acoustic-bot
      never asks for anyone's Google login. See
      <a
        class="underline"
        href="https://github.com/yt-dlp/yt-dlp/wiki/FAQ#how-do-i-pass-cookies-to-yt-dlp"
        target="_blank"
        rel="noreferrer">yt-dlp's wiki</a
      > for how to export cookies.
    </p>
    {#if loaded}
      <p class="text-sm text-muted-foreground">
        {set ? "Cookies are set. They are never shown again; paste new ones to replace them." : "No cookies are set."}
      </p>
    {/if}
  {/snippet}
  {#snippet fields()}
    <div class="grid gap-2">
      <Label for="ytdlp-cookies">Cookies (Netscape cookies.txt format)</Label>
      <textarea
        id="ytdlp-cookies"
        class="min-h-28 rounded-md border bg-transparent px-3 py-2 font-mono text-xs"
        autocomplete="off"
        spellcheck="false"
        required
        bind:value={cookies}
      ></textarea>
    </div>
  {/snippet}
  {#snippet actions({ busy, run })}
    {#if set}
      <Button
        type="button"
        variant="outline"
        class="text-destructive"
        disabled={busy}
        onclick={() => run(async () => fill(await removeYtDlpCookies()), "YouTube cookies removed")}
      >
        Remove cookies
      </Button>
    {/if}
  {/snippet}
</SettingsCard>
