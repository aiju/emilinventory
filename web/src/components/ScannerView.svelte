<script lang="ts">
  import { onMount } from "svelte";
  import { Scanner, type ScanResult } from "../lib/scanner";

  let {
    onscan,
    paused = false,
    hint = "",
    compact = false,
  }: { onscan: (r: ScanResult) => void; paused?: boolean; hint?: string; compact?: boolean } = $props();

  let video: HTMLVideoElement;
  let scanner: Scanner | null = null;
  let error = $state("");
  let starting = $state(true);
  let flashKind = $state<"" | "ok" | "error" | "info">("");
  let flashTimer = 0;

  export function flash(kind: "ok" | "error" | "info") {
    flashKind = kind;
    clearTimeout(flashTimer);
    flashTimer = window.setTimeout(() => (flashKind = ""), 450);
  }

  export function reset() {
    scanner?.reset();
  }

  $effect(() => {
    if (scanner) scanner.paused = paused;
  });

  async function start() {
    error = "";
    starting = true;
    scanner?.stop();
    scanner = new Scanner(video, (r) => onscan(r));
    scanner.paused = paused;
    try {
      await scanner.start();
    } catch (e: any) {
      if (e?.name === "NotAllowedError") {
        error = "Camera access was denied. Allow it in the browser's site settings, then try again.";
      } else if (e?.name === "NotFoundError") {
        error = "No camera found.";
      } else {
        error = e?.message ?? String(e);
      }
    } finally {
      starting = false;
    }
  }

  onMount(() => {
    start();
    const onVis = () => {
      if (document.hidden) scanner?.stop();
      else start();
    };
    document.addEventListener("visibilitychange", onVis);
    return () => {
      document.removeEventListener("visibilitychange", onVis);
      scanner?.stop();
    };
  });
</script>

<div class="scanner" class:compact class:paused>
  <!-- svelte-ignore a11y_media_has_caption -->
  <video bind:this={video} playsinline muted></video>
  <div class="frame" aria-hidden="true"><span></span></div>
  {#if flashKind}<div class="flash {flashKind}"></div>{/if}
  {#if error}
    <div class="msg">
      <p>{error}</p>
      <button class="btn small" onclick={start}>Try again</button>
    </div>
  {:else if starting}
    <div class="msg"><p>Starting camera…</p></div>
  {:else if hint}
    <div class="hint">{hint}</div>
  {/if}
</div>

<style>
  .scanner {
    position: relative;
    background: #000;
    overflow: hidden;
    aspect-ratio: 4 / 3;
    max-height: 62dvh;
    width: 100%;
  }
  .scanner.compact {
    aspect-ratio: 16 / 10;
    border-radius: var(--radius);
  }
  video {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .paused video {
    opacity: 0.45;
  }
  .frame {
    position: absolute;
    inset: 10%;
    pointer-events: none;
  }
  .frame::before,
  .frame::after,
  .frame span::before,
  .frame span::after {
    content: "";
    position: absolute;
    width: 28px;
    height: 28px;
    border-color: rgb(255 255 255 / 0.85);
    border-style: solid;
    border-width: 0;
  }
  .frame::before {
    top: 0;
    left: 0;
    border-top-width: 3px;
    border-left-width: 3px;
  }
  .frame::after {
    top: 0;
    right: 0;
    border-top-width: 3px;
    border-right-width: 3px;
  }
  .frame span::before {
    bottom: 0;
    left: 0;
    border-bottom-width: 3px;
    border-left-width: 3px;
  }
  .frame span::after {
    bottom: 0;
    right: 0;
    border-bottom-width: 3px;
    border-right-width: 3px;
  }
  .flash {
    position: absolute;
    inset: 0;
    pointer-events: none;
    animation: flash 0.45s ease-out forwards;
  }
  .flash.ok {
    box-shadow: inset 0 0 0 6px var(--mark);
    background: rgb(255 214 10 / 0.25);
  }
  .flash.error {
    box-shadow: inset 0 0 0 6px #ff3b30;
    background: rgb(255 59 48 / 0.2);
  }
  .flash.info {
    box-shadow: inset 0 0 0 6px #fff;
  }
  @keyframes flash {
    to {
      opacity: 0;
    }
  }
  .msg {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 0.75rem;
    padding: 1.5rem;
    color: #fff;
    text-align: center;
  }
  .hint {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    padding: 0.5rem 0.75rem;
    color: #fff;
    font-size: 0.88rem;
    text-align: center;
    background: linear-gradient(transparent, rgb(0 0 0 / 0.55));
  }
</style>
