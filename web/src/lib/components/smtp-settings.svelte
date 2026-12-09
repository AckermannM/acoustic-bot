<script lang="ts">
  // SMTP, an Owner's Host setting: for invites, address confirmations and
  // password resets by email. The password never comes back; a test mail
  // checks the settings as last saved.
  import SettingsCard from "$lib/components/settings-card.svelte";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { getSmtp, removeSmtp, saveSmtp, sendTestMail, type Smtp, type SmtpSecurity } from "$lib/api";

  let { email, onChanged }: { email: string | null; onChanged: () => void } = $props();

  let smtp = $state<Smtp | null>(null);
  let host = $state("");
  let port = $state(587);
  let security = $state<SmtpSecurity>("starttls");
  let username = $state("");
  // Empty keeps the saved password.
  let password = $state("");
  let from = $state("");
  // svelte-ignore state_referenced_locally
  let testTo = $state(email ?? "");

  function fill(s: Smtp) {
    smtp = s;
    host = s.host;
    port = s.port || 587;
    security = s.security || "starttls";
    username = s.username;
    password = "";
    from = s.from;
  }

  // The usual port for each kind of security, unless one was typed in.
  function pickSecurity(s: SmtpSecurity) {
    if ((s === "tls" && port === 587) || (s === "starttls" && port === 465)) port = s === "tls" ? 465 : 587;
    security = s;
  }
</script>

<SettingsCard
  id="smtp"
  title="Email (SMTP)"
  saved="SMTP settings saved"
  formClass="grid gap-4 sm:grid-cols-2"
  load={async () => fill(await getSmtp())}
  save={async () => {
    fill(await saveSmtp({ host, port, security, username, from, password: password || undefined }));
    onChanged();
  }}
>
  {#snippet description()}
    For invites by email, confirming Users' addresses and password resets by email. Without it, the web UI hides
    those features.
    {#if smtp && !smtp.saved && smtp.host}
      These settings come from the Host's environment until you save your own.
    {/if}
  {/snippet}
  {#snippet fields()}
    <div class="grid gap-2">
      <Label for="smtp-host">SMTP host</Label>
      <Input id="smtp-host" placeholder="smtp.example.org" autocomplete="off" required bind:value={host} />
    </div>
    <div class="grid gap-2">
      <Label for="smtp-port">Port</Label>
      <Input id="smtp-port" type="number" min={1} max={65535} required bind:value={port} />
    </div>
    <fieldset class="grid gap-2 sm:col-span-2">
      <legend class="mb-2 text-sm font-medium">Security</legend>
      <label class="flex items-center gap-2 text-sm">
        <input
          type="radio"
          name="smtp-security"
          checked={security === "starttls"}
          onchange={() => pickSecurity("starttls")}
        />
        STARTTLS (usually port 587)
      </label>
      <label class="flex items-center gap-2 text-sm">
        <input type="radio" name="smtp-security" checked={security === "tls"} onchange={() => pickSecurity("tls")} />
        Implicit TLS (usually port 465)
      </label>
    </fieldset>
    <div class="grid gap-2">
      <Label for="smtp-username">Username</Label>
      <Input id="smtp-username" autocomplete="off" bind:value={username} />
    </div>
    <div class="grid gap-2">
      <Label for="smtp-password">Password</Label>
      <Input
        id="smtp-password"
        type="password"
        autocomplete="new-password"
        placeholder={smtp?.passwordSet ? "Unchanged" : ""}
        bind:value={password}
      />
    </div>
    <div class="grid gap-2 sm:col-span-2">
      <Label for="smtp-from">Sender</Label>
      <Input id="smtp-from" placeholder="acoustic-bot <bot@example.org>" required bind:value={from} />
    </div>
  {/snippet}
  {#snippet actions({ busy, run })}
    {#if smtp?.saved}
      <Button
        type="button"
        variant="outline"
        class="text-destructive"
        disabled={busy}
        onclick={() =>
          run(async () => {
            await removeSmtp();
            fill(await getSmtp());
            onChanged();
          }, "Saved SMTP settings removed")}
      >
        Remove saved settings
      </Button>
    {/if}
  {/snippet}
  {#snippet children({ busy, run })}
    {#if smtp?.host}
      <form
        class="flex flex-wrap items-end gap-2"
        onsubmit={(e) => {
          e.preventDefault();
          return run(() => sendTestMail(testTo), `Test mail sent to ${testTo}`);
        }}
      >
        <div class="grid gap-2">
          <Label for="smtp-test-to">Send a test mail to</Label>
          <Input id="smtp-test-to" type="email" required class="min-w-64" bind:value={testTo} />
        </div>
        <Button type="submit" variant="secondary" disabled={busy}>Send test mail</Button>
        <p class="w-full text-sm text-muted-foreground">It goes out with the settings as last saved.</p>
      </form>
    {/if}
  {/snippet}
</SettingsCard>
