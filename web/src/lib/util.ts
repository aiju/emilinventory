/** Resize an image file on the device before uploading it. */
export async function prepareImage(file: Blob, maxEdge = 2048): Promise<Blob> {
  let bitmap: ImageBitmap;
  try {
    bitmap = await createImageBitmap(file, { imageOrientation: "from-image" });
  } catch {
    return file; // let the server try
  }
  const scale = Math.min(1, maxEdge / Math.max(bitmap.width, bitmap.height));
  const w = Math.round(bitmap.width * scale);
  const h = Math.round(bitmap.height * scale);
  const canvas = document.createElement("canvas");
  canvas.width = w;
  canvas.height = h;
  canvas.getContext("2d")!.drawImage(bitmap, 0, 0, w, h);
  bitmap.close();
  return new Promise((resolve) => canvas.toBlob((b) => resolve(b ?? file), "image/jpeg", 0.86));
}

// ---- scan feedback ----

let audio: AudioContext | null = null;

/** Call from a user gesture so that later beeps are allowed (iOS). */
export function unlockAudio() {
  try {
    audio ??= new AudioContext();
    if (audio.state === "suspended") audio.resume();
  } catch {
    /* no audio */
  }
}

export function beep(kind: "ok" | "error" | "info" = "ok") {
  if (!audio || audio.state !== "running") return;
  const tones = kind === "ok" ? [1320] : kind === "error" ? [220, 180] : [880];
  let t = audio.currentTime;
  for (const f of tones) {
    const o = audio.createOscillator();
    const g = audio.createGain();
    o.type = kind === "error" ? "square" : "sine";
    o.frequency.value = f;
    g.gain.setValueAtTime(0.0001, t);
    g.gain.exponentialRampToValueAtTime(0.25, t + 0.01);
    g.gain.exponentialRampToValueAtTime(0.0001, t + 0.12);
    o.connect(g).connect(audio.destination);
    o.start(t);
    o.stop(t + 0.13);
    t += 0.14;
  }
  navigator.vibrate?.(kind === "error" ? [60, 40, 60] : 40);
}

// ---- formatting ----

const rtf = new Intl.RelativeTimeFormat("en", { numeric: "auto" });

export function ago(ms: number): string {
  const s = (ms - Date.now()) / 1000;
  const abs = Math.abs(s);
  if (abs < 45) return "just now";
  if (abs < 3600) return rtf.format(Math.round(s / 60), "minute");
  if (abs < 86400) return rtf.format(Math.round(s / 3600), "hour");
  if (abs < 86400 * 7) return rtf.format(Math.round(s / 86400), "day");
  return new Date(ms).toLocaleDateString("en-GB", { day: "numeric", month: "short", year: "numeric" });
}

export function dateTime(ms: number): string {
  return new Date(ms).toLocaleString("en-GB", {
    day: "numeric",
    month: "short",
    year: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}

export function plural(n: number, one: string, many = one + "s"): string {
  return `${n} ${n === 1 ? one : many}`;
}

// ---- recently used containers (per device) ----

const RECENT_KEY = "recentContainers";

export function recentContainers(): number[] {
  try {
    return JSON.parse(localStorage.getItem(RECENT_KEY) ?? "[]");
  } catch {
    return [];
  }
}

export function rememberContainer(id: number) {
  try {
    const list = [id, ...recentContainers().filter((x) => x !== id)].slice(0, 8);
    localStorage.setItem(RECENT_KEY, JSON.stringify(list));
  } catch {
    /* storage unavailable */
  }
}

export const isTouch = matchMedia("(pointer: coarse)").matches;
