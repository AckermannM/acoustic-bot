<script lang="ts">
  // Sign-in, or on a fresh Host the first sign-up, which makes an Owner.
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { setUp, signIn, type Session } from "$lib/api";

  let { setup, onSignedIn }: { setup: boolean; onSignedIn: (s: Session) => void } = $props();

  let username = $state("");
  let password = $state("");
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
    <Card.Title>{setup ? "Set up this Host" : "Sign in"}</Card.Title>
    {#if setup}
      <Card.Description>
        Nobody has an account yet. The account you create now is the Owner and can do everything.
      </Card.Description>
    {/if}
  </Card.Header>
  <Card.Content>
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
      <Button type="submit" disabled={busy}>{setup ? "Create Owner account" : "Sign in"}</Button>
    </form>
  </Card.Content>
</Card.Root>
