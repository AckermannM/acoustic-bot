<script lang="ts">
  // The signed-in User's own account.
  import { Button } from "$lib/components/ui/button/index.js";
  import type { Session } from "$lib/api";

  let { session, onSignOut }: { session: Session; onSignOut: () => void } = $props();
</script>

<section class="grid gap-4">
  <h1 class="text-xl font-semibold">Account</h1>
  <dl class="grid gap-x-4 gap-y-1 text-sm sm:grid-cols-[auto_1fr]">
    <dt class="text-muted-foreground">Username</dt>
    <dd>{session.user.username}</dd>
    <dt class="text-muted-foreground">Owner</dt>
    <dd>{session.user.owner ? "Yes: holds every Permission on this Host" : "No"}</dd>
  </dl>
  <div>
    <Button variant="outline" onclick={onSignOut}>Sign out</Button>
  </div>
</section>
