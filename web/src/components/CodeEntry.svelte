<script lang="ts">
  import type { ScanResult } from "../lib/scanner";

  let { onscan, placeholder = "Type an ID or barcode number" }: { onscan: (r: ScanResult) => void; placeholder?: string } =
    $props();
  let value = $state("");
</script>

<form
  class="code-entry"
  onsubmit={(e) => {
    e.preventDefault();
    const text = value.trim();
    if (text) {
      onscan({ text, format: "typed" });
      value = "";
    }
  }}
>
  <input class="input mono" bind:value inputmode="numeric" autocomplete="off" {placeholder} aria-label={placeholder} />
  <button class="btn" type="submit" disabled={!value.trim()}>Go</button>
</form>

<style>
  .code-entry {
    display: flex;
    gap: 0.5rem;
  }
  .code-entry input {
    flex: 1;
    min-width: 0;
  }
</style>
