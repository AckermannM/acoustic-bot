<script lang="ts">
  // The signed-in User's own Voice identities: the ones the bot
  // recognises them by in chat, and a code to link another.
  import ConfirmDialog from "$lib/components/confirm-dialog.svelte";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import {
    createLinkCode,
    listOwnVoiceIdentities,
    unlinkOwnVoiceIdentity,
    type LinkCode,
    type VoiceIdentity,
  } from "$lib/api";
  import { whereItCounts } from "$lib/voice-identities";

  let identities = $state<VoiceIdentity[] | null>(null);
  let code = $state<LinkCode | null>(null);
  let error = $state<string | null>(null);

  const show = (e: unknown) => (error = e instanceof Error ? e.message : String(e));

  async function refresh() {
    try {
      identities = await listOwnVoiceIdentities();
    } catch (e) {
      show(e);
    }
  }
  refresh();

  async function newCode() {
    error = null;
    try {
      code = await createLinkCode();
    } catch (e) {
      show(e);
    }
  }

  async function unlink(v: VoiceIdentity) {
    const yes = await confirmDialog?.ask({
      title: `Unlink ${v.uid} on ${whereItCounts(v)}?`,
      description: "The bot stops recognising you from it.",
      action: "Unlink",
    });
    if (!yes) return;
    error = null;
    try {
      await unlinkOwnVoiceIdentity(v.id);
    } catch (e) {
      show(e);
    }
    await refresh();
  }

  // While a code is shown, watch for the link to arrive from chat.
  $effect(() => {
    if (!code) return;
    const before = identities?.length ?? 0;
    const until = new Date(code.expiresAt).getTime();
    const timer = setInterval(async () => {
      if (Date.now() > until) {
        code = null;
        return;
      }
      try {
        const now = await listOwnVoiceIdentities();
        if (now.length > before) {
          identities = now;
          code = null;
        }
      } catch {
        // keep the code; the next tick tries again
      }
    }, 3000);
    return () => clearInterval(timer);
  });

  const expires = (c: LinkCode) =>
    new Date(c.expiresAt).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });

  let confirmDialog = $state<ConfirmDialog>();
</script>

<section class="grid gap-4">
  {#if error}
    <p class="text-sm text-destructive" role="alert">{error}</p>
  {/if}

  <Card.Root>
    <Card.Header>
      <Card.Title>Voice identities</Card.Title>
      <Card.Description>
        The bot recognises you by these identities in chat, where they give you your Permissions, and
        in voice channels, where your Sounds play. A Fluxer account counts in every community of its
        installation.
      </Card.Description>
    </Card.Header>
    <Card.Content class="grid gap-4">
      {#if identities && identities.length > 0}
        <ul class="grid gap-1 text-sm">
          {#each identities as v (v.id)}
            <li class="flex items-center justify-between gap-2">
              <div class="grid">
                <span>{whereItCounts(v)}</span>
                <code class="break-all text-xs text-muted-foreground">{v.uid}</code>
              </div>
              <Button
                size="sm"
                variant="ghost"
                class="text-destructive"
                aria-label="Unlink {v.uid} on {whereItCounts(v)}"
                onclick={() => unlink(v)}
              >
                Unlink
              </Button>
            </li>
          {/each}
        </ul>
      {:else if identities}
        <p class="text-sm text-muted-foreground">None linked yet.</p>
      {/if}

      {#if code}
        <div class="grid gap-1 rounded-md border p-3 text-sm">
          <p>
            Send this to an Instance on TeamSpeak or Fluxer in a private message, so that nobody else
            can use it:
          </p>
          <p><code class="text-base font-semibold select-all">!link {code.code}</code></p>
          <p class="text-muted-foreground">
            The code works once, until {expires(code)}. If the Instance uses another command prefix,
            use that instead of <code>!</code>.
          </p>
        </div>
      {/if}
      <div>
        <Button size="sm" onclick={newCode}>{code ? "New code" : "Link a Voice identity"}</Button>
      </div>
    </Card.Content>
  </Card.Root>
</section>

<ConfirmDialog bind:this={confirmDialog} />
