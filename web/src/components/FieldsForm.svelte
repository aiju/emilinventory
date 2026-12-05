<script lang="ts">
  import { onMount } from "svelte";
  import { app } from "../lib/state.svelte";
  import { isTouch } from "../lib/util";
  import { iconText, textIcon } from "../lib/icon";
  import IconInput from "./IconInput.svelte";

  let {
    values = $bindable(),
    barcodes = $bindable(),
    autofocus = false,
    onsubmit,
  }: {
    values: Record<string, unknown>;
    barcodes?: string[];
    autofocus?: boolean;
    onsubmit?: () => void;
  } = $props();

  let first = $state<HTMLInputElement>();
  let newCode = $state("");

  onMount(() => {
    if (autofocus && !isTouch) first?.focus();
  });

  function key(e: KeyboardEvent) {
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
      e.preventDefault();
      onsubmit?.();
    }
  }

  function addCode() {
    const c = newCode.trim();
    if (c && barcodes && !barcodes.includes(c)) barcodes = [...barcodes, c];
    newCode = "";
  }
</script>

<div class="stack">
  {#each app.config?.fields ?? [] as f, i (f.key)}
    {#if f.type === "icon"}
      <div class="field">
        <span class="lbl">{f.label}</span>
        <IconInput bind:value={() => iconText(values[f.key]), (v) => (values[f.key] = textIcon(v))} />
      </div>
    {:else}
    <label class="field">
      <span>{f.label}</span>
      {#if f.type === "longtext"}
        <textarea
          class="input"
          placeholder={f.hint ?? ""}
          value={(values[f.key] as string) ?? ""}
          oninput={(e) => (values[f.key] = e.currentTarget.value)}
          onkeydown={key}
        ></textarea>
      {:else if i === 0}
        <input
          class="input"
          bind:this={first}
          type={f.type === "number" ? "number" : "text"}
          placeholder={f.hint ?? ""}
          value={(values[f.key] as string) ?? ""}
          oninput={(e) => (values[f.key] = e.currentTarget.value)}
          onkeydown={(e) => {
            key(e);
            if (e.key === "Enter" && !e.metaKey && !e.ctrlKey) {
              e.preventDefault();
              onsubmit?.();
            }
          }}
          required={f.required}
          autocomplete="off"
          autocapitalize="sentences"
        />
      {:else if f.type === "count"}
        <input
          class="input count"
          type="number"
          inputmode="numeric"
          min="0"
          step="1"
          placeholder="—"
          value={(values[f.key] as number | undefined) ?? ""}
          oninput={(e) => (values[f.key] = e.currentTarget.value)}
          onkeydown={key}
        />
        {#if f.hint}<span class="hint">{f.hint}</span>{/if}
      {:else}
        <input
          class="input"
          type={f.type === "number" ? "number" : "text"}
          placeholder={f.hint ?? ""}
          value={(values[f.key] as string) ?? ""}
          oninput={(e) => (values[f.key] = e.currentTarget.value)}
          onkeydown={key}
          autocomplete="off"
        />
      {/if}
    </label>
    {/if}
  {/each}

  {#if barcodes}
    <div class="field">
      <span class="lbl">Barcodes</span>
      <div class="codes">
        {#each barcodes as c (c)}
          <span class="code mono">
            {c}
            <button type="button" aria-label="Remove barcode" onclick={() => (barcodes = barcodes!.filter((x) => x !== c))}
              >×</button
            >
          </span>
        {/each}
        <input
          class="input mono add"
          placeholder="Add a barcode / ISBN"
          bind:value={newCode}
          inputmode="numeric"
          onkeydown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              addCode();
            }
          }}
          onblur={addCode}
        />
      </div>
    </div>
  {/if}
</div>

<style>
  .count {
    max-width: 7rem;
  }
  .hint {
    display: block;
    font-size: 0.8rem;
    color: var(--muted);
    margin-top: 0.25rem;
  }
  .lbl {
    display: block;
    font-size: 0.82rem;
    font-weight: 550;
    color: var(--muted);
    margin-bottom: 0.3rem;
  }
  .codes {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
    align-items: center;
  }
  .code {
    display: inline-flex;
    align-items: center;
    gap: 0.2rem;
    font-size: 0.88rem;
    padding: 0.2rem 0.2rem 0.2rem 0.5rem;
    border: 1px solid var(--line);
    border-radius: 6px;
  }
  .code button {
    border: 0;
    background: none;
    cursor: pointer;
    color: var(--muted);
    font-size: 1.1rem;
    line-height: 1;
    padding: 0 0.3rem;
  }
  .add {
    flex: 1;
    min-width: 12rem;
    font-size: 0.92rem;
  }
</style>
