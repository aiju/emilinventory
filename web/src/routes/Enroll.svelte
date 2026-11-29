<script lang="ts">
  import { onMount } from "svelte";
  import { passkeysSupported, register } from "../lib/webauthn";

  const token = location.hash.slice(1);
  let user = $state<string | null>(null);
  let error = $state("");
  let busy = $state(false);

  onMount(async () => {
    const res = await fetch("/auth/enroll/check", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ token }),
    });
    const data = await res.json().catch(() => ({}));
    if (res.ok) user = data.user;
    else error = data.error ?? "This link doesn't work.";
  });

  async function go() {
    busy = true;
    error = "";
    try {
      await register("/auth/enroll/begin", { token });
      location.replace("/");
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      busy = false;
    }
  }
</script>

<div class="center">
  <div class="mark">EMILINVENTORY</div>
  <h1>Set up a passkey</h1>
  {#if user}
    <p class="muted">
      This creates a passkey for <strong>{user}</strong> on this device. With iCloud Keychain it'll sync to your other Apple devices too.
    </p>
    {#if passkeysSupported()}
      <button class="btn primary wide big" onclick={go} disabled={busy}>{busy ? "Waiting…" : "Create passkey"}</button>
    {:else}
      <p class="err">This browser doesn't support passkeys.</p>
    {/if}
  {/if}
  {#if error}<p class="err">{error}</p>{/if}
</div>

<style>
  .center {
    max-width: 24rem;
    margin: 18vh auto 0;
    padding: 0 16px;
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }
  .mark {
    font: 600 0.8rem/1 var(--mono);
    letter-spacing: 0.06em;
    color: var(--muted);
    margin-bottom: 1rem;
  }
  .big {
    height: 48px;
    font-size: 1rem;
  }
  .err {
    color: var(--danger);
  }
</style>
