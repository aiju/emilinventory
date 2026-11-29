<script lang="ts">
  import { onMount } from "svelte";
  import { Scanner, scanImage, type ScanResult, type ScannerStatus } from "../lib/scanner";
  import Icon from "./Icon.svelte";

  let {
    onscan,
    paused = false,
    hint = "",
    compact = false,
  }: { onscan: (r: ScanResult) => void; paused?: boolean; hint?: string; compact?: boolean } = $props();

  let video: HTMLVideoElement;
  let photoInput: HTMLInputElement;
  let scanner: Scanner | null = null;
  let error = $state("");
  let starting = $state(true);
  let status = $state<ScannerStatus | null>(null);
  let note = $state("");
  let readingPhoto = $state(false);
  let showInfo = $state(readInfoPref());
  let flashKind = $state<"" | "ok" | "error" | "info">("");
  let flashTimer = 0;
  let noteTimer = 0;

  const zoomSteps = $derived.by(() => {
    const r = status?.zoomRange;
    if (!r || r[1] - r[0] < 0.5) return [];
    return [r[0], 1.5, 2, 3, 5].filter((z, i, a) => z >= r[0] && z <= r[1] && a.indexOf(z) === i);
  });

  function readInfoPref() {
    try {
      return localStorage.getItem("scanInfo") === "1";
    } catch {
      return false;
    }
  }

  export function flash(kind: "ok" | "error" | "info") {
    flashKind = kind;
    clearTimeout(flashTimer);
    flashTimer = window.setTimeout(() => (flashKind = ""), 450);
  }

  export function reset() {
    scanner?.reset();
  }

  function say(text: string) {
    note = text;
    clearTimeout(noteTimer);
    noteTimer = window.setTimeout(() => (note = ""), 4000);
  }

  $effect(() => {
    if (scanner) scanner.paused = paused || readingPhoto;
  });

  async function start(deviceId?: string) {
    error = "";
    starting = true;
    scanner?.stop();
    scanner = new Scanner(video, (r) => onscan(r), (s) => (status = s));
    scanner.paused = paused;
    try {
      await scanner.start(deviceId);
    } catch (e: any) {
      if (e?.name === "NotAllowedError") {
        error = "Camera access was denied. Allow it in the browser's site settings, then try again.";
      } else if (e?.name === "NotFoundError" || e?.name === "OverconstrainedError") {
        error = "No camera found.";
      } else {
        error = e?.message ?? String(e);
      }
    } finally {
      starting = false;
    }
  }

  async function photo(files: FileList | null) {
    const f = files?.[0];
    photoInput.value = "";
    if (!f) return;
    readingPhoto = true;
    try {
      const r = await scanImage(f);
      if (r) onscan(r);
      else {
        say("No code found in that photo. Fill the picture with the barcode and keep it sharp.");
        flash("error");
      }
    } catch (e) {
      say(`Couldn't read the photo: ${e instanceof Error ? e.message : e}`);
    } finally {
      readingPhoto = false;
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
  {#if flashKind}<div class="flash {flashKind}"></div>{/if}

  {#if error}
    <div class="msg">
      <p>{error}</p>
      <div class="row">
        <button class="btn small" onclick={() => start()}>Try again</button>
        <button class="btn small" onclick={() => photoInput.click()}><Icon name="camera" size={16} /> Use a photo</button>
      </div>
    </div>
  {:else if starting}
    <div class="msg"><p>Starting camera…</p></div>
  {:else}
    {#if showInfo && status}
      <div class="info mono">
        {status.camera || "camera"} · {status.width}×{status.height}{status.zoom ? ` · zoom ${status.zoom}` : ""}
        {status.zoomRange ? ` (${status.zoomRange[0]}–${status.zoomRange[1]})` : ""} · {status.decodeMs} ms · {status.fps}/s
      </div>
    {/if}
    {#if readingPhoto}
      <div class="msg"><p>Reading photo…</p></div>
    {:else if note}
      <div class="note">{note}</div>
    {:else if hint}
      <div class="hint">{hint}</div>
    {/if}
  {/if}

  <div class="tools">
    {#if zoomSteps.length}
      <div class="zoom" role="group" aria-label="Zoom">
        {#each zoomSteps as z (z)}
          <button class:on={status?.zoom === z} onclick={() => scanner?.setZoom(z)}>{z}×</button>
        {/each}
      </div>
    {/if}
    {#if status && status.torch !== null}
      <button class="tool" class:on={status.torch} aria-label="Light" onclick={() => scanner?.setTorch(!status!.torch)}>
        <Icon name="torch" size={18} />
      </button>
    {/if}
    {#if status && status.cameras.length > 1}
      <label class="tool" aria-label="Choose camera">
        <Icon name="camera" size={18} />
        <select
          value={status.cameras.find((c) => c.label === status!.camera)?.deviceId ?? ""}
          onchange={(e) => {
            const c = status!.cameras.find((c) => c.deviceId === e.currentTarget.value);
            if (c) {
              Scanner.chooseCamera(c);
              start(c.deviceId);
            }
          }}
        >
          {#each status.cameras as c (c.deviceId)}
            <option value={c.deviceId}>{c.label}</option>
          {/each}
        </select>
      </label>
    {/if}
    <button
      class="tool"
      class:on={showInfo}
      aria-label="Camera details"
      onclick={() => {
        showInfo = !showInfo;
        try {
          localStorage.setItem("scanInfo", showInfo ? "1" : "0");
        } catch {
          /* ignore */
        }
      }}>i</button
    >
    <div class="spacer"></div>
    <button class="tool photo" onclick={() => photoInput.click()} disabled={readingPhoto}>
      <Icon name="camera" size={18} /> Photo
    </button>
  </div>
  <input bind:this={photoInput} type="file" accept="image/*" capture="environment" hidden onchange={(e) => photo(e.currentTarget.files)} />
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
    inset: 0 0 52px;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 0.75rem;
    padding: 1.5rem;
    color: #fff;
    text-align: center;
  }
  .hint,
  .note {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 48px;
    padding: 0.4rem 0.75rem;
    color: #fff;
    font-size: 0.86rem;
    text-align: center;
    text-shadow: 0 1px 3px rgb(0 0 0 / 0.6);
  }
  .note {
    background: rgb(0 0 0 / 0.6);
  }
  .info {
    position: absolute;
    top: 0;
    left: 0;
    right: 0;
    padding: 0.3rem 0.5rem;
    font-size: 0.7rem;
    color: #fff;
    background: rgb(0 0 0 / 0.5);
  }
  .tools {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    display: flex;
    align-items: center;
    gap: 0.4rem;
    padding: 0.4rem 0.5rem;
    background: linear-gradient(transparent, rgb(0 0 0 / 0.55));
  }
  .tool,
  .zoom button {
    position: relative;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 0.3rem;
    height: 34px;
    min-width: 34px;
    padding: 0 0.55rem;
    border-radius: 999px;
    border: 0;
    background: rgb(0 0 0 / 0.55);
    color: #fff;
    font: 600 0.82rem/1 var(--sans);
    cursor: pointer;
  }
  .tool.on,
  .zoom button.on {
    background: var(--mark);
    color: var(--mark-fg);
  }
  .tool.photo {
    background: #fff;
    color: #111;
    padding: 0 0.8rem;
  }
  .zoom {
    display: flex;
    gap: 2px;
    background: rgb(0 0 0 / 0.55);
    border-radius: 999px;
    padding: 2px;
  }
  .zoom button {
    height: 30px;
    min-width: 36px;
    background: none;
  }
  .tool select {
    position: absolute;
    inset: 0;
    opacity: 0;
    font-size: 16px;
    cursor: pointer;
  }
</style>
