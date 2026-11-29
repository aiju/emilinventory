<script lang="ts">
  import { onMount } from "svelte";
  import { api, name, type HistoryEntry, type Item } from "../lib/api";
  import { errorToast } from "../lib/state.svelte";
  import HistoryLine from "../components/HistoryLine.svelte";
  import Icon from "../components/Icon.svelte";

  let { id }: { id: number } = $props();
  let item = $state<Item | null>(null);
  let entries = $state<HistoryEntry[]>([]);

  onMount(async () => {
    try {
      [item, entries] = await Promise.all([api.item(id), api.history(id)]);
    } catch (e) {
      errorToast(e);
    }
  });
</script>

<div class="page">
  <a class="back muted" href="/i/{id}"><Icon name="back" size={16} /> {item ? name(item) : id}</a>
  <h1 style="margin-top: 0.4rem">History</h1>
  <div class="list" style="margin-top: 1rem">
    {#each entries as h (h.id)}
      <HistoryLine {h} />
    {/each}
  </div>
</div>

<style>
  .back {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    font-size: 0.92rem;
  }
</style>
