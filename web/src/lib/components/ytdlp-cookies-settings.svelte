<script lang="ts">
  // YouTube cookies for yt-dlp, an optional Owner setting, off by default
  // (PRD 3.1). Once saved they are never shown again, only replaced or
  // removed.
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { toast } from "svelte-sonner";
  import { getYtDlpCookies, removeYtDlpCookies, saveYtDlpCookies } from "$lib/api";

  let set = $state(false);
  let loaded = $state(false);
  let cookies = $state("");
  let busy = $state(false);
  let error = $state<string | null>(null);

  const show = (e: unknown) => (error = e instanceof Error ? e.message : String(e));

  getYtDlpCookies().then((c) => {
    set = c.set;
    loaded = true;
  }, show);

  async function run(f: () => Promise<{ set: boolean }>, done: string) {
    busy = true;
    error = null;
    try {
      set = (await f()).set;
      cookies = "";
      toast.success(done);
    } catch (err) {
      show(err);
    } finally {
      busy = false;
    }
  }

  const save = (e: SubmitEvent) => {
    e.preventDefault();
    return run(() => saveYtDlpCookies(cookies), "YouTube cookies saved");
  };
</script>

<Card.Root>
  <Card.Header>
    <Card.Title>YouTube cookies</Card.Title>
    <Card.Description>
      Optional, and off unless you paste some. yt-dlp then sends them with every download, which can get past
      some of YouTube's checks.
    </Card.Description>
  </Card.Header>
  <Card.Content class="grid gap-4">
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
    {#if error}
      <p class="text-sm text-destructive" role="alert">{error}</p>
    {/if}
    {#if loaded}
      <p class="text-sm text-muted-foreground">
        {set ? "Cookies are set. They are never shown again; paste new ones to replace them." : "No cookies are set."}
      </p>
    {/if}
    <form class="grid gap-4" onsubmit={save}>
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
      <div class="flex flex-wrap gap-2">
        <Button type="submit" disabled={busy || !loaded}>Save</Button>
        {#if set}
          <Button
            type="button"
            variant="outline"
            class="text-destructive"
            disabled={busy}
            onclick={() => run(removeYtDlpCookies, "YouTube cookies removed")}
          >
            Remove cookies
          </Button>
        {/if}
      </div>
    </form>
  </Card.Content>
</Card.Root>
