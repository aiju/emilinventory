import type { LabelSize } from "./api";

/**
 * Prints labels from the current page, one page per label, through the
 * system print dialog (AirPrint on iOS/macOS). The page is the whole label;
 * the image covers only the printable area, and the page margins are the
 * printer's unprintable border, so nothing is cut off or pushed onto an
 * extra page.
 */
export async function printLabels(ids: number[], size: LabelSize, withName = true, half = false) {
  document.getElementById("print-root")?.remove();
  document.getElementById("print-style")?.remove();

  const w = size.width_mm;
  const h = size.height_mm;
  const mx = (w - size.print_width_mm) / 2;
  const my = (h - size.print_height_mm) / 2;
  // A hair smaller than the printable area, so rounding can't spill over.
  const iw = size.print_width_mm - 0.3;
  const ih = size.print_height_mm - 0.3;
  const style = document.createElement("style");
  style.id = "print-style";
  style.textContent = `
    @page { size: ${w}mm ${h}mm; margin: ${my.toFixed(2)}mm ${mx.toFixed(2)}mm; }
    @media screen { #print-root { display: none; } }
    @media print {
      html, body { margin: 0 !important; padding: 0 !important; background: #fff !important; }
      body > *:not(#print-root) { display: none !important; }
      #print-root img { display: block; margin: 0 auto; width: ${iw.toFixed(2)}mm; height: ${ih.toFixed(2)}mm; break-inside: avoid; break-after: page; page-break-after: always; }
      #print-root img:last-child { break-after: auto; page-break-after: auto; }
    }`;
  const root = document.createElement("div");
  root.id = "print-root";
  const imgs = ids.map((id) => {
    const img = document.createElement("img");
    img.src = `/api/items/${id}/label.png?size=${size.key}${withName ? "" : "&name=0"}${half ? "&half=1" : ""}`;
    img.alt = "";
    root.append(img);
    return img;
  });
  document.head.append(style);
  document.body.append(root);
  await Promise.all(imgs.map((i) => i.decode().catch(() => {})));
  window.print();
}
