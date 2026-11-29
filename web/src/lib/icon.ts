// Icons are stored as "kind:value" (see normalizeIcon in
// internal/store/fields.go). Only "text:" (one or two characters) exists so
// far; other kinds (e.g. uploaded images) can be added later. Everything that
// draws an icon goes through parseIcon / IconView, so new kinds only need
// changes there.

export type ParsedIcon =
  | { kind: "none" }
  | { kind: "text"; text: string; wide: boolean }
  | { kind: "unknown"; raw: string }; // a kind of icon this version can't draw

const graphemes = new Intl.Segmenter(undefined, { granularity: "grapheme" });

export function parseIcon(v: unknown): ParsedIcon {
  if (typeof v !== "string" || !v) return { kind: "none" };
  if (v.startsWith("text:")) {
    const text = v.slice(5);
    return { kind: "text", text, wide: Array.from(graphemes.segment(text)).length > 1 };
  }
  return { kind: "unknown", raw: v };
}

/** The editable text of a text icon ("" for none or other kinds). */
export function iconText(v: unknown): string {
  const p = parseIcon(v);
  return p.kind === "text" ? p.text : "";
}

/** Stored form of a text icon typed by the user. */
export function textIcon(text: string): string {
  return text ? `text:${text}` : "";
}

export function iconOf(it: { fields: Record<string, unknown> }): ParsedIcon {
  return parseIcon(it.fields.icon);
}
