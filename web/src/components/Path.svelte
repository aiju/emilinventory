<script lang="ts">
  import type { PathEntry } from "../lib/api";

  let { path, empty = "No location" }: { path: PathEntry[]; empty?: string } = $props();
</script>

<nav class="path" aria-label="Location">
  {#if path.length === 0}
    <span class="muted">{empty}</span>
  {:else}
    {#each path as p, i (p.id)}
      {#if i > 0}<span class="sep">›</span>{/if}
      <a href="/i/{p.id}">{p.name}</a>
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
  .sep {
    color: var(--faint);
  }
</style>
