<script lang="ts">
  import { readiness, type PrinterState } from "../lib/printer";
  import { ago } from "../lib/util";

  let { printer, fallbackNote = true }: { printer: PrinterState | null; fallbackNote?: boolean } = $props();
  const r = $derived(readiness(printer));
</script>

<div class="printer" class:ok={r.ready && !r.why} class:warn={!r.ready || r.why}>
  <span class="dot"></span>
  <div>
    {#if r.ready}
      <strong>{r.why ? "Printer needs attention" : "Printer ready"}</strong>
      {#if printer?.size}<span class="dim"> · {printer.size.name} loaded</span>{/if}
      {#if r.why}<div class="small">{r.why}</div>{/if}
    {:else}
      <strong>{printer?.online ? "Printer not available" : "Printer not connected"}</strong>
      <div class="small">
        {r.why}
        {#if printer?.last_seen}Last seen {ago(printer.last_seen)}.{/if}
        {#if fallbackNote}Printing goes through the system print dialog instead.{/if}
      </div>
    {/if}
  </div>
</div>

<style>
  .printer {
    display: flex;
    gap: 0.6rem;
    align-items: baseline;
    padding: 0.65rem 0.85rem;
    border-radius: var(--radius);
    background: var(--hover);
    font-size: 0.93rem;
  }
  .printer.ok {
    background: var(--ok-soft);
    color: var(--ok-ink);
  }
  .printer.warn {
    background: var(--t2-bg);
    color: var(--t2-ink);
  }
  .dim {
    opacity: 0.8;
  }
  .dot {
    width: 9px;
    height: 9px;
    border-radius: 50%;
    background: currentColor;
    flex: none;
    transform: translateY(-1px);
  }
  .small {
    font-size: 0.85rem;
    opacity: 0.9;
    margin-top: 0.15rem;
  }
</style>
