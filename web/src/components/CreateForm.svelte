<script lang="ts">
  import { api, ApiError, name as itemName, pathString, type Item, type Kind } from "../lib/api";
  import { errorToast, toast } from "../lib/state.svelte";
  import { prepareImage } from "../lib/util";
  import ContainerPicker from "./ContainerPicker.svelte";
  import FieldsForm from "./FieldsForm.svelte";
  import Icon from "./Icon.svelte";

  let {
    kind: initialKind = "item",
    parent: initialParent = null,
    values: initialValues = {},
    barcodes: initialBarcodes = [],
    imageURL = null,
    source = null,
    lockParent = false,
    onsaved,
    oncancel,
    another = false,
  }: {
    kind?: Kind;
    parent?: Item | null;
    values?: Record<string, unknown>;
    barcodes?: string[];
    imageURL?: string | null;
    source?: string | null;
    lockParent?: boolean;
    onsaved: (item: Item, opts: { print: boolean; another: boolean }) => void;
    oncancel?: () => void;
    another?: boolean;
  } = $props();

  // svelte-ignore state_referenced_locally
  let kind = $state<Kind>(initialKind);
  // svelte-ignore state_referenced_locally
  let parent = $state<Item | null>(initialParent);
  // svelte-ignore state_referenced_locally
  let values = $state<Record<string, unknown>>({ ...initialValues });
  // svelte-ignore state_referenced_locally
  let barcodes = $state<string[]>([...initialBarcodes]);
  // svelte-ignore state_referenced_locally
  let useImage = $state(!!imageURL);
  let files = $state<{ blob: Blob; url: string }[]>([]);
  let picking = $state(false);
  let saving = $state(false);
  let print = $state(readPrintPref());
  let fileInput: HTMLInputElement;

  function readPrintPref() {
    try {
      return localStorage.getItem("printAfterCreate") === "1";
    } catch {
      return false;
    }
  }

  $effect(() => {
    try {
      localStorage.setItem("printAfterCreate", print ? "1" : "0");
    } catch {
      /* ignore */
    }
  });

  async function addFiles(list: FileList | null) {
    for (const f of Array.from(list ?? [])) {
      const blob = await prepareImage(f);
      files = [...files, { blob, url: URL.createObjectURL(blob) }];
    }
    fileInput.value = "";
  }

  async function save(andAnother = false) {
    if (saving) return;
    if (!String(values.name ?? "").trim()) {
      toast("Give it a name first.", "error");
      return;
    }
    saving = true;
    try {
      const it = await api.create({
        kind,
        parent_id: parent?.id ?? null,
        fields: values,
        barcodes: barcodes.map((code) => ({ code })),
      });
      // Photos are best effort: the item exists either way.
      if (useImage && imageURL) {
        await api.addPhotoFromURL(it.id, imageURL).catch(() => toast("Couldn't fetch the product picture.", "error"));
      }
      for (const f of files) {
        await api.addPhoto(it.id, f.blob).catch((e) => errorToast(e));
        URL.revokeObjectURL(f.url);
      }
      onsaved(it, { print, another: andAnother });
    } catch (e) {
      if (e instanceof ApiError) errorToast(e);
      else throw e;
    } finally {
      saving = false;
    }
  }
</script>

<form
  class="stack"
  onsubmit={(e) => {
    e.preventDefault();
    save();
  }}
>
  <div class="seg" role="radiogroup" aria-label="Kind">
    <button type="button" role="radio" aria-checked={kind === "item"} class:on={kind === "item"} onclick={() => (kind = "item")}>
      <Icon name="item" size={16} /> Item
    </button>
    <button
      type="button"
      role="radio"
      aria-checked={kind === "container"}
      class:on={kind === "container"}
      onclick={() => (kind = "container")}
    >
      <Icon name="box" size={16} /> Container
    </button>
  </div>

  {#if source}
    <p class="source">Filled in from {source}. Check it looks right.</p>
  {/if}

  <FieldsForm bind:values bind:barcodes autofocus onsubmit={() => save()} />

  <div class="field">
    <span class="lbl">Location</span>
    <div class="loc">
      <div class="where">
        {#if parent}
          <strong>{itemName(parent)}</strong>
          {#if parent.path.length}<span class="muted"> · {pathString(parent)}</span>{/if}
        {:else}
          <span class="muted">No location</span>
        {/if}
      </div>
      {#if !lockParent}
        <button type="button" class="btn small" onclick={() => (picking = true)}>Change</button>
      {/if}
    </div>
  </div>

  <div class="field">
    <span class="lbl">Photos</span>
    <div class="photos">
      {#if imageURL}
        <label class="ph remote" class:off={!useImage} title="Picture from {source ?? 'the web'}">
          <img src={imageURL} alt="" referrerpolicy="no-referrer" />
          <input type="checkbox" bind:checked={useImage} />
        </label>
      {/if}
      {#each files as f, i (f.url)}
        <div class="ph">
          <img src={f.url} alt="" />
          <button
            type="button"
            class="rm"
            aria-label="Remove photo"
            onclick={() => {
              URL.revokeObjectURL(f.url);
              files = files.filter((_, j) => j !== i);
            }}>×</button
          >
        </div>
      {/each}
      <button type="button" class="ph add" onclick={() => fileInput.click()}>
        <Icon name="camera" />
        <span>Add photo</span>
      </button>
      <input bind:this={fileInput} type="file" accept="image/*" multiple hidden onchange={(e) => addFiles(e.currentTarget.files)} />
    </div>
  </div>

  <label class="check">
    <input type="checkbox" bind:checked={print} />
    Print a label after saving
  </label>

  <div class="row buttons">
    {#if oncancel}<button type="button" class="btn" onclick={oncancel}>Cancel</button>{/if}
    <div class="spacer"></div>
    {#if another}
      <button type="button" class="btn" disabled={saving} onclick={() => save(true)}>Save & add another</button>
    {/if}
    <button type="submit" class="btn primary" disabled={saving}>{saving ? "Saving…" : "Save"}</button>
  </div>
</form>

{#if picking}
  <ContainerPicker
    allowNone
    onclose={() => (picking = false)}
    onpick={(c) => {
      parent = c;
      picking = false;
    }}
  />
{/if}

<style>
  .seg {
    display: inline-flex;
    border: 1px solid var(--line);
    border-radius: var(--radius);
    padding: 2px;
    background: var(--surface);
  }
  .seg button {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    border: 0;
    background: none;
    padding: 0.35rem 0.8rem;
    border-radius: 6px;
    cursor: pointer;
    color: var(--muted);
    font-weight: 550;
    font-size: 0.92rem;
  }
  .seg button.on {
    background: var(--accent-soft);
    color: var(--accent-ink);
  }
  .source {
    font-size: 0.88rem;
    color: var(--muted);
    border-left: 3px solid var(--mark);
    padding-left: 0.6rem;
  }
  .lbl {
    display: block;
    font-size: 0.82rem;
    font-weight: 550;
    color: var(--muted);
    margin-bottom: 0.3rem;
  }
  .loc {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.5rem 0.5rem 0.5rem 0.7rem;
    border: 1px solid var(--line);
    border-radius: var(--radius);
    background: var(--surface);
  }
  .where {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .where strong {
    font-weight: 600;
  }
  .photos {
    display: flex;
    gap: 0.5rem;
    flex-wrap: wrap;
  }
  .ph {
    position: relative;
    width: 80px;
    height: 80px;
    border-radius: var(--radius);
    overflow: hidden;
    border: 1px solid var(--line);
    background: var(--hover);
  }
  .ph img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
  }
  .ph.remote {
    cursor: pointer;
  }
  .ph.remote.off img {
    opacity: 0.3;
  }
  .ph.remote input {
    position: absolute;
    top: 4px;
    right: 4px;
    width: 18px;
    height: 18px;
    margin: 0;
  }
  .ph .rm {
    position: absolute;
    top: 2px;
    right: 2px;
    width: 24px;
    height: 24px;
    border-radius: 50%;
    border: 0;
    background: rgb(0 0 0 / 0.6);
    color: #fff;
    cursor: pointer;
    line-height: 1;
  }
  .ph.add {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 0.25rem;
    color: var(--muted);
    font-size: 0.75rem;
    border-style: dashed;
    background: none;
    cursor: pointer;
  }
  .check {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    font-size: 0.95rem;
    cursor: pointer;
  }
  .check input {
    width: 18px;
    height: 18px;
    margin: 0;
  }
  .buttons {
    padding-top: 0.25rem;
  }
</style>
