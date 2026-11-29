<script lang="ts">
  import type { HistoryEntry } from "../lib/api";
  import { app } from "../lib/state.svelte";
  import { iconText } from "../lib/icon";
  import { ago, dateTime } from "../lib/util";

  let { h, showItem = false }: { h: HistoryEntry; showItem?: boolean } = $props();

  function label(key: string) {
    return app.config?.fields.find((f) => f.key === key)?.label ?? key;
  }

  function place(v: unknown): { id: number | null; name: string } {
    if (typeof v === "number") return { id: v, name: h.names[String(v)] ?? String(v) };
    return { id: null, name: "no location" };
  }

  function fieldValue(key: string, v: unknown): string {
    const f = app.config?.fields.find((f) => f.key === key);
    return short(f?.type === "icon" ? iconText(v) : v);
  }

  function short(v: unknown): string {
    if (v === null || v === undefined || v === "") return "—";
    const s = String(v);
    return s.length > 140 ? s.slice(0, 140) + "…" : s;
  }

  const ops: Record<string, string> = {
    create: "Created",
    update: "Edited",
    move: "Moved",
    delete: "Moved to trash",
    restore: "Restored",
    photo: "Photos",
  };

  const actor = $derived(h.actor.startsWith("mcp:") ? h.actor.slice(4) + " (via MCP)" : h.actor.replace(/^[^@]*@/, ""));
</script>

<div class="h">
  <div class="meta">
    <span class="op">{ops[h.op] ?? h.op}</span>
    {#if showItem}<a href="/i/{h.item_id}" class="it">{h.item_name || h.item_id}</a>{/if}
    <span class="spacer"></span>
    <time title={dateTime(h.at)}>{ago(h.at)}</time>
  </div>
  <div class="changes">
    {#if h.op === "create"}
      {#if h.changes.parent}
        {@const p = place(h.changes.parent.new)}
        <div>in <a href="/i/{p.id}">{p.name}</a></div>
      {/if}
    {:else}
      {#if h.changes.parent}
        {@const from = place(h.changes.parent.old)}
        {@const to = place(h.changes.parent.new)}
        <div>
          {#if from.id}<a href="/i/{from.id}">{from.name}</a>{:else}<span class="muted">{from.name}</span>{/if}
          →
          {#if to.id}<a href="/i/{to.id}">{to.name}</a>{:else}<span class="muted">{to.name}</span>{/if}
        </div>
      {/if}
      {#each Object.entries(h.changes.fields ?? {}) as [k, c] (k)}
        <div><span class="k">{label(k)}:</span> <del>{fieldValue(k, c.old)}</del> → <ins>{fieldValue(k, c.new)}</ins></div>
      {/each}
      {#if h.changes.kind}
        <div><span class="k">Kind:</span> {h.changes.kind.old} → {h.changes.kind.new}</div>
      {/if}
      {#if h.changes.barcodes}
        <div class="mono small">
          <span class="k">Barcodes:</span>
          {(h.changes.barcodes.old as string[] | null)?.join(", ") || "—"} → {(h.changes.barcodes.new as string[] | null)?.join(", ") || "—"}
        </div>
      {/if}
      {#if h.changes.photo}<div class="muted">Photo {h.changes.photo}</div>{/if}
    {/if}
  </div>
  <div class="by">{actor}</div>
</div>

<style>
  .h {
    padding: 0.7rem 0.1rem;
    border-bottom: 1px solid var(--line);
  }
  .meta {
    display: flex;
    align-items: baseline;
    gap: 0.5rem;
  }
  .op {
    font-weight: 600;
  }
  .it {
    font-weight: 500;
    text-decoration: underline;
    text-decoration-color: var(--line);
    text-underline-offset: 3px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .spacer {
    flex: 1;
  }
  time,
  .by {
    color: var(--muted);
    font-size: 0.82rem;
    white-space: nowrap;
  }
  .changes {
    font-size: 0.92rem;
    margin-top: 0.15rem;
    overflow-wrap: anywhere;
  }
  .changes a {
    text-decoration: underline;
    text-decoration-color: var(--line);
    text-underline-offset: 3px;
  }
  .k {
    color: var(--muted);
  }
  del {
    color: var(--muted);
  }
  ins {
    text-decoration: none;
  }
  .small {
    font-size: 0.82rem;
  }
</style>
