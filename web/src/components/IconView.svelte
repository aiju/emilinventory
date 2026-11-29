<script lang="ts">
  import { iconOf } from "../lib/icon";
  import Icon from "./Icon.svelte";

  // Draws an item's icon, or the default symbol for its kind. The tile
  // around it (size, colour) is up to the caller.
  let {
    item,
    size = "md",
  }: {
    item: { kind: string; fields: Record<string, unknown> };
    size?: "sm" | "md" | "lg" | "inline";
  } = $props();

  const ic = $derived(iconOf(item));
  const glyphSize = { sm: 15, md: 18, lg: 24, inline: 16 };
</script>

{#if ic.kind === "text"}
  <span class="icon-text {size}" class:wide={ic.wide}>{ic.text}</span>
{:else if size !== "inline"}
  <Icon name={item.kind === "container" ? "box" : "item"} size={glyphSize[size]} />
{/if}

<style>
  .icon-text {
    line-height: 1;
    white-space: nowrap;
  }
  .wide {
    letter-spacing: -0.04em;
  }
  .sm {
    font-size: 1rem;
  }
  .sm.wide {
    font-size: 0.62rem;
  }
  .md {
    font-size: 1.3rem;
  }
  .md.wide {
    font-size: 0.9rem;
  }
  .lg {
    font-size: 1.6rem;
  }
  .lg.wide {
    font-size: 1.2rem;
  }
  .inline {
    font-size: inherit;
  }
</style>
