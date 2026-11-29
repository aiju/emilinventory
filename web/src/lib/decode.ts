// Barcode decoding shared by the scan worker and the main-thread fallback.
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

const options: ReaderOptions = {
  tryHarder: true,
  tryRotate: true,
  tryInvert: true,
  tryDownscale: true,
  maxNumberOfSymbols: 1,
  formats: ["QRCode", "MicroQRCode", "DataMatrix", "EAN13", "EAN8", "UPCA", "UPCE", "Code128", "Code39", "ITF"],
};

export async function decode(img: ImageData): Promise<ScanResult | null> {
  const res = await readBarcodes(img, options);
  const r = res.find((r) => r.isValid && r.text);
  return r ? { text: r.text, format: r.format } : null;
}
