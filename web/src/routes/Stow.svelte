<script lang="ts">
  import { onMount } from "svelte";
  import { api, ApiError, name, pathString, quantity, type BarcodeResult, type Item } from "../lib/api";
  import IconView from "../components/IconView.svelte";
  import { navigate } from "../lib/router.svelte";
  import { interpret, type ScanResult } from "../lib/scanner";
  import { printAuto, printDirect, printerState, readiness } from "../lib/printer";
  import { app, errorToast } from "../lib/state.svelte";
  import { tint } from "../lib/tint";
  import { beep, rememberContainer, unlockAudio } from "../lib/util";
  import ContainerPicker from "../components/ContainerPicker.svelte";
  import CodeEntry from "../components/CodeEntry.svelte";
  import CreateForm from "../components/CreateForm.svelte";
  import Icon from "../components/Icon.svelte";
  import ItemRow from "../components/ItemRow.svelte";
  import ScannerView from "../components/ScannerView.svelte";
  import Sheet from "../components/Sheet.svelte";

  let { id }: { id: number } = $props();

  interface LogEntry {
    key: number;
    item: Item;
    what: "new" | "moved" | "already";
    from?: string;
    prevParent?: number | null;
    undone?: boolean;
  }

  let target = $state<Item | null>(null);
  let error = $state("");
  let log = $state<LogEntry[]>([]);
  let view = $state<ReturnType<typeof ScannerView>>();
  let status = $state<{ text: string; kind: "ok" | "error" | "info" } | null>(null);
  let busy = $state(false);
  let logKey = 0;
  let toPrint = $state<number[]>([]);

  async function printPending() {
    const ids = toPrint;
    toPrint = [];
    try {
      const how = await printAuto(ids);
      if (how === "printer") say(ids.length === 1 ? "Label printed" : `${ids.length} labels printed`, "ok");
    } catch (e) {
      toPrint = [...ids, ...toPrint];
      say(e instanceof Error ? e.message : String(e), "error");
    }
  }

  // New items' labels print straight away when the printer is connected;
  // otherwise they wait for the "Print labels" button (system dialog).
  async function printNew(it: Item) {
    const s = await printerState().catch(() => null);
    if (!readiness(s).ready) {
      toPrint = [...toPrint, it.id];
      return;
    }
    try {
      await printDirect([it.id]);
    } catch (e) {
      toPrint = [...toPrint, it.id];
      say(`Label for ${name(it)} didn't print: ${e instanceof Error ? e.message : e}`, "error");
    }
  }

  // Dialogs. While any is open, scanning pauses.
  let containerAsk = $state<Item | null>(null);
  let choose = $state<BarcodeResult | null>(null);
  let create = $state<{ barcode?: string; result?: BarcodeResult } | null>(null);
  let switching = $state(false);
  const paused = $derived(!!(containerAsk || choose || create || switching || busy));

  onMount(async () => {
    try {
      const t = await api.item(id);
      if (t.kind !== "container") {
        error = `${name(t)} isn't a container.`;
        return;
      }
      target = t;
      rememberContainer(t.id);
    } catch (e) {
      error = e instanceof ApiError && e.status === 404 ? `There's no item ${id}.` : String(e);
    }
  });

  function say(text: string, kind: "ok" | "error" | "info") {
    status = { text, kind };
    beep(kind);
    view?.flash(kind);
  }

  function addLog(e: Omit<LogEntry, "key">) {
    log = [{ ...e, key: ++logKey }, ...log];
  }

  async function moveHere(it: Item) {
    if (!target) return;
    if (it.parent_id === target.id) {
      say(`${name(it)} is already here.`, "info");
      addLog({ item: it, what: "already" });
      return;
    }
    const from = it.path.length ? it.path[it.path.length - 1].name : undefined;
    const res = await api.move(it.id, target.id);
    say(`${name(it)} → ${name(target)}`, "ok");
    addLog({ item: res.item, what: "moved", from, prevParent: res.previous_parent_id });
    target.child_count++;
  }

  async function onscan(r: ScanResult) {
    if (!target || paused) return;
    busy = true;
    try {
      const s = interpret(r);
      if (s.kind === "item") {
        let it: Item;
        try {
          it = await api.item(s.id);
        } catch (e) {
          if (e instanceof ApiError && e.status === 404) return say(`There's no item ${s.id}.`, "error");
          throw e;
        }
        if (it.deleted_at) return say(`${name(it)} (${it.id}) is in the trash.`, "error");
        if (it.id === target.id) return say(`That's ${name(target)} itself.`, "info");
        if (it.kind === "container") {
          beep("info");
          view?.flash("info");
          containerAsk = it;
          return;
        }
        await moveHere(it);
      } else if (s.kind === "barcode") {
        const res = await api.barcode(s.code);
        if (res.items.length === 1 && res.items[0].kind === "item") {
          await moveHere(res.items[0]);
        } else if (res.items.length >= 1) {
          beep("info");
          choose = res;
        } else {
          beep("info");
          create = { barcode: res.code, result: res };
        }
      } else {
        say("That code isn't an inventory label.", "error");
      }
    } catch (e) {
      say(e instanceof Error ? e.message : String(e), "error");
    } finally {
      busy = false;
    }
  }

  async function undo(e: LogEntry) {
    try {
      if (e.what === "new") await api.remove(e.item.id);
      else if (e.what === "moved") await api.move(e.item.id, e.prevParent ?? null);
      e.undone = true;
      log = [...log];
      if (target) target.child_count--;
    } catch (err) {
      errorToast(err);
    }
  }

  function switchTo(c: Item) {
    target = c;
    rememberContainer(c.id);
    history.replaceState(history.state, "", `/stow/${c.id}`);
    say(`Now stowing into ${name(c)}`, "info");
  }

  function closeDialogs() {
    containerAsk = null;
    choose = null;
    create = null;
    switching = false;
  }
</script>

<svelte:window onpointerdown={unlockAudio} />

<div class="screen">
  {#if error}
    <div class="page">
      <h1>Can't stow here</h1>
      <p class="muted" style="margin-top: 0.5rem">{error}</p>
      <a class="btn" href="/" style="margin-top: 1rem">Back</a>
    </div>
  {:else if target}
    <header class="tinted" style={tint(target)}>
      <a class="btn ghost icon" href="/i/{target.id}" aria-label="Done"><Icon name="x" /></a>
      <div class="target">
        <div class="lbl">Stowing into</div>
        <div class="tname"><IconView item={target} size="inline" /> {name(target)} <span class="id-chip">{target.id}</span></div>
        {#if target.path.length}<div class="tpath">{pathString(target)}</div>{/if}
      </div>
      <button class="btn small" onclick={() => (switching = true)}>Switch</button>
    </header>

    {#if switching}
      <div class="camoff"></div>
    {:else}
      <ScannerView bind:this={view} {onscan} {paused} hint="Scan labels or barcodes of things to put in here" />
    {/if}

    <div class="below">
      {#if status}
        <p class="status {status.kind}">{status.text}</p>
      {/if}

      <CodeEntry {onscan} />

      <div class="row buttons" style="margin-top: 0.75rem">
        <button class="btn" onclick={() => (create = {})}><Icon name="plus" /> New item</button>
        {#if toPrint.length}
          <button class="btn mark" onclick={printPending}>
            <Icon name="printer" /> Print {toPrint.length === 1 ? "label" : `${toPrint.length} labels`}
          </button>
        {/if}
        <div class="spacer"></div>
        <a class="btn primary" href="/i/{target.id}">Done</a>
      </div>

      {#if log.length}
        <h2 style="margin-top: 1.25rem">This session</h2>
        <div class="list log">
          {#each log as e (e.key)}
            <div class="entry" class:undone={e.undone}>
              <span class="tag {e.what}">{e.what === "new" ? "New" : e.what === "moved" ? "Moved" : "Here"}</span>
              <a class="ename" href="/i/{e.item.id}">
                {name(e.item)}
                {#if quantity(e.item) !== null}<span class="qty">×{quantity(e.item)}</span>{/if}
                {#if e.what === "moved"}<span class="muted"> from {e.from ?? "no location"}</span>{/if}
              </a>
              <span class="id-chip">{e.item.id}</span>
              {#if e.what !== "already" && !e.undone}
                <button class="btn ghost icon small" aria-label="Undo" onclick={() => undo(e)}><Icon name="undo" size={18} /></button>
              {:else if e.undone}
                <span class="muted small">undone</span>
              {/if}
            </div>
          {/each}
        </div>
      {/if}
    </div>
  {/if}
</div>

{#if containerAsk && target}
  <Sheet title="That's a container" onclose={closeDialogs}>
    <p>
      You scanned <strong>{name(containerAsk)}</strong>{containerAsk.path.length ? ` (in ${pathString(containerAsk)})` : ""}. Did you mean to put it
      inside <strong>{name(target)}</strong>?
    </p>
    <div class="choices">
      <button
        class="btn wide primary"
        onclick={async () => {
          const c = containerAsk!;
          closeDialogs();
          busy = true;
          try {
            await moveHere(c);
          } catch (e) {
            say(e instanceof Error ? e.message : String(e), "error");
          } finally {
            busy = false;
          }
        }}>Put it inside {name(target)}</button
      >
      <button
        class="btn wide"
        onclick={() => {
          const c = containerAsk!;
          closeDialogs();
          switchTo(c);
        }}>Stow into {name(containerAsk)} instead</button
      >
      <button class="btn wide ghost" onclick={closeDialogs}>Cancel</button>
    </div>
  </Sheet>
{/if}

{#if choose && target}
  <Sheet title="Which one?" onclose={closeDialogs}>
    <p class="muted" style="margin-bottom: 0.75rem">
      {choose.items.length === 1 ? "A container has" : `${choose.items.length} things have`} barcode
      <span class="mono">{choose.code}</span>. Pick the one you're holding:
    </p>
    <div class="list">
      {#each choose.items as it (it.id)}
        <ItemRow
          item={it}
          href={null}
          onclick={async () => {
            closeDialogs();
            busy = true;
            try {
              await moveHere(it);
            } catch (e) {
              say(e instanceof Error ? e.message : String(e), "error");
            } finally {
              busy = false;
            }
          }}
        />
      {/each}
    </div>
    <button
      class="btn wide"
      style="margin-top: 0.75rem"
      onclick={() => {
        const res = choose!;
        choose = null;
        create = { barcode: res.code, result: res };
      }}><Icon name="plus" /> It's another one: add a new item</button
    >
  </Sheet>
{/if}

{#if create && target}
  {@const sug = create.result?.suggestion ?? (create.result?.items[0] ? { source: "", name: name(create.result.items[0]), description: (create.result.items[0].fields.description as string) ?? "" } : null)}
  <Sheet title={create.barcode ? "New item from barcode" : "New item"} onclose={closeDialogs}>
    {#if create.barcode && !sug}
      <p class="muted nf">
        Barcode <span class="mono">{create.barcode}</span> isn't in any public database we know. Give it a name:
      </p>
    {/if}
    <CreateForm
      parent={target}
      lockParent
      values={sug ? { name: sug.name, description: sug.description ?? "" } : {}}
      barcodes={create.barcode ? [create.barcode] : []}
      imageURL={create.result?.suggestion?.image_url ?? null}
      source={create.result?.suggestion?.source ?? null}
      oncancel={closeDialogs}
      onsaved={(it, { print }) => {
        closeDialogs();
        say(`Added ${name(it)} (${it.id})`, "ok");
        addLog({ item: it, what: "new" });
        if (target) target.child_count++;
        if (print) printNew(it);
      }}
    />
  </Sheet>
{/if}

{#if switching}
  <ContainerPicker
    title="Stow into…"
    startScanning
    onclose={closeDialogs}
    onpick={(c) => {
      closeDialogs();
      if (c) switchTo(c);
    }}
  />
{/if}

<style>
  .screen {
    min-height: 100dvh;
    display: flex;
    flex-direction: column;
  }
  header {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.4rem 0.75rem 0.5rem 0.4rem;
  }
  header .btn.ghost {
    color: inherit;
  }
  header .lbl,
  header .tpath {
    color: inherit;
    opacity: 0.75;
  }
  header .id-chip {
    color: inherit;
    border-color: currentColor;
  }
  .target {
    flex: 1;
    min-width: 0;
  }
  .lbl {
    font-size: 0.72rem;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--muted);
    font-weight: 600;
  }
  .tname {
    font-weight: 650;
    font-size: 1.08rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .tpath {
    font-size: 0.82rem;
    color: var(--muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .camoff {
    aspect-ratio: 4 / 3;
    max-height: 62dvh;
    background: #000;
  }
  .below {
    padding: 0.85rem 16px calc(1.5rem + var(--safe-b));
    max-width: 44rem;
    margin: 0 auto;
    width: 100%;
  }
  .status {
    padding: 0.6rem 0.85rem;
    border-radius: var(--radius);
    margin-bottom: 0.85rem;
    font-weight: 550;
  }
  .status.ok {
    background: var(--mark);
    color: var(--mark-fg);
  }
  .status.error {
    background: var(--err-soft);
    color: var(--err-ink);
  }
  .status.info {
    background: var(--hover);
  }
  .log {
    margin-top: 0.5rem;
  }
  .entry {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    padding: 0.5rem 0.1rem;
    border-bottom: 1px solid var(--line);
    min-height: 48px;
  }
  .entry.undone .ename {
    text-decoration: line-through;
    color: var(--muted);
  }
  .ename {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .tag {
    font-size: 0.7rem;
    font-weight: 650;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    padding: 0.12rem 0.4rem;
    border-radius: 4px;
    background: var(--hover);
    color: var(--muted);
    flex: none;
    width: 3.8rem;
    text-align: center;
  }
  .tag.new {
    background: var(--ok-soft);
    color: var(--ok-ink);
  }
  .tag.moved {
    background: var(--accent-soft);
    color: var(--accent-ink);
  }
  .small {
    font-size: 0.8rem;
  }
  .choices {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    margin-top: 1rem;
  }
  .nf {
    margin-bottom: 1rem;
  }
</style>
