<script lang="ts">
  import { app, dismiss } from "../lib/state.svelte";
</script>

<div class="toasts" aria-live="polite">
  {#each app.toasts as t (t.id)}
    <div class="toast {t.kind}">
      <span class="text">{t.text}</span>
      {#if t.action}
        <button
          class="act"
          onclick={() => {
            t.action!.run();
            dismiss(t.id);
          }}>{t.action.label}</button
        >
      {/if}
      <button class="close" aria-label="Dismiss" onclick={() => dismiss(t.id)}>×</button>
    </div>
  {/each}
</div>

<style>
  .toasts {
    position: fixed;
    left: 50%;
    transform: translateX(-50%);
    bottom: calc(var(--nav-h) + var(--safe-b) + 12px);
    z-index: 1000;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    width: min(30rem, calc(100vw - 32px));
    pointer-events: none;
  }
  @media (min-width: 761px) {
    .toasts {
      bottom: 20px;
    }
  }
  .toast {
    pointer-events: auto;
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.6rem 0.5rem 0.6rem 0.9rem;
    border-radius: 10px;
    background: var(--fg);
    color: var(--bg);
    font-size: 0.93rem;
    box-shadow: 0 6px 24px rgb(0 0 0 / 0.2);
  }
  .toast.error {
    background: var(--err-soft);
    color: var(--err-ink);
  }
  .toast.ok {
    background: var(--ok-soft);
    color: var(--ok-ink);
  }
  .text {
    flex: 1;
  }
  button {
    background: none;
    border: 0;
    color: inherit;
    cursor: pointer;
    font: inherit;
  }
  .act {
    font-weight: 650;
    text-decoration: underline;
    text-underline-offset: 3px;
    padding: 0.2rem 0.4rem;
  }
  .close {
    font-size: 1.3rem;
    line-height: 1;
    padding: 0 0.4rem;
    opacity: 0.7;
  }
</style>
