<script lang="ts">
  // The signed-in User's own account, with their email address when the
  // Host can send email.
  import { Button } from "$lib/components/ui/button/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { toast } from "svelte-sonner";
  import { removeEmail, setEmail, type Session } from "$lib/api";

  let {
    session,
    emailEnabled,
    onSignOut,
    onChanged,
  }: { session: Session; emailEnabled: boolean; onSignOut: () => void; onChanged: () => void } = $props();

  let address = $state("");
  let error = $state<string | null>(null);
  let busy = $state(false);

  async function run(f: () => Promise<void>) {
    busy = true;
    error = null;
    try {
      await f();
      onChanged();
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      busy = false;
    }
  }

  const submit = (e: SubmitEvent) => {
    e.preventDefault();
    return run(async () => {
      await setEmail(address);
      toast.success(`A confirmation link is on its way to ${address}`);
      address = "";
    });
  };
</script>

<section class="grid gap-4">
  <h1 class="text-xl font-semibold">Account</h1>
  <dl class="grid gap-x-4 gap-y-1 text-sm sm:grid-cols-[auto_1fr]">
    <dt class="text-muted-foreground">Username</dt>
    <dd>{session.user.username}</dd>
    <dt class="text-muted-foreground">Owner</dt>
    <dd>{session.user.owner ? "Yes: holds every Permission on this Host" : "No"}</dd>
    {#if emailEnabled || session.email}
      <dt class="text-muted-foreground">Email</dt>
      <dd>
        {session.email ?? "None"}
        {#if session.pendingEmail}
          <span class="text-muted-foreground">
            · {session.pendingEmail} waits for you to open the link sent to it</span
          >
        {/if}
      </dd>
    {/if}
  </dl>

  {#if emailEnabled}
    <form class="grid max-w-md gap-2" onsubmit={submit}>
      <Label for="account-email">{session.email ? "Change email address" : "Add an email address"}</Label>
      <p class="text-sm text-muted-foreground">
        Used only to reset your password and for invites. It counts once you open the link sent to it.
      </p>
      <div class="flex flex-wrap gap-2">
        <Input id="account-email" type="email" autocomplete="email" required class="min-w-64 flex-1" bind:value={address} />
        <Button type="submit" variant="secondary" disabled={busy}>Send link</Button>
      </div>
    </form>
  {/if}
  {#if session.email || session.pendingEmail}
    <div>
      <Button variant="ghost" class="text-destructive" disabled={busy} onclick={() => run(removeEmail)}>
        Remove email address
      </Button>
    </div>
  {/if}
  {#if error}
    <p class="text-sm text-destructive" role="alert">{error}</p>
  {/if}

  <div>
    <Button variant="outline" onclick={onSignOut}>Sign out</Button>
  </div>
</section>
