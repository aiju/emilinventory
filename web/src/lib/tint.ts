import type { Item, PathEntry } from "./api";

const N = 8;

/**
 * The "area" whose colour a thing takes: the second level of its location
 * (Flat › Kitchen › …), since most homes have one all-encompassing top
 * level. Rooms and top-level containers have their own colour; things
 * lying directly in a top-level place take its colour; things without a
 * location stay grey.
 */
function areaId(it: { id: number; kind: string; path: PathEntry[] }): number | null {
  if (it.path.length >= 2) return it.path[1].id;
  if (it.kind === "container") return it.id;
  return it.path.length ? it.path[0].id : null;
}

/** Palette index for a place ID: consecutive IDs get different colours. */
export function tintIndex(id: number | null): number | null {
  return id === null ? null : ((id % N) + N) % N;
}

/** Inline style setting --tile/--tile-ink for a thing, by its place. */
export function tint(it: Pick<Item, "id" | "kind" | "path">): string {
  return tintStyle(tintIndex(areaId(it)));
}

/** Same, for an area ID given directly (e.g. a path entry). */
export function tintFor(id: number | null): string {
  return tintStyle(tintIndex(id));
}

function tintStyle(i: number | null): string {
  if (i === null) return "--tile: var(--tn-bg); --tile-ink: var(--tn-ink)";
  return `--tile: var(--t${i}-bg); --tile-ink: var(--t${i}-ink)`;
}
