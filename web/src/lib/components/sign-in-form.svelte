<script lang="ts">
  // Sign-in, or on a fresh Host the first sign-up, which makes an Owner.
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { emailPasswordReset, setUp, signIn, type Session } from "$lib/api";

  let {
    setup,
    resetByEmail,
    onSignedIn,
  }: { setup: boolean; resetByEmail: boolean; onSignedIn: (s: Session) => void } = $props();

  let username = $state("");
  let password = $state("");

  // Forgot the password: how to reset it, and a reset by email when the
  // Host can send email and its Feature switch is on.
  let forgot = $state(false);
  let login = $state("");
  let resetSent = $state(false);

  async function sendReset(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    error = null;
    try {
      await emailPasswordReset(login);
      resetSent = true;
    } catch (err) {
      error = err instanceof Error ? err.message : String(err);
    } finally {
      busy = false;
    }
  }
  let error = $state<string | null>(null);
  let busy = $state(false);

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    error = null;
    try {
      onSignedIn(await (setup ? setUp : signIn)(username, password));
    } catch (err) {
      error = err instanceof Error ? err.message : String(err);
    } finally {
      busy = false;
    }
  }
</script>

<Card.Root class="mx-auto w-full max-w-sm">
  <Card.Header>
    <Card.Title>{setup ? "Set up this Host" : forgot ? "Reset your password" : "Sign in"}</Card.Title>
    {#if setup}
      <Card.Description>
        This Host has no Users yet. You become its Owner and can do everything.
      </Card.Description>
    {/if}
  </Card.Header>
  <Card.Content>
    {#if forgot}
      <div class="grid gap-4">
        <p class="text-sm text-muted-foreground">
          Send <code>!reset</code> to an Instance in a private message, on TeamSpeak or Fluxer, from a linked
          Voice identity, and it answers with a reset link; or ask an Admin for one.
        </p>
        {#if resetByEmail}
          {#if resetSent}
            <p class="text-sm" role="status">
              If that account has a confirmed email address, a reset link is on its way to it.
            </p>
          {:else}
            <form class="grid gap-2" onsubmit={sendReset}>
              <Label for="reset-login">Or get a link by email: username or email address</Label>
              <Input id="reset-login" autocomplete="username" required bind:value={login} />
              <Button type="submit" variant="secondary" disabled={busy}>Send reset link</Button>
            </form>
          {/if}
        {/if}
        {#if error}
          <p class="text-sm text-destructive" role="alert">{error}</p>
        {/if}
        <Button variant="ghost" onclick={() => ((forgot = false), (error = null))}>Back to sign-in</Button>
      </div>
    {:else}
    <form class="grid gap-4" onsubmit={submit}>
      <div class="grid gap-2">
        <Label for="username">Username</Label>
        <Input id="username" autocomplete="username" required bind:value={username} />
      </div>
      <div class="grid gap-2">
        <Label for="password">Password</Label>
        <Input
          id="password"
          type="password"
          autocomplete={setup ? "new-password" : "current-password"}
          minlength={setup ? 8 : undefined}
          required
          bind:value={password}
        />
      </div>
      {#if error}
        <p class="text-sm text-destructive" role="alert">{error}</p>
      {/if}
      <Button type="submit" disabled={busy}>{setup ? "Become the Owner" : "Sign in"}</Button>
      {#if !setup}
        <Button
          variant="link"
          class="justify-self-start px-0"
          onclick={() => ((forgot = true), (error = null), (resetSent = false))}
        >
          Forgot your password?
        </Button>
      {/if}
    </form>
    {/if}
  </Card.Content>
</Card.Root>
