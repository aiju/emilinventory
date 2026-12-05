<script lang="ts">
  import { name, pathString, quantity, thumb, type Item } from "../lib/api";
  import { tint } from "../lib/tint";
  import IconView from "./IconView.svelte";

  let {
    item,
    showPath = true,
    href = `/i/${item.id}`,
    onclick,
    trailing,
  }: {
    item: Item;
    showPath?: boolean;
    href?: string | null;
    onclick?: (e: MouseEvent) => void;
    trailing?: import("svelte").Snippet;
  } = $props();

  const isContainer = $derived(item.kind === "container");
</script>

{#snippet body()}
  <div class="thumb tinted" class:container={isContainer} style={tint(item)}>
    {#if item.photos.length}
      <img src={thumb(item.photos[0])} alt="" loading="lazy" />
    {:else}
      <IconView {item} size="md" />
    {/if}
  </div>
  <div class="text">
    <div class="name">
      {name(item)}
      {#if quantity(item) !== null}<span class="qty">×{quantity(item)}</span>{/if}
      {#if isContainer}<span class="count">{item.child_count}</span>{/if}
    </div>
    {#if showPath}
      <div class="path">{item.path.length ? pathString(item) : "No location"}</div>
    {/if}
  </div>
  {#if trailing}{@render trailing()}{:else}<span class="id-chip">{item.id}</span>{/if}
{/snippet}

{#if href}
  <a class="row-item" {href} {onclick}>{@render body()}</a>
{:else}
  <button type="button" class="row-item" {onclick}>{@render body()}</button>
{/if}

<style>
  .row-item {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    width: 100%;
    padding: 0.6rem 0.25rem;
    border: 0;
    border-bottom: 1px solid var(--line);
    background: none;
    text-align: left;
    cursor: pointer;
    min-height: 56px;
  }
  .row-item:hover {
    background: var(--hover);
  }
  .thumb {
    width: 40px;
    height: 40px;
    border-radius: 6px;
    display: grid;
    place-items: center;
    overflow: hidden;
    flex: none;
  }
  .thumb img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .text {
    flex: 1;
    min-width: 0;
  }
  .name {
    font-weight: 550;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .count {
    font-family: var(--mono);
    font-size: 0.75rem;
    color: var(--muted);
    font-weight: 500;
    margin-left: 0.3rem;
  }
  .path {
    font-size: 0.84rem;
    color: var(--muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
