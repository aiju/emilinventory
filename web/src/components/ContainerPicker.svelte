<script lang="ts">
  import { onMount } from "svelte";
  import { api, name, pathString, type Item } from "../lib/api";
  import { interpret, type ScanResult } from "../lib/scanner";
  import { beep, isTouch, recentContainers, rememberContainer, unlockAudio } from "../lib/util";
  import Icon from "./Icon.svelte";
  import ItemRow from "./ItemRow.svelte";
  import ScannerView from "./ScannerView.svelte";
  import Sheet from "./Sheet.svelte";

  let {
    title = "Choose a container",
    exclude = null,
    allowNone = false,
    onpick,
    onclose,
    startScanning = false,
  }: {
    title?: string;
    /** an item that must not be picked, nor anything inside it */
    exclude?: number | null;
    allowNone?: boolean;
    onpick: (c: Item | null) => void;
    onclose: () => void;
    startScanning?: boolean;
  } = $props();

  let all = $state<Item[]>([]);
  let q = $state("");
  // svelte-ignore state_referenced_locally
  let scanning = $state(startScanning);
  let scanError = $state("");
  let input = $state<HTMLInputElement>();
  let scannerView = $state<ReturnType<typeof ScannerView>>();

  const allowed = (c: Item) => c.id !== exclude && !c.path.some((p) => p.id === exclude);

  const shown = $derived.by(() => {
    const terms = q.toLowerCase().split(/\s+/).filter(Boolean);
    const recent = recentContainers();
    const recency = (c: Item) => {
      const i = recent.indexOf(c.id);
      return i < 0 ? 999 : i;
    };
    let list = all.filter(allowed);
    if (!terms.length) {
      return [...list].sort((a, b) => recency(a) - recency(b)).slice(0, 100);
    }
    // Matches on the container's own name beat matches on its location.
    const score = (c: Item) => {
      const n = name(c).toLowerCase();
      if (terms.every((t) => n.startsWith(t) || n.includes(" " + t))) return 0;
      if (terms.every((t) => n.includes(t))) return 1;
      return 2;
    };
    list = list.filter((c) => {
      const hay = `${name(c)} ${pathString(c)} ${c.id}`.toLowerCase();
      return terms.every((t) => hay.includes(t));
    });
    return list
      .map((c) => ({ c, s: score(c), r: recency(c) }))
      .sort((a, b) => a.s - b.s || a.r - b.r || name(a.c).localeCompare(name(b.c)))
      .map((x) => x.c)
      .slice(0, 100);
  });

  onMount(async () => {
    all = await api.containers();
    if (!isTouch && !scanning) input?.focus();
  });

  function pick(c: Item | null) {
    if (c) rememberContainer(c.id);
    onpick(c);
  }

  async function onscan(r: ScanResult) {
    const s = interpret(r);
    if (s.kind !== "item") {
      scanError = "That's not an inventory label.";
      beep("error");
      scannerView?.flash("error");
      return;
    }
    try {
      const it = await api.item(s.id);
      if (it.kind !== "container") {
        scanError = `${name(it)} (${it.id}) isn't a container.`;
      } else if (it.deleted_at) {
        scanError = `${name(it)} is in the trash.`;
      } else if (!allowed(it)) {
        scanError = "Can't put something inside itself.";
      } else {
        beep("ok");
        pick(it);
        return;
      }
    } catch {
      scanError = `No item ${s.id}.`;
    }
    beep("error");
    scannerView?.flash("error");
  }
</script>

<Sheet {title} {onclose}>
  <div class="top">
    <input
      class="input"
      type="search"
      placeholder="Search containers"
      bind:value={q}
      bind:this={input}
      autocomplete="off"
      onkeydown={(e) => {
        if (e.key === "Enter" && shown.length) pick(shown[0]);
      }}
    />
    <button
      class="btn"
      class:primary={scanning}
      onclick={() => {
        unlockAudio();
        scanning = !scanning;
        scanError = "";
      }}
    >
      <Icon name="scan" /> Scan
    </button>
  </div>

  {#if scanning}
    <div class="scan">
      <ScannerView bind:this={scannerView} compact onscan={onscan} hint="Point at a container's label" />
      {#if scanError}<p class="err">{scanError}</p>{/if}
    </div>
  {/if}

  <div class="list">
    {#if allowNone && !q}
      <button class="none" onclick={() => pick(null)}>
        <Icon name="x" size={18} /> No location
      </button>
    {/if}
    {#each shown as c (c.id)}
      <ItemRow item={c} href={null} onclick={() => pick(c)} />
    {:else}
      <p class="empty">{all.length ? "No matching containers." : "No containers yet."}</p>
    {/each}
  </div>
</Sheet>

<style>
  .top {
    display: flex;
    gap: 0.5rem;
    margin-bottom: 0.75rem;
  }
  .scan {
    margin-bottom: 0.75rem;
  }
  .err {
    color: var(--danger);
    margin-top: 0.5rem;
    font-size: 0.92rem;
  }
  .none {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    width: 100%;
    padding: 0.85rem 0.25rem 0.85rem 0.65rem;
    border: 0;
    border-bottom: 1px solid var(--line);
    background: none;
    color: var(--muted);
    cursor: pointer;
    text-align: left;
  }
  .none:hover {
    background: var(--hover);
  }
</style>
