<script lang="ts">
  // What a link with a one-time token opens: an invite to choose a
  // username and password, a password reset, or an email confirmation.
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { acceptInvite, confirmEmail, resetPassword, type Session } from "$lib/api";
  import type { TokenLink } from "$lib/token-links";

  let {
    link,
    onSignedIn,
    onDone,
  }: {
    link: TokenLink;
    /** After an invite or reset, which sign the User in. */
    onSignedIn: (s: Session) => void;
    /** Leaves for the rest of the web UI. */
    onDone: () => void;
  } = $props();

  let username = $state("");
  let password = $state("");
  let error = $state<string | null>(null);
  let busy = $state(false);
  // For an email confirmation: null while it runs.
  let confirmed = $state<boolean | null>(null);

  const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

  $effect(() => {
    if (link.kind !== "confirmEmail") return;
    confirmEmail(link.token).then(
      () => (confirmed = true),
      (e) => {
        error = message(e);
        confirmed = false;
      },
    );
  });

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    error = null;
    try {
      onSignedIn(
        link.kind === "invite"
          ? await acceptInvite(link.token, username, password)
          : await resetPassword(link.token, password),
      );
    } catch (err) {
      error = message(err);
    } finally {
      busy = false;
    }
  }
</script>

<Card.Root class="mx-auto w-full max-w-sm">
  {#if link.kind === "confirmEmail"}
    <Card.Header>
      <Card.Title>Confirm your email address</Card.Title>
    </Card.Header>
    <Card.Content class="grid gap-4">
      {#if confirmed === null}
        <p class="text-sm text-muted-foreground" role="status">Confirming…</p>
      {:else if confirmed}
        <p class="text-sm" role="status">Your email address is confirmed.</p>
      {:else}
        <p class="text-sm text-destructive" role="alert">{error}</p>
      {/if}
      <Button variant="outline" onclick={onDone}>Go to acoustic-bot</Button>
    </Card.Content>
  {:else}
    <Card.Header>
      <Card.Title>{link.kind === "invite" ? "Create your account" : "Choose a new password"}</Card.Title>
      <Card.Description>
        {link.kind === "invite"
          ? "You're invited to this Host. Choose a username and password."
          : "This link works once. Your other sign-ins end when you save."}
      </Card.Description>
    </Card.Header>
    <Card.Content>
      <form class="grid gap-4" onsubmit={submit}>
        {#if link.kind === "invite"}
          <div class="grid gap-2">
            <Label for="token-username">Username</Label>
            <Input id="token-username" autocomplete="username" required bind:value={username} />
          </div>
        {/if}
        <div class="grid gap-2">
          <Label for="token-password">{link.kind === "invite" ? "Password" : "New password"}</Label>
          <Input
            id="token-password"
            type="password"
            autocomplete="new-password"
            minlength={8}
            required
            bind:value={password}
          />
        </div>
        {#if error}
          <p class="text-sm text-destructive" role="alert">{error}</p>
        {/if}
        <Button type="submit" disabled={busy}>
          {link.kind === "invite" ? "Create account" : "Save password"}
        </Button>
      </form>
    </Card.Content>
  {/if}
</Card.Root>
