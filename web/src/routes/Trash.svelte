<script lang="ts">
  import { onMount } from "svelte";
  import { api, name, type Item } from "../lib/api";
  import { errorToast, toast } from "../lib/state.svelte";
  import { ago } from "../lib/util";
  import ItemRow from "../components/ItemRow.svelte";

  let items = $state<Item[] | null>(null);

  async function load() {
    try {
      items = await api.trash();
    } catch (e) {
      errorToast(e);
    }
  }

  onMount(load);

  async function restore(it: Item) {
    try {
      const r = await api.restore(it.id);
      toast(`Restored ${name(r)}${r.path.length ? "" : " (without a location)"}`, "ok");
      load();
    } catch (e) {
      errorToast(e);
    }
  }
</script>

<div class="page">
  <h1>Trash</h1>
  <p class="muted" style="margin-top: 0.4rem">Deleted things stay here, and their IDs are never given to anything else.</p>
  <div class="list" style="margin-top: 1rem">
    {#if items}
      {#each items as it (it.id)}
        <ItemRow item={it}>
          {#snippet trailing()}
            <span class="muted when">{ago(it.deleted_at!)}</span>
            <button
              class="btn small"
              onclick={(e) => {
                e.preventDefault();
                restore(it);
              }}>Restore</button
            >
          {/snippet}
        </ItemRow>
      {:else}
        <p class="empty">The trash is empty.</p>
      {/each}
    {/if}
  </div>
</div>

<style>
  .when {
    font-size: 0.82rem;
    white-space: nowrap;
  }
</style>
