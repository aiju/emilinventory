import { prepareZXingModule, readBarcodes, type ReaderOptions } from "zxing-wasm/reader";
import wasmUrl from "zxing-wasm/reader/zxing_reader.wasm?url";

prepareZXingModule({
  overrides: {
    locateFile: (path: string, prefix: string) => (path.endsWith(".wasm") ? wasmUrl : prefix + path),
  },
});

export interface ScanResult {
  text: string;
  format: string;
}

const readerOptions: ReaderOptions = {
  tryHarder: true,
  maxNumberOfSymbols: 1,
  formats: ["QRCode", "MicroQRCode", "DataMatrix", "EAN13", "EAN8", "UPCA", "UPCE", "Code128", "Code39", "ITF"],
};

/** Decode barcodes in a still image (e.g. a photo). */
export async function scanImage(blob: Blob): Promise<ScanResult | null> {
  const res = await readBarcodes(blob, readerOptions);
  const r = res.find((r) => r.isValid);
  return r ? { text: r.text, format: r.format } : null;
}

/**
 * Continuously scans the camera picture. Calls onResult for each new code;
 * a code that stays in view is only reported once (it has to leave the
 * picture for a moment before it counts again).
 */
export class Scanner {
  private stream: MediaStream | null = null;
  private canvas = document.createElement("canvas");
  private ctx = this.canvas.getContext("2d", { willReadFrequently: true })!;
  private timer = 0;
  private stopped = false;
  private lastText = "";
  private lastSeen = 0;
  private frame = 0;
  paused = false;

  constructor(
    private video: HTMLVideoElement,
    private onResult: (r: ScanResult) => void,
  ) {}

  async start() {
    this.stopped = false;
    if (!navigator.mediaDevices?.getUserMedia) {
      throw new Error("This browser can't use the camera here (it needs HTTPS).");
    }
    this.stream = await navigator.mediaDevices.getUserMedia({
      audio: false,
      video: {
        facingMode: { ideal: "environment" },
        width: { ideal: 1920 },
        height: { ideal: 1080 },
      },
    });
    if (this.stopped) {
      this.release();
      return;
    }
    this.video.srcObject = this.stream;
    this.video.setAttribute("playsinline", "");
    this.video.muted = true;
    await this.video.play().catch(() => {});
    // Ask for continuous autofocus where supported (helps with small codes).
    const track = this.stream.getVideoTracks()[0];
    try {
      const caps = (track.getCapabilities?.() ?? {}) as any;
      if (caps.focusMode?.includes("continuous")) {
        await track.applyConstraints({ advanced: [{ focusMode: "continuous" } as any] });
      }
    } catch {
      /* not supported */
    }
    this.schedule(0);
  }

  /** Forget the last code, so showing it again triggers again. */
  reset() {
    this.lastText = "";
  }

  stop() {
    this.stopped = true;
    clearTimeout(this.timer);
    this.release();
  }

  private release() {
    this.stream?.getTracks().forEach((t) => t.stop());
    this.stream = null;
    this.video.srcObject = null;
  }

  private schedule(ms: number) {
    if (!this.stopped) this.timer = window.setTimeout(() => this.tick(), ms);
  }

  private async tick() {
    const v = this.video;
    if (v.readyState < 2 || !v.videoWidth) {
      this.schedule(150);
      return;
    }
    // While paused we keep looking (more slowly) without reporting, so a
    // code that is still in view when scanning resumes doesn't fire again.
    const paused = this.paused;
    // Scan the middle of the picture. Every other frame is scaled down to
    // ~1000px (fast, plenty for QR labels and big barcodes); the others use
    // full resolution, which small or distant 1D barcodes need (they must
    // span ~14% of the picture width when scaled down, ~9% at full size).
    const cropW = v.videoWidth * 0.8;
    const cropH = v.videoHeight * 0.8;
    const scale = Math.min(1, (this.frame++ % 2 ? 1000 : 1920) / cropW);
    this.canvas.width = Math.round(cropW * scale);
    this.canvas.height = Math.round(cropH * scale);
    this.ctx.drawImage(
      v,
      (v.videoWidth - cropW) / 2,
      (v.videoHeight - cropH) / 2,
      cropW,
      cropH,
      0,
      0,
      this.canvas.width,
      this.canvas.height,
    );
    const img = this.ctx.getImageData(0, 0, this.canvas.width, this.canvas.height);
    try {
      const results = await readBarcodes(img, readerOptions);
      const r = results.find((r) => r.isValid && r.text);
      const now = performance.now();
      if (r) {
        const fresh = r.text !== this.lastText || now - this.lastSeen > 1500;
        this.lastText = r.text;
        this.lastSeen = now;
        if (fresh && !paused && !this.paused && !this.stopped) this.onResult({ text: r.text, format: r.format });
      }
    } catch (e) {
      console.error("scan failed", e);
      this.schedule(500);
      return;
    }
    this.schedule(paused ? 250 : 60);
  }
}

export type Scanned =
  | { kind: "item"; id: number }
  | { kind: "barcode"; code: string; format: string }
  | { kind: "other"; text: string };

const matrixFormats = new Set(["QRCode", "MicroQRCode", "DataMatrix"]);

/** Works out what a scanned code refers to. */
export function interpret(r: ScanResult): Scanned {
  const text = r.text.trim();
  if (matrixFormats.has(r.format)) {
    const m = /^https?:\/\/[^/]+\/i\/(\d{5})\/?$/i.exec(text) ?? /^#?(\d{5})$/.exec(text);
    if (m) return { kind: "item", id: Number(m[1]) };
    return { kind: "other", text };
  }
  return { kind: "barcode", code: text, format: r.format };
}
