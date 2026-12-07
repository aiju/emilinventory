<script lang="ts">
  import { onMount } from "svelte";
  import { api, name, request, type Item } from "../lib/api";
  import { navigate, router } from "../lib/router.svelte";
  import { printLabels } from "../lib/print";
  import { effectiveSize, printDirect, printerState, readiness, type PrinterState } from "../lib/printer";
  import { app, errorToast, toast } from "../lib/state.svelte";
  import Icon from "../components/Icon.svelte";
  import PrinterStatus from "../components/PrinterStatus.svelte";

  let { id }: { id: number } = $props();

  let item = $state<Item | null>(null);
  let printer = $state<PrinterState | null>(null);
  let checked = $state(false);
  let withName = $state(true);
  // Half labels: remembered, since they tend to come in batches of small things.
  const HALF_KEY = "label-half";
  let halfPref = $state(loadHalf());
  function loadHalf(): boolean {
    try {
      return localStorage.getItem(HALF_KEY) === "1";
    } catch {
      return false;
    }
  }
  function setHalf(v: boolean) {
    halfPref = v;
    try {
      localStorage.setItem(HALF_KEY, v ? "1" : "0");
    } catch {}
  }
  let busy = $state(false);
  // Only used when the printer doesn't tell us which roll is loaded.
  let sizeKey = $state(app.config!.label_size);

  const ready = $derived(readiness(printer));
  const size = $derived(
    printer?.size ?? app.config!.label_sizes.find((s) => s.key === sizeKey) ?? app.config!.label_sizes[0],
  );
  const half = $derived(halfPref && size.halvable);
  const q = $derived(`size=${size.key}${withName ? "" : "&name=0"}${half ? "&half=1" : ""}`);
  const then = router.route.query.get("then");

  onMount(() => {
    (async () => {
      try {
        item = await api.item(id);
      } catch (e) {
        errorToast(e);
      }
      printer = await printerState().catch(() => null);
      checked = true;
      if (router.route.query.get("print") === "1") await print();
    })();
    // Keep the printer status fresh while the page is open.
    const t = setInterval(async () => {
      if (!busy) printer = await printerState().catch(() => printer);
    }, 5000);
    return () => clearInterval(t);
  });

  async function print() {
    if (busy) return;
    busy = true;
    try {
      if (ready.ready) {
        await printDirect([id], withName, half);
        toast("Printed", "ok");
      } else {
        await printLabels([id], effectiveSize(printer), withName, half);
      }
      if (then) navigate(then, { replace: true });
    } catch (e) {
      errorToast(e);
    } finally {
      busy = false;
      printer = await printerState().catch(() => printer);
    }
  }

  async function changeSize(k: string) {
    sizeKey = k;
    try {
      await request("PUT", "/api/settings/label-size", { size: k });
      app.config!.label_size = k;
    } catch (e) {
      errorToast(e);
    }
  }
</script>

<div class="page">
  <a class="back muted" href="/i/{id}"><Icon name="back" size={16} /> {item ? name(item) : id}</a>
  <h1 style="margin-top: 0.4rem">Label</h1>

  {#if checked}
    <div style="margin-top: 1rem"><PrinterStatus {printer} /></div>
  {/if}

  <div class="preview">
    <div class="paper" style="aspect-ratio: {size.width_mm} / {size.height_mm}">
      <img
        src="/api/items/{id}/label.png?{q}"
        alt="Label preview"
        style="width: {(100 * size.print_width_mm) / size.width_mm}%; aspect-ratio: {size.print_width_mm} / {size.print_height_mm}"
      />
    </div>
  </div>

  <div class="stack" style="margin-top: 1.25rem">
    {#if !printer?.size}
      <label class="field">
        <span>Label roll</span>
        <select class="input" value={sizeKey} onchange={(e) => changeSize(e.currentTarget.value)}>
          {#each app.config!.label_sizes as s (s.key)}
            <option value={s.key}>{s.name}</option>
          {/each}
        </select>
      </label>
    {/if}
    {#if !size.compact}
      <label class="check">
        <input type="checkbox" bind:checked={withName} /> Include the name
      </label>
    {/if}
    {#if size.halvable}
      <label class="check">
        <input type="checkbox" checked={halfPref} onchange={(e) => setHalf(e.currentTarget.checked)} /> Half size, for small things
        <span class="muted small">(cut the label in half)</span>
      </label>
    {/if}
  </div>

  <div class="row" style="margin-top: 1.5rem; flex-wrap: wrap">
    <button class="btn primary" onclick={print} disabled={busy || !checked}>
      <Icon name="printer" /> {busy ? "Printing…" : "Print"}
    </button>
    <div class="spacer"></div>
    {#if ready.ready}
      <button class="btn ghost small" onclick={() => printLabels([id], size, withName, half)}>System dialog</button>
    {/if}
    <a class="btn ghost small" href="/api/items/{id}/label.pdf?{q}" target="_blank" data-native>PDF</a>
    <a class="btn ghost small" href="/api/items/{id}/label.png?{q}" download="label-{id}.png" data-native>PNG</a>
  </div>
</div>

<style>
  .back {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    font-size: 0.92rem;
  }
  .preview {
    margin-top: 1rem;
    padding: 1.5rem;
    background: var(--hover);
    border-radius: var(--radius);
    display: grid;
    place-items: center;
  }
  .paper {
    width: 100%;
    max-width: 30rem;
    display: grid;
    place-items: center;
    background: #fff;
    box-shadow:
      0 0 0 1px rgb(0 0 0 / 0.08),
      0 4px 14px rgb(0 0 0 / 0.08);
    border-radius: 6px;
  }
  .paper img {
    display: block;
    image-rendering: pixelated;
  }
  .check {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    cursor: pointer;
  }
  .check .small {
    font-size: 0.85rem;
  }
  .check input {
    width: 18px;
    height: 18px;
    margin: 0;
  }
</style>
