// Decodes camera frames off the main thread so the preview stays smooth.
import { decode } from "./decode";

self.onmessage = async (e: MessageEvent<{ id: number; buf: ArrayBuffer; w: number; h: number }>) => {
  const { id, buf, w, h } = e.data;
  const t = performance.now();
  try {
    const result = await decode(new ImageData(new Uint8ClampedArray(buf), w, h));
    self.postMessage({ id, result, ms: performance.now() - t });
  } catch (err) {
    self.postMessage({ id, result: null, error: String(err), ms: performance.now() - t });
  }
};
