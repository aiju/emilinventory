<script lang="ts">
  import { onMount } from "svelte";
  import { api, ApiError, name, quantity, type Item } from "../lib/api";
  import { iconOf, parseIcon } from "../lib/icon";
  import IconView from "../components/IconView.svelte";
  import { navigate } from "../lib/router.svelte";
  import { app, errorToast, toast } from "../lib/state.svelte";
  import { tint } from "../lib/tint";
  import { ago, plural } from "../lib/util";
  import ContainerPicker from "../components/ContainerPicker.svelte";
  import FieldsForm from "../components/FieldsForm.svelte";
  import Icon from "../components/Icon.svelte";
  import ItemRow from "../components/ItemRow.svelte";
  import Path from "../components/Path.svelte";
  import PhotoStrip from "../components/PhotoStrip.svelte";
  import Sheet from "../components/Sheet.svelte";

  let { id }: { id: number } = $props();

  let item = $state<Item | null>(null);
  let children = $state<Item[]>([]);
  let notFound = $state(false);
  let editing = $state(false);
  let values = $state<Record<string, unknown>>({});
  let barcodes = $state<string[]>([]);
  let saving = $state(false);
  let moving = $state(false);
  let deleting = $state(false);

  const isContainer = $derived(item?.kind === "container");
  const heroIcon = $derived(item ? iconOf(item) : parseIcon(undefined));
  const fields = $derived(app.config?.fields ?? []);
  const childContainers = $derived(children.filter((c) => c.kind === "container"));
  const childItems = $derived(children.filter((c) => c.kind === "item"));

  async function load() {
    try {
      item = await api.item(id);
      document.title = `${name(item)} · Inventory`;
      children = item.kind === "container" && !item.deleted_at ? await api.children(id) : [];
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) notFound = true;
      else errorToast(e);
    }
  }

  onMount(() => {
    load();
    return () => {
      document.title = "Inventory";
      saveQty();
    };
  });

  // The +/− buttons change the number on screen at once and save after a
  // short pause, so a few taps make one history entry rather than several.
  let pendingQty = $state<number | null>(null);
  let qtyTimer: ReturnType<typeof setTimeout> | undefined;
  let qtySaving: Promise<void> | null = null;
  const shownQty = $derived(pendingQty ?? (item ? quantity(item) : null));

  function bump(d: number) {
    const n = Math.max(0, (shownQty ?? 0) + d);
    pendingQty = n;
    clearTimeout(qtyTimer);
    qtyTimer = setTimeout(saveQty, 800);
  }

  async function saveQty() {
    clearTimeout(qtyTimer);
    while (qtySaving) await qtySaving;
    const n = pendingQty;
    if (!item || n === null) return;
    if (n === quantity(item)) {
      pendingQty = null;
      return;
    }
    qtySaving = (async () => {
      try {
        item = await api.update(item!.id, { fields: { quantity: n }, expect_rev: item!.rev });
      } catch (e) {
        errorToast(e);
        if (pendingQty === n) pendingQty = null;
      }
    })();
    await qtySaving;
    qtySaving = null;
    if (pendingQty === n) pendingQty = null;
  }

  async function startEdit() {
    await saveQty();
    if (!item) return;
    values = { ...item.fields };
    barcodes = (item.barcodes ?? []).map((b) => b.code);
    editing = true;
  }

  async function save() {
    if (!item || saving) return;
    saving = true;
    try {
      const patch: Record<string, unknown> = {};
      for (const f of fields) patch[f.key] = values[f.key] ?? "";
      item = await api.update(item.id, {
        fields: patch,
        barcodes: barcodes.map((code) => ({ code })),
        expect_rev: item.rev,
      });
      editing = false;
    } catch (e) {
      errorToast(e);
    } finally {
      saving = false;
    }
  }

  async function moveTo(c: Item | null) {
    if (!item) return;
    moving = false;
    try {
      const res = await api.move(item.id, c?.id ?? null);
      const prev = res.previous_parent_id;
      item = res.item;
      toast(c ? `Moved into ${name(c)}` : "Removed from its container", "ok", {
        label: "Undo",
        run: async () => {
          await api.move(id, prev);
          load();
        },
      });
    } catch (e) {
      errorToast(e);
    }
  }

  async function convert() {
    if (!item) return;
    const to = isContainer ? "item" : "container";
    try {
      item = await api.update(item.id, { kind: to });
      children = [];
      if (to === "container") load();
    } catch (e) {
      errorToast(e);
    }
  }

  async function remove(contents: "" | "move_up" | "recursive") {
    if (!item) return;
    const it = item;
    deleting = false;
    try {
      await api.remove(it.id, contents);
      toast(`${name(it)} moved to the trash`, "info", {
        label: "Undo",
        run: async () => {
          await api.restore(it.id);
          navigate(`/i/${it.id}`);
        },
      });
      navigate(it.parent_id ? `/i/${it.parent_id}` : "/", { replace: true });
    } catch (e) {
      errorToast(e);
    }
  }

  async function restore() {
    if (!item) return;
    try {
      item = await api.restore(item.id);
      load();
    } catch (e) {
      errorToast(e);
    }
  }

  function text(v: unknown): string {
    return v === undefined || v === null ? "" : String(v);
  }
</script>

<div class="page" style={item ? tint(item) : ""}>
  {#if notFound}
    <h1>No item {id}</h1>
    <p class="muted" style="margin-top: 0.5rem">This ID hasn't been used yet.</p>
    <a class="btn" href="/" style="margin-top: 1rem">Back to search</a>
  {:else if item}
    <div class="hero">
      <div class="top">
        <Path path={item.path} />
        <span class="id-chip big">{item.id}</span>
      </div>
      {#if !editing}
        <h1 class="title">
          {#if heroIcon.kind === "text"}
            <span class="emoji" class:wide={heroIcon.wide}><IconView {item} size="lg" /></span>
          {/if}
          {name(item)}
          {#if shownQty !== null}<span class="qty">×{shownQty}</span>{/if}
        </h1>
        <p class="kind">
          {#if isContainer}
            <Icon name="box" size={15} /> Container · {plural(item.child_count, "thing")} inside
          {:else}
            <Icon name="item" size={15} /> Item
          {/if}
        </p>
      {/if}
    </div>

    {#if item.deleted_at}
      <div class="trashed">
        <span>This is in the trash.</span>
        <button class="btn small" onclick={restore}><Icon name="undo" size={16} /> Restore</button>
      </div>
    {/if}

    {#if editing}
      <h1 class="title">Edit</h1>
      <div class="edit">
        <FieldsForm bind:values bind:barcodes autofocus onsubmit={save} />
        <div class="row" style="margin-top: 1rem">
          <button class="btn" onclick={() => (editing = false)}>Cancel</button>
          <div class="spacer"></div>
          <button class="btn primary" onclick={save} disabled={saving}>{saving ? "Saving…" : "Save"}</button>
        </div>
      </div>
    {:else}
      {#if !item.deleted_at}
        <div class="actions">
          {#if isContainer}
            <a class="btn mark" href="/stow/{item.id}"><Icon name="stow" /> Stow here</a>
          {/if}
          <button class="btn" onclick={() => (moving = true)}><Icon name="move" /> Move</button>
          <button class="btn" onclick={startEdit}><Icon name="edit" /> Edit</button>
          <a class="btn" href="/i/{item.id}/label"><Icon name="printer" /> Label</a>
        </div>

        <div class="section photos">
          <PhotoStrip {item} onchange={load} />
        </div>
      {/if}

      {#each fields.filter((f) => f.key !== "name" && f.type !== "icon") as f (f.key)}
        {#if f.key === "quantity"}
          {#if shownQty !== null}
            <div class="section prop">
              <h2>{f.label}</h2>
              <div class="stepper">
                <button class="btn icon" aria-label="One fewer" disabled={shownQty <= 0 || !!item.deleted_at} onclick={() => bump(-1)}>−</button>
                <span class="n">{shownQty}</span>
                <button class="btn icon" aria-label="One more" disabled={!!item.deleted_at} onclick={() => bump(1)}>+</button>
              </div>
            </div>
          {/if}
        {:else if text(item.fields[f.key])}
          <div class="section prop">
            <h2>{f.label}</h2>
            <p class="value">{text(item.fields[f.key])}</p>
          </div>
        {/if}
      {/each}

      {#if item.barcodes?.length}
        <div class="section prop">
          <h2>Barcodes</h2>
          <p class="value mono">{item.barcodes.map((b) => b.code).join(", ")}</p>
        </div>
      {/if}

      {#if isContainer && !item.deleted_at}
        <section class="section">
          <div class="row head">
            <h2>Inside</h2>
            <div class="spacer"></div>
            <a class="btn small ghost" href="/new?parent={item.id}"><Icon name="plus" size={16} /> New here</a>
          </div>
          <div class="list">
            {#each [...childContainers, ...childItems] as c (c.id)}
              <ItemRow item={c} showPath={false} />
            {:else}
              <p class="empty">Empty. Use <strong>Stow here</strong> to scan things into it.</p>
            {/each}
          </div>
        </section>
      {/if}

      <footer class="meta">
        <a href="/i/{item.id}/history"><Icon name="history" size={16} /> Changed {ago(item.updated_at)}</a>
        {#if !item.deleted_at}
          <div class="spacer"></div>
          {#if !isContainer || item.child_count === 0}
            <button class="link" onclick={convert}>Make {isContainer ? "an item" : "a container"}</button>
          {/if}
          <button class="link danger" onclick={() => (item!.child_count > 0 ? (deleting = true) : remove(""))}>
            Delete
          </button>
        {/if}
      </footer>
    {/if}
  {/if}
</div>

{#if moving && item}
  <ContainerPicker
    title="Move {name(item)}"
    exclude={item.id}
    allowNone
    onclose={() => (moving = false)}
    onpick={moveTo}
  />
{/if}

{#if deleting && item}
  <Sheet title="Delete {name(item)}?" onclose={() => (deleting = false)}>
    <p>It still has {plural(item.child_count, "thing")} inside. What should happen to {item.child_count === 1 ? "it" : "them"}?</p>
    <div class="choices">
      <button class="btn wide" onclick={() => remove("move_up")}>
        Move {item.child_count === 1 ? "it" : "them"} to {item.path.length ? item.path[item.path.length - 1].name : "no location"}
      </button>
      <button class="btn wide danger" onclick={() => remove("recursive")}>Delete everything inside too</button>
      <button class="btn wide ghost" onclick={() => (deleting = false)}>Cancel</button>
    </div>
  </Sheet>
{/if}

<style>
  .top {
    display: flex;
    align-items: flex-start;
    gap: 0.75rem;
    min-height: 1.6rem;
  }
  .top :global(.path) {
    flex: 1;
  }
  .hero {
    margin: -0.25rem -0.75rem 0;
    padding: 0.85rem 0.75rem 1rem;
    border-radius: 14px;
    background: linear-gradient(160deg, var(--tile) 0%, color-mix(in srgb, var(--tile) 35%, var(--bg)) 100%);
  }
  .hero :global(.path a:not(.root)),
  .hero :global(.path .sep) {
    color: var(--tile-ink);
    opacity: 0.85;
  }
  .hero :global(.path .root) {
    background: var(--surface);
  }
  .id-chip.big {
    font-size: 0.95rem;
    color: var(--tile-ink);
    border-color: var(--tile-ink);
    background: var(--surface);
  }
  .title {
    margin-top: 0.6rem;
    font-size: 1.85rem;
    overflow-wrap: anywhere;
  }
  .title .emoji {
    display: inline-grid;
    place-items: center;
    width: 2.6rem;
    height: 2.6rem;
    margin-right: 0.3rem;
    border-radius: 12px;
    background: var(--surface);
    vertical-align: -0.45rem;
  }
  .title .emoji.wide {
    width: auto;
    padding: 0 0.45rem;
  }
  .stepper {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    margin-top: 0.25rem;
  }
  .stepper .btn {
    font-size: 1.3rem;
    width: 2.75rem;
    height: 2.75rem;
    padding: 0;
    justify-content: center;
  }
  .stepper .n {
    min-width: 3ch;
    text-align: center;
    font-family: var(--mono);
    font-variant-numeric: tabular-nums;
    font-size: 1.25rem;
    font-weight: 600;
  }
  .kind {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    color: var(--tile-ink);
    font-size: 0.92rem;
    margin-top: 0.3rem;
  }
  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    margin-top: 1.1rem;
  }
  .photos {
    margin-top: 1.25rem;
  }
  .prop .value {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .prop h2 {
    margin-bottom: 0.25rem;
  }
  .head {
    margin-bottom: 0.4rem;
  }
  .edit {
    margin-top: 1rem;
  }
  .trashed {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    margin-top: 0.75rem;
    padding: 0.6rem 0.6rem 0.6rem 0.9rem;
    border-radius: var(--radius);
    background: var(--hover);
  }
  .trashed span {
    flex: 1;
  }
  .meta {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem 1rem;
    margin-top: 2.5rem;
    padding-top: 0.85rem;
    border-top: 1px solid var(--line);
    font-size: 0.88rem;
    color: var(--muted);
  }
  .meta a {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
  }
  .meta a:hover {
    color: var(--fg);
  }
  .link {
    border: 0;
    background: none;
    color: var(--muted);
    cursor: pointer;
    padding: 0;
    font-size: inherit;
  }
  .link:hover {
    color: var(--fg);
    text-decoration: underline;
  }
  .link.danger:hover {
    color: var(--danger);
  }
  .choices {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    margin-top: 1rem;
  }
</style>
