<script lang="ts">
  import type { PathEntry } from "../lib/api";
  import { tintFor } from "../lib/tint";

  let { path, empty = "No location" }: { path: PathEntry[]; empty?: string } = $props();
</script>

<nav class="path" aria-label="Location">
  {#if path.length === 0}
    <span class="muted">{empty}</span>
  {:else}
    {#each path as p, i (p.id)}
      {#if i > 0}<span class="sep">›</span>{/if}
      {#if i === Math.min(1, path.length - 1)}
        <a href="/i/{p.id}" class="root tinted" style={tintFor(p.id)}>{p.name}</a>
      {:else}
        <a href="/i/{p.id}">{p.name}</a>
      {/if}
    {/each}
  {/if}
</nav>

<style>
  .path {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 0.15rem 0.35rem;
    font-size: 0.92rem;
    color: var(--muted);
  }
  a {
    color: var(--muted);
    text-decoration: underline;
    text-decoration-color: var(--line);
    text-underline-offset: 3px;
  }
  a:hover {
    color: var(--fg);
    text-decoration-color: currentColor;
  }
  .root {
    text-decoration: none;
    padding: 0.05rem 0.5rem;
    border-radius: 999px;
    font-weight: 550;
  }
  .root:hover {
    color: var(--tile-ink);
    filter: saturate(1.3);
  }
  .sep {
    color: var(--faint);
  }
</style>
