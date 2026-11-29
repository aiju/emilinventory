<script lang="ts">
  import { api, full, thumb, type Item, type Photo } from "../lib/api";
  import { errorToast } from "../lib/state.svelte";
  import { prepareImage } from "../lib/util";
  import Icon from "./Icon.svelte";
  import Sheet from "./Sheet.svelte";

  let { item, onchange }: { item: Item; onchange: () => void } = $props();

  let uploading = $state(0);
  let open = $state<Photo | null>(null);
  let fileInput: HTMLInputElement;

  async function upload(files: FileList | null) {
    if (!files) return;
    for (const f of Array.from(files)) {
      uploading++;
      try {
        await api.addPhoto(item.id, await prepareImage(f));
      } catch (e) {
        errorToast(e);
      } finally {
        uploading--;
      }
      onchange();
    }
    fileInput.value = "";
  }

  async function makeCover(p: Photo) {
    const order = [p.id, ...item.photos.filter((x) => x.id !== p.id).map((x) => x.id)];
    try {
      await api.reorderPhotos(item.id, order);
      open = null;
      onchange();
    } catch (e) {
      errorToast(e);
    }
  }

  async function remove(p: Photo) {
    if (!confirm("Delete this photo? Photos aren't kept in the history, so this can't be undone.")) return;
    try {
      await api.deletePhoto(p.id);
      open = null;
      onchange();
    } catch (e) {
      errorToast(e);
    }
  }

  function step(d: number) {
    if (!open) return;
    const i = item.photos.findIndex((p) => p.id === open!.id);
    open = item.photos[(i + d + item.photos.length) % item.photos.length];
  }
</script>

<div class="strip">
  {#each item.photos as p (p.id)}
    <button class="ph" onclick={() => (open = p)} aria-label="Open photo">
      <img src={thumb(p)} alt="" loading="lazy" />
    </button>
  {/each}
  {#each Array(uploading) as _}
    <div class="ph loading"><span>…</span></div>
  {/each}
  <button class="ph add" onclick={() => fileInput.click()} aria-label="Add photo">
    <Icon name="camera" />
    <span>Add photo</span>
  </button>
  <input
    bind:this={fileInput}
    type="file"
    accept="image/*"
    multiple
    hidden
    onchange={(e) => upload(e.currentTarget.files)}
  />
</div>

{#if open}
  <Sheet title="Photo" onclose={() => (open = null)} wide>
    <div class="viewer">
      <img src={full(open)} alt="" width={open.width} height={open.height} />
    </div>
    <div class="row actions">
      {#if item.photos.length > 1}
        <button class="btn icon" onclick={() => step(-1)} aria-label="Previous"><Icon name="back" /></button>
        <button class="btn icon" onclick={() => step(1)} aria-label="Next"><Icon name="chevron" /></button>
      {/if}
      <div class="spacer"></div>
      {#if item.photos[0]?.id !== open.id}
        <button class="btn" onclick={() => makeCover(open!)}>Show first</button>
      {/if}
      <a class="btn" href={full(open)} target="_blank" rel="noopener">Full size</a>
      <button class="btn danger" onclick={() => remove(open!)}><Icon name="trash" /> Delete</button>
    </div>
  </Sheet>
{/if}

<style>
  .strip {
    display: flex;
    gap: 0.5rem;
    overflow-x: auto;
    padding-bottom: 0.25rem;
    scrollbar-width: thin;
  }
  .ph {
    flex: none;
    width: 96px;
    height: 96px;
    border-radius: var(--radius);
    overflow: hidden;
    border: 1px solid var(--line);
    background: var(--hover);
    padding: 0;
    cursor: pointer;
  }
  .ph img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
  }
  .ph.add {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 0.3rem;
    color: var(--muted);
    font-size: 0.78rem;
    border-style: dashed;
    background: none;
  }
  .ph.add:hover {
    color: var(--fg);
  }
  .ph.loading {
    display: grid;
    place-items: center;
    color: var(--muted);
  }
  .viewer {
    display: grid;
    place-items: center;
    background: var(--hover);
    border-radius: var(--radius);
    overflow: hidden;
  }
  .viewer img {
    max-width: 100%;
    max-height: 60dvh;
    height: auto;
    width: auto;
    display: block;
  }
  .actions {
    margin-top: 0.75rem;
    flex-wrap: wrap;
  }
</style>
