<script lang="ts">
  // Host settings an Owner sets: SMTP, for invites, address confirmations
  // and password resets by email; yt-dlp's updates and YouTube cookies;
  // the Stream cache; and how many items of a playlist link are saved.
  import YtDlpSettings from "$lib/components/ytdlp-settings.svelte";
  import YtDlpCookiesSettings from "$lib/components/ytdlp-cookies-settings.svelte";
  import LinkSettings from "$lib/components/link-settings.svelte";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { toast } from "svelte-sonner";
  import StreamCacheSettings from "$lib/components/stream-cache-settings.svelte";
  import { getSmtp, removeSmtp, saveSmtp, sendTestMail, type Smtp, type SmtpSecurity } from "$lib/api";

  let {
    session,
    onChanged,
  }: { session: { email: string | null; user: { id: number } }; onChanged: () => void } = $props();

  let smtp = $state<Smtp | null>(null);
  let error = $state<string | null>(null);
  let busy = $state(false);

  let host = $state("");
  let port = $state(587);
  let security = $state<SmtpSecurity>("starttls");
  let username = $state("");
  // Empty keeps the saved password.
  let password = $state("");
  let from = $state("");
  // svelte-ignore state_referenced_locally
  let testTo = $state(session.email ?? "");

  const show = (e: unknown) => (error = e instanceof Error ? e.message : String(e));

  function fill(s: Smtp) {
    smtp = s;
    host = s.host;
    port = s.port || 587;
    security = s.security || "starttls";
    username = s.username;
    password = "";
    from = s.from;
  }

  getSmtp().then(fill, show);

  // The usual port for each kind of security, unless one was typed in.
  function pickSecurity(s: SmtpSecurity) {
    if ((s === "tls" && port === 587) || (s === "starttls" && port === 465)) port = s === "tls" ? 465 : 587;
    security = s;
  }

  async function run(f: () => Promise<void>) {
    busy = true;
    error = null;
    try {
      await f();
    } catch (e) {
      show(e);
    } finally {
      busy = false;
    }
  }

  const save = (e: SubmitEvent) => {
    e.preventDefault();
    return run(async () => {
      fill(await saveSmtp({ host, port, security, username, from, password: password || undefined }));
      toast.success("SMTP settings saved");
      onChanged();
    });
  };

  const remove = () =>
    run(async () => {
      await removeSmtp();
      fill(await getSmtp());
      toast.success("Saved SMTP settings removed");
      onChanged();
    });

  const test = (e: SubmitEvent) => {
    e.preventDefault();
    return run(async () => {
      await sendTestMail(testTo);
      toast.success(`Test mail sent to ${testTo}`);
    });
  };
</script>

<section class="grid max-w-2xl gap-4">
  <h1 class="text-xl font-semibold">Host settings</h1>

  {#if error}
    <p class="text-sm text-destructive" role="alert">{error}</p>
  {/if}

  <Card.Root>
    <Card.Header>
      <Card.Title>Email (SMTP)</Card.Title>
      <Card.Description>
        For invites by email, confirming Users' addresses and password resets by email. Without it, the
        web UI hides those features.
        {#if smtp && !smtp.saved && smtp.host}
          These settings come from the Host's environment until you save your own.
        {/if}
      </Card.Description>
    </Card.Header>
    <Card.Content class="grid gap-6">
      <form class="grid gap-4 sm:grid-cols-2" onsubmit={save}>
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
        <div class="flex flex-wrap gap-2 sm:col-span-2">
          <Button type="submit" disabled={busy}>Save</Button>
          {#if smtp?.saved}
            <Button type="button" variant="outline" class="text-destructive" disabled={busy} onclick={remove}>
              Remove saved settings
            </Button>
          {/if}
        </div>
      </form>

      {#if smtp?.host}
        <form class="flex flex-wrap items-end gap-2" onsubmit={test}>
          <div class="grid gap-2">
            <Label for="smtp-test-to">Send a test mail to</Label>
            <Input id="smtp-test-to" type="email" required class="min-w-64" bind:value={testTo} />
          </div>
          <Button type="submit" variant="secondary" disabled={busy}>Send test mail</Button>
          <p class="w-full text-sm text-muted-foreground">It goes out with the settings as last saved.</p>
        </form>
      {/if}
    </Card.Content>
  </Card.Root>

  <YtDlpSettings {session} />

  <YtDlpCookiesSettings />

  <StreamCacheSettings />

  <LinkSettings />
</section>
