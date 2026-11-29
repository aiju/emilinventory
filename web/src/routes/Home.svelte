<script lang="ts">
  import { onMount } from "svelte";
  import { api, type Item } from "../lib/api";
  import { navigate, router } from "../lib/router.svelte";
  import { errorToast } from "../lib/state.svelte";
  import { isTouch } from "../lib/util";
  import Icon from "../components/Icon.svelte";
  import ItemRow from "../components/ItemRow.svelte";
  import TreeNode from "../components/TreeNode.svelte";
  import { Tree } from "../lib/tree.svelte";

  let q = $state(router.route.query.get("q") ?? "");
  let kind = $state(router.route.query.get("kind") ?? "");
  let results = $state<Item[] | null>(null);
  let top = $state<Item[]>([]);
  let recent = $state<Item[]>([]);
  let loaded = $state(false);
  const tree = new Tree();
  let input: HTMLInputElement;
  let seq = 0;
  let timer = 0;

  const places = $derived(top.filter((i) => i.kind === "container"));
  const loose = $derived(top.filter((i) => i.kind === "item"));

  async function run() {
    const mine = ++seq;
    const query = q.trim();
    const url = new URL(location.href);
    query ? url.searchParams.set("q", query) : url.searchParams.delete("q");
    kind ? url.searchParams.set("kind", kind) : url.searchParams.delete("kind");
    history.replaceState(history.state, "", url);
    if (!query) {
      results = null;
      return;
    }
    try {
      const r = await api.search(query, kind);
      if (mine === seq) results = r;
    } catch (e) {
      errorToast(e);
    }
  }

  function oninput() {
    clearTimeout(timer);
    timer = window.setTimeout(run, 120);
  }

  onMount(() => {
    if (!isTouch) input.focus();
    if (q) run();
    Promise.all([api.top(), api.recent()])
      .then(([t, r]) => {
        top = t;
        recent = r.slice(0, 8);
        // First visit on this device: open the top level.
        if (tree.fresh) tree.expand(t.filter((i) => i.kind === "container").map((i) => i.id));
        loaded = true;
      })
      .catch(errorToast);
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "/" && document.activeElement !== input) {
        e.preventDefault();
        input.focus();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  });
</script>

<div class="page">
  <form
    class="search"
    role="search"
    onsubmit={(e) => {
      e.preventDefault();
      if (results?.length) navigate(`/i/${results[0].id}`);
    }}
  >
    <Icon name="search" size={20} />
    <input
      bind:this={input}
      bind:value={q}
      {oninput}
      type="search"
      placeholder="Where is…"
      aria-label="Search"
      autocomplete="off"
      autocorrect="off"
      autocapitalize="off"
      spellcheck="false"
      enterkeyhint="go"
    />
    <a class="btn ghost icon scanbtn" href="/scan" aria-label="Scan a label"><Icon name="scan" /></a>
  </form>

  {#if results !== null}
    <div class="filters">
      {#each [["", "All"], ["item", "Items"], ["container", "Containers"]] as [k, label] (k)}
        <button
          class:on={kind === k}
          onclick={() => {
            kind = k;
            run();
          }}>{label}</button
        >
      {/each}
    </div>
    <div class="list">
      {#each results as it (it.id)}
        <ItemRow item={it} />
      {:else}
        <p class="empty">Nothing matches “{q.trim()}”.</p>
      {/each}
    </div>
  {:else if loaded}
    <section class="section">
      <div class="row head">
        <h2>Places</h2>
        <div class="spacer"></div>
        {#if tree.expanded.size}
          <button class="btn small ghost" onclick={() => tree.collapseAll()}>Collapse all</button>
        {/if}
      </div>
      <div class="list" role="tree" aria-label="Places">
        {#each places as it (it.id)}
          <TreeNode item={it} depth={0} {tree} />
        {:else}
          <div class="empty">
            <p>Nothing here yet. Start with the places things live in: rooms, cupboards, shelves.</p>
            <a class="btn primary" href="/new?kind=container" style="margin-top: 0.75rem"><Icon name="plus" /> New container</a>
          </div>
        {/each}
      </div>
    </section>

    {#if loose.length}
      <section class="section">
        <h2>No location</h2>
        <div class="list">
          {#each loose as it (it.id)}
            <ItemRow item={it} showPath={false} />
          {/each}
        </div>
      </section>
    {/if}

    {#if recent.length}
      <section class="section">
        <h2>Recently changed</h2>
        <div class="list">
          {#each recent as it (it.id)}
            <ItemRow item={it} />
          {/each}
        </div>
      </section>
    {/if}
  {/if}
</div>

<style>
  .search {
    position: sticky;
    top: calc(var(--safe-t) + 8px);
    z-index: 5;
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0 0.25rem 0 0.85rem;
    height: 52px;
    border: 1px solid var(--line);
    border-radius: 12px;
    background: var(--surface);
    color: var(--muted);
    box-shadow: 0 1px 2px rgb(0 0 0 / 0.03);
  }
  @media (min-width: 761px) {
    .search {
      top: 60px;
    }
  }
  .search:focus-within {
    border-color: var(--fg);
  }
  .search input {
    flex: 1;
    min-width: 0;
    border: 0;
    outline: 0;
    background: none;
    font-size: 1.15rem;
    color: var(--fg);
    height: 100%;
  }
  .search input::-webkit-search-cancel-button {
    -webkit-appearance: none;
  }
  .scanbtn {
    color: var(--fg);
  }
  .head {
    margin-bottom: 0.35rem;
  }
  .head h2 {
    margin: 0;
  }
  .filters {
    display: flex;
    gap: 0.35rem;
    margin: 0.85rem 0 0.5rem;
  }
  .filters button {
    border: 1px solid var(--line);
    background: none;
    border-radius: 999px;
    padding: 0.2rem 0.75rem;
    font-size: 0.85rem;
    color: var(--muted);
    cursor: pointer;
  }
  .filters button.on {
    background: var(--accent-soft);
    color: var(--accent-ink);
    border-color: transparent;
    font-weight: 600;
  }
</style>
