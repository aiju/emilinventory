<script lang="ts">
  import { icon, iconWide, name, type Item } from "../lib/api";
  import type { Tree } from "../lib/tree.svelte";
  import { tint } from "../lib/tint";
  import Icon from "./Icon.svelte";
  import TreeNode from "./TreeNode.svelte";

  let { item, depth, tree }: { item: Item; depth: number; tree: Tree } = $props();

  const isContainer = $derived(item.kind === "container");
  const canOpen = $derived(isContainer && item.child_count > 0);
  const open = $derived(canOpen && tree.expanded.has(item.id));
  const kids = $derived(tree.children.get(item.id));

  $effect(() => {
    if (open && !kids) tree.load(item.id);
  });
</script>

<div class="node" style="--d: {depth}" role="treeitem" aria-selected="false" aria-expanded={canOpen ? open : undefined}>
  {#if canOpen}
    <button
      class="chev"
      class:open
      aria-label={open ? `Collapse ${name(item)}` : `Expand ${name(item)}`}
      onclick={() => tree.toggle(item.id)}
    >
      <Icon name="chevron" size={16} stroke={2} />
    </button>
  {:else}
    <span class="chev"></span>
  {/if}
  <a href="/i/{item.id}" class="label" class:container={isContainer}>
    <span class="glyph tinted" style={tint(item)}>
      {#if icon(item)}<span class="emoji" class:wide={iconWide(item)}>{icon(item)}</span>{:else}<Icon name={isContainer ? "box" : "item"} size={15} />{/if}
    </span>
    <span class="name">{name(item)}</span>
    {#if isContainer}<span class="count">{item.child_count}</span>{/if}
  </a>
  <span class="id">{item.id}</span>
</div>

{#if open}
  {#if kids}
    <div role="group">
      {#each kids as c (c.id)}
        <TreeNode item={c} depth={depth + 1} {tree} />
      {/each}
    </div>
  {:else}
    <div class="node loading" style="--d: {depth + 1}"><span class="chev"></span><span class="muted">…</span></div>
  {/if}
{/if}

<style>
  .node {
    display: flex;
    align-items: center;
    min-height: 44px;
    padding-left: calc(var(--d) * 20px);
    border-bottom: 1px solid var(--line);
    /* one vertical guide line per level */
    background: repeating-linear-gradient(to right, transparent 0 13px, var(--line) 13px 14px, transparent 14px 20px)
      no-repeat;
    background-size: calc(var(--d) * 20px) 100%;
  }
  .node:hover {
    background-color: var(--hover);
  }
  .chev {
    flex: none;
    width: 28px;
    height: 44px;
    display: grid;
    place-items: center;
    border: 0;
    background: none;
    color: var(--muted);
    cursor: pointer;
    padding: 0;
  }
  .chev :global(svg) {
    transition: transform 0.12s ease;
  }
  .chev.open :global(svg) {
    transform: rotate(90deg);
  }
  .chev:hover {
    color: var(--fg);
  }
  .label {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 0.45rem;
    height: 44px;
  }
  .glyph {
    display: grid;
    place-items: center;
    width: 26px;
    height: 26px;
    border-radius: 7px;
    flex: none;
  }
  .emoji {
    font-size: 1rem;
    line-height: 1;
    white-space: nowrap;
  }
  .emoji.wide {
    font-size: 0.62rem;
    letter-spacing: -0.04em;
  }
  .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .container .name {
    font-weight: 550;
  }
  .count {
    font-family: var(--mono);
    font-size: 0.75rem;
    color: var(--muted);
  }
  .id {
    flex: none;
    font-family: var(--mono);
    font-variant-numeric: tabular-nums;
    font-size: 0.78rem;
    color: var(--faint);
    padding: 0 0.35rem 0 0.5rem;
  }
  .loading {
    color: var(--muted);
  }
</style>
