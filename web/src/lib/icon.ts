// Icons are stored as a string (see validateIcon in internal/store/fields.go):
// plain text is one or two characters; "scheme:value" is reserved for other
// kinds of icon (e.g. uploaded images) added later. Everything that draws an
// icon goes through parseIcon / IconView, so new kinds only need changes there.

export type ParsedIcon =
  | { kind: "none" }
  | { kind: "text"; text: string; wide: boolean }
  | { kind: "unknown"; raw: string }; // a kind of icon this version can't draw

const graphemes = new Intl.Segmenter(undefined, { granularity: "grapheme" });

export function parseIcon(v: unknown): ParsedIcon {
  if (typeof v !== "string" || !v) return { kind: "none" };
  if (/^[a-z][a-z0-9+.-]*:/.test(v)) return { kind: "unknown", raw: v };
  return { kind: "text", text: v, wide: Array.from(graphemes.segment(v)).length > 1 };
}

export function iconOf(it: { fields: Record<string, unknown> }): ParsedIcon {
  return parseIcon(it.fields.icon);
}
