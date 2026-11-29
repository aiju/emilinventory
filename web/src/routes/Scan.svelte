<script lang="ts">
  import { api, ApiError, type Item } from "../lib/api";
  import { back, navigate } from "../lib/router.svelte";
  import { interpret, type ScanResult } from "../lib/scanner";
  import { beep, unlockAudio } from "../lib/util";
  import Icon from "../components/Icon.svelte";
  import ItemRow from "../components/ItemRow.svelte";
  import ScannerView from "../components/ScannerView.svelte";

  let view = $state<ReturnType<typeof ScannerView>>();
  let message = $state<{ text: string; kind: "error" | "info" } | null>(null);
  let choices = $state<Item[] | null>(null);
  let busy = $state(false);
  let typed = $state("");

  function fail(text: string) {
    message = { text, kind: "error" };
    beep("error");
    view?.flash("error");
  }

  async function open(id: number) {
    try {
      const it = await api.item(id);
      beep("ok");
      view?.flash("ok");
      navigate(`/i/${it.id}`);
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) fail(`There's no item ${id}.`);
      else fail(e instanceof Error ? e.message : String(e));
    }
  }

  async function onscan(r: ScanResult) {
    if (busy) return;
    busy = true;
    message = null;
    choices = null;
    try {
      const s = interpret(r);
      if (s.kind === "item") {
        await open(s.id);
      } else if (s.kind === "barcode") {
        const res = await api.barcode(s.code);
        if (res.items.length === 1) {
          beep("ok");
          navigate(`/i/${res.items[0].id}`);
        } else if (res.items.length > 1) {
          beep("info");
          view?.flash("info");
          choices = res.items;
        } else {
          fail(
            res.suggestion
              ? `“${res.suggestion.name}” (${res.code}) isn't in the inventory.`
              : `Barcode ${res.code} isn't in the inventory.`,
          );
        }
      } else {
        fail("That code isn't an inventory label.");
      }
    } catch (e) {
      fail(e instanceof Error ? e.message : String(e));
    } finally {
      busy = false;
    }
  }
</script>

<svelte:window onpointerdown={unlockAudio} />

<div class="screen">
  <header>
    <button class="btn ghost icon" onclick={() => back()} aria-label="Close"><Icon name="x" /></button>
    <h3>Scan</h3>
    <div class="spacer"></div>
  </header>

  <ScannerView bind:this={view} {onscan} hint="Point at a label or a product barcode" />

  <div class="below">
    {#if message}
      <p class="msg {message.kind}">{message.text}</p>
    {/if}
    {#if choices}
      <h2>Several things have this barcode</h2>
      <div class="list" style="margin-top: 0.5rem">
        {#each choices as c (c.id)}
          <ItemRow item={c} />
        {/each}
      </div>
    {/if}
    <form
      class="typed"
      onsubmit={(e) => {
        e.preventDefault();
        const id = Number(typed.trim());
        if (id) open(id);
      }}
    >
      <input class="input mono" bind:value={typed} inputmode="numeric" placeholder="Or type an ID" maxlength="5" />
      <button class="btn" type="submit">Open</button>
    </form>
  </div>
</div>

<style>
  .screen {
    min-height: 100dvh;
    display: flex;
    flex-direction: column;
  }
  header {
    display: flex;
    align-items: center;
    gap: 0.25rem;
    padding: 0.25rem 0.5rem;
    height: 52px;
  }
  header h3 {
    font-size: 1.05rem;
  }
  .below {
    padding: 1rem 16px calc(1rem + var(--safe-b));
    max-width: 44rem;
    margin: 0 auto;
    width: 100%;
  }
  .msg {
    padding: 0.65rem 0.85rem;
    border-radius: var(--radius);
    margin-bottom: 1rem;
  }
  .msg.error {
    background: color-mix(in srgb, var(--danger) 12%, transparent);
    color: var(--danger);
  }
  .typed {
    display: flex;
    gap: 0.5rem;
    margin-top: 0.5rem;
  }
  .typed input {
    max-width: 12rem;
  }
</style>
