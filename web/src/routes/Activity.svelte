<script lang="ts">
  import { onMount } from "svelte";
  import { api, type HistoryEntry } from "../lib/api";
  import { errorToast } from "../lib/state.svelte";
  import HistoryLine from "../components/HistoryLine.svelte";
  import Icon from "../components/Icon.svelte";

  let entries = $state<HistoryEntry[] | null>(null);

  onMount(async () => {
    try {
      entries = await api.activity();
    } catch (e) {
      errorToast(e);
    }
  });
</script>

<div class="page">
  <div class="row">
    <h1>Activity</h1>
    <div class="spacer"></div>
    <a class="btn small" href="/trash"><Icon name="trash" size={16} /> Trash</a>
    <a class="btn small" href="/settings"><Icon name="settings" size={16} /> Settings</a>
  </div>
  <div class="list" style="margin-top: 1rem">
    {#if entries}
      {#each entries as h (h.id)}
        <HistoryLine {h} showItem />
      {:else}
        <p class="empty">Nothing has happened yet.</p>
      {/each}
    {/if}
  </div>
</div>
