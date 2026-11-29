<script lang="ts">
  import { onMount } from "svelte";
  import Icon from "./Icon.svelte";

  let {
    title,
    onclose,
    children,
    wide = false,
  }: { title: string; onclose: () => void; children: import("svelte").Snippet; wide?: boolean } = $props();

  let dialog: HTMLDialogElement;

  onMount(() => {
    // Keep focus on a field that focused itself, else don't put a focus
    // ring on the close button.
    const prev = document.activeElement as HTMLElement | null;
    dialog.showModal();
    if (prev && dialog.contains(prev)) prev.focus();
    else dialog.focus();
    document.body.style.overflow = "hidden";
    return () => {
      document.body.style.overflow = "";
    };
  });
</script>

<dialog
  bind:this={dialog}
  tabindex="-1"
  class:wide
  oncancel={(e) => {
    e.preventDefault();
    onclose();
  }}
  onclick={(e) => {
    if (e.target === dialog) onclose();
  }}
>
  <div class="inner">
    <header>
      <h3>{title}</h3>
      <button class="btn ghost icon" onclick={onclose} aria-label="Close"><Icon name="x" /></button>
    </header>
    <div class="body">
      {@render children()}
    </div>
  </div>
</dialog>

<style>
  dialog {
    padding: 0;
    border: 1px solid var(--line);
    border-radius: 12px;
    background: var(--surface);
    color: var(--fg);
    width: min(34rem, calc(100vw - 32px));
    max-height: min(85vh, 50rem);
    box-shadow: 0 10px 40px rgb(0 0 0 / 0.18);
  }
  dialog:focus {
    outline: none;
  }
  dialog.wide {
    width: min(44rem, calc(100vw - 32px));
  }
  dialog::backdrop {
    background: rgb(0 0 0 / 0.35);
  }
  .inner {
    display: flex;
    flex-direction: column;
    max-height: inherit;
  }
  header {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.5rem 0.5rem 0.5rem 1rem;
    border-bottom: 1px solid var(--line);
  }
  header h3 {
    flex: 1;
    font-size: 1rem;
  }
  .body {
    padding: 1rem;
    overflow: auto;
  }
  @media (max-width: 600px) {
    dialog {
      width: 100vw;
      max-width: 100vw;
      margin: auto 0 0;
      border-radius: 14px 14px 0 0;
      border-bottom: 0;
      max-height: 92dvh;
      padding-bottom: var(--safe-b);
    }
    dialog.wide {
      width: 100vw;
    }
  }
</style>
