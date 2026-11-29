import { decode, type ScanResult } from "./decode";
import ScanWorker from "./scan.worker.ts?worker";

export type { ScanResult };

// ---- decoding (worker, with a main-thread fallback) ----

type Pending = { resolve: (r: { result: ScanResult | null; ms: number }) => void };

class Decoder {
  private worker: Worker | null = null;
  private pending = new Map<number, Pending>();
  private seq = 0;

  constructor() {
    try {
      this.worker = new ScanWorker();
      this.worker.onmessage = (e) => {
        const p = this.pending.get(e.data.id);
        this.pending.delete(e.data.id);
        if (e.data.error) console.error("decode failed", e.data.error);
        p?.resolve({ result: e.data.result, ms: e.data.ms });
      };
      this.worker.onerror = (e) => {
        console.error("scan worker failed, decoding on the main thread", e);
        this.worker = null;
        for (const p of this.pending.values()) p.resolve({ result: null, ms: 0 });
        this.pending.clear();
      };
    } catch {
      this.worker = null;
    }
  }

  async decode(img: ImageData): Promise<{ result: ScanResult | null; ms: number }> {
    if (!this.worker) {
      const t = performance.now();
      return { result: await decode(img), ms: performance.now() - t };
    }
    const id = ++this.seq;
    return new Promise((resolve) => {
      this.pending.set(id, { resolve });
      this.worker!.postMessage({ id, buf: img.data.buffer, w: img.width, h: img.height }, [img.data.buffer]);
    });
  }
}

let decoder: Decoder | null = null;
function getDecoder() {
  return (decoder ??= new Decoder());
}

function toImageData(source: CanvasImageSource, sx: number, sy: number, sw: number, sh: number, maxEdge: number) {
  const scale = Math.min(1, maxEdge / Math.max(sw, sh));
  const canvas = document.createElement("canvas");
  canvas.width = Math.max(1, Math.round(sw * scale));
  canvas.height = Math.max(1, Math.round(sh * scale));
  const ctx = canvas.getContext("2d", { willReadFrequently: true })!;
  ctx.drawImage(source, sx, sy, sw, sh, 0, 0, canvas.width, canvas.height);
  return ctx.getImageData(0, 0, canvas.width, canvas.height);
}

/** Decode a still image, e.g. a photo taken with the phone's camera app. */
export async function scanImage(blob: Blob): Promise<ScanResult | null> {
  const bitmap = await createImageBitmap(blob, { imageOrientation: "from-image" } as ImageBitmapOptions);
  try {
    // A 12 MP photo is more than needed; ~3000px keeps fine bars intact.
    for (const edge of [3000, 1600]) {
      const img = toImageData(bitmap, 0, 0, bitmap.width, bitmap.height, edge);
      const { result } = await getDecoder().decode(img);
      if (result) return result;
    }
    return null;
  } finally {
    bitmap.close();
  }
}

// ---- cameras ----

export interface CameraInfo {
  deviceId: string;
  label: string;
}

const CAMERA_KEY = "scanCamera";
const ZOOM_KEY = "scanZoom";

function saved<T>(key: string): T | null {
  try {
    return JSON.parse(localStorage.getItem(key) ?? "null");
  } catch {
    return null;
  }
}

function save(key: string, v: unknown) {
  try {
    localStorage.setItem(key, JSON.stringify(v));
  } catch {
    /* storage unavailable */
  }
}

async function backCameras(): Promise<CameraInfo[]> {
  const all = (await navigator.mediaDevices.enumerateDevices()).filter((d) => d.kind === "videoinput");
  const back = all.filter((d) => !/front|facetime|user/i.test(d.label));
  return (back.length ? back : all).map((d) => ({ deviceId: d.deviceId, label: d.label || "Camera" }));
}

/**
 * Which camera to start with. On iPhones with several lenses the plain
 * "Back Camera" can't focus close up; the virtual multi-lens cameras can
 * switch to the macro-capable lens by themselves.
 */
function preferred(cams: CameraInfo[]): CameraInfo | undefined {
  const s = saved<CameraInfo>(CAMERA_KEY);
  if (s) {
    const m = cams.find((c) => c.deviceId === s.deviceId) ?? cams.find((c) => c.label === s.label);
    if (m) return m;
  }
  return (
    cams.find((c) => /back triple camera/i.test(c.label)) ??
    cams.find((c) => /back dual wide camera/i.test(c.label)) ??
    undefined
  );
}

export interface ScannerStatus {
  camera: string;
  cameras: CameraInfo[];
  width: number;
  height: number;
  zoom: number | null;
  zoomRange: [number, number] | null;
  torch: boolean | null;
  decodeMs: number;
  fps: number;
}

/**
 * Continuously scans the camera picture. Calls onResult for each new code;
 * a code that stays in view is only reported once (it has to leave the
 * picture for a moment before it counts again).
 */
export class Scanner {
  private stream: MediaStream | null = null;
  private track: MediaStreamTrack | null = null;
  private timer = 0;
  private stopped = false;
  private lastText = "";
  private lastSeen = 0;
  private frames: number[] = [];
  paused = false;
  status: ScannerStatus = {
    camera: "",
    cameras: [],
    width: 0,
    height: 0,
    zoom: null,
    zoomRange: null,
    torch: null,
    decodeMs: 0,
    fps: 0,
  };

  constructor(
    private video: HTMLVideoElement,
    private onResult: (r: ScanResult) => void,
    private onStatus: (s: ScannerStatus) => void = () => {},
  ) {}

  async start(deviceId?: string) {
    this.stopped = false;
    if (!navigator.mediaDevices?.getUserMedia) {
      throw new Error("This browser can't use the camera here (it needs HTTPS).");
    }
    const size = { width: { ideal: 1920 }, height: { ideal: 1080 } };
    const open = (video: MediaTrackConstraints) => navigator.mediaDevices.getUserMedia({ audio: false, video });

    let stream: MediaStream;
    if (deviceId) {
      stream = await open({ deviceId: { exact: deviceId }, ...size });
    } else {
      stream = await open({ facingMode: { ideal: "environment" }, ...size });
      // Camera names are only visible once we have permission; switch to a
      // better camera if there is one.
      const cams = await backCameras();
      const want = preferred(cams);
      const current = stream.getVideoTracks()[0]?.getSettings().deviceId;
      if (want && want.deviceId !== current) {
        try {
          const better = await open({ deviceId: { exact: want.deviceId }, ...size });
          stream.getTracks().forEach((t) => t.stop());
          stream = better;
        } catch {
          /* keep the default one */
        }
      }
    }
    if (this.stopped) {
      stream.getTracks().forEach((t) => t.stop());
      return;
    }
    this.stream = stream;
    this.track = stream.getVideoTracks()[0];
    this.video.srcObject = stream;
    this.video.setAttribute("playsinline", "");
    this.video.muted = true;
    await this.video.play().catch(() => {});

    const caps = (this.track.getCapabilities?.() ?? {}) as any;
    const advanced: any = {};
    if (caps.focusMode?.includes("continuous")) advanced.focusMode = "continuous";
    if (Object.keys(advanced).length) await this.track.applyConstraints({ advanced: [advanced] }).catch(() => {});

    this.status.cameras = await backCameras().catch(() => []);
    this.status.camera = this.track.label;
    this.status.zoomRange = caps.zoom ? [caps.zoom.min, caps.zoom.max] : null;
    this.status.torch = "torch" in caps ? false : null;
    // On iPhone multi-lens cameras zoom 1 is the ultra-wide view; 2x is the
    // main camera's view, so codes look big while the phone is far enough
    // away to focus. That's the default unless the user picked something else.
    let z = saved<Record<string, number>>(ZOOM_KEY)?.[this.track.label];
    if (!z && /back (triple|dual wide|dual) camera/i.test(this.track.label)) z = 2;
    if (z && this.status.zoomRange && this.status.zoomRange[1] >= z) await this.setZoom(z, false);
    this.readSettings();
    this.schedule(0);
  }

  private readSettings() {
    const s = (this.track?.getSettings() ?? {}) as any;
    this.status.width = s.width ?? this.video.videoWidth;
    this.status.height = s.height ?? this.video.videoHeight;
    if (this.status.zoomRange) this.status.zoom = s.zoom ?? this.status.zoom ?? this.status.zoomRange[0];
    this.onStatus({ ...this.status });
  }

  async setZoom(z: number, remember = true) {
    if (!this.track || !this.status.zoomRange) return;
    const [lo, hi] = this.status.zoomRange;
    z = Math.min(hi, Math.max(lo, z));
    await this.track.applyConstraints({ advanced: [{ zoom: z } as any] }).catch(() => {});
    this.status.zoom = z;
    if (remember) {
      save(ZOOM_KEY, { ...(saved<Record<string, number>>(ZOOM_KEY) ?? {}), [this.track.label]: z });
    }
    this.readSettings();
  }

  async setTorch(on: boolean) {
    if (!this.track || this.status.torch === null) return;
    await this.track.applyConstraints({ advanced: [{ torch: on } as any] }).catch(() => {});
    this.status.torch = on;
    this.onStatus({ ...this.status });
  }

  /** Remember a camera choice for this device (used by the next start()). */
  static chooseCamera(c: CameraInfo) {
    save(CAMERA_KEY, c);
  }

  /** Forget the last code, so showing it again triggers again. */
  reset() {
    this.lastText = "";
  }

  stop() {
    this.stopped = true;
    clearTimeout(this.timer);
    this.stream?.getTracks().forEach((t) => t.stop());
    this.stream = null;
    this.track = null;
    this.video.srcObject = null;
  }

  private schedule(ms: number) {
    if (!this.stopped) this.timer = window.setTimeout(() => this.tick(), ms);
  }

  private async tick() {
    const v = this.video;
    if (v.readyState < 2 || !v.videoWidth) {
      this.schedule(100);
      return;
    }
    // While paused we keep looking (more slowly) without reporting, so a
    // code that is still in view when scanning resumes doesn't fire again.
    const paused = this.paused;
    try {
      // The whole frame, not just the visible part: the preview crops the
      // sides, and a code that's half off-screen should still count.
      const img = toImageData(v, 0, 0, v.videoWidth, v.videoHeight, 1920);
      const { result, ms } = await getDecoder().decode(img);
      const now = performance.now();
      this.frames = [...this.frames.filter((t) => now - t < 2000), now];
      this.status.decodeMs = Math.round(ms);
      this.status.fps = Math.round(this.frames.length / 2);
      if (this.frames.length % 5 === 0) this.readSettings();
      if (result) {
        const fresh = result.text !== this.lastText || now - this.lastSeen > 1500;
        this.lastText = result.text;
        this.lastSeen = now;
        if (fresh && !paused && !this.paused && !this.stopped) this.onResult(result);
      }
    } catch (e) {
      console.error("scan failed", e);
      this.schedule(500);
      return;
    }
    this.schedule(paused ? 250 : 0);
  }
}

export type Scanned =
  | { kind: "item"; id: number }
  | { kind: "barcode"; code: string; format: string }
  | { kind: "other"; text: string };

const matrixFormats = new Set(["QRCode", "MicroQRCode", "DataMatrix"]);

/** Works out what a scanned (or typed) code refers to. */
export function interpret(r: ScanResult): Scanned {
  const text = r.text.trim();
  if (r.format === "typed") {
    const m = /^#?(\d{5})$/.exec(text);
    if (m) return { kind: "item", id: Number(m[1]) };
    return { kind: "barcode", code: text.replace(/[\s-]/g, ""), format: "typed" };
  }
  if (matrixFormats.has(r.format)) {
    const m = /^https?:\/\/[^/]+\/i\/(\d{5})\/?$/i.exec(text) ?? /^#?(\d{5})$/.exec(text);
    if (m) return { kind: "item", id: Number(m[1]) };
    return { kind: "other", text };
  }
  return { kind: "barcode", code: text, format: r.format };
}
