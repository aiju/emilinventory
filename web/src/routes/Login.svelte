<script lang="ts">
  import { router } from "../lib/router.svelte";
  import { login, passkeysSupported } from "../lib/webauthn";

  let error = $state("");
  let busy = $state(false);

  function safeNext(): string {
    const n = router.route.query.get("next") ?? "/";
    return n.startsWith("/") && !n.startsWith("//") ? n : "/";
  }

  async function go() {
    busy = true;
    error = "";
    try {
      await login();
      location.replace(safeNext());
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      busy = false;
    }
  }
</script>

<div class="center">
  <div class="mark">EMILINVENTORY</div>
  <h1>Sign in</h1>
  {#if router.route.query.get("next")?.startsWith("/oauth/")}
    <p class="muted">An app wants to connect to your inventory. Sign in first.</p>
  {/if}
  {#if !passkeysSupported()}
    <p class="err">This browser doesn't support passkeys.</p>
  {:else}
    <button class="btn primary wide big" onclick={go} disabled={busy}>{busy ? "Waiting for passkey…" : "Sign in with passkey"}</button>
  {/if}
  {#if error}<p class="err">{error}</p>{/if}
  <p class="muted small">New device? Sign in with a passkey from your iCloud Keychain, or add one from Settings on a device that's already signed in.</p>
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
  .small {
    font-size: 0.85rem;
  }
</style>
