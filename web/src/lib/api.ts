export type Kind = "item" | "container";

export interface PathEntry {
  id: number;
  name: string;
}

export interface Photo {
  id: string;
  width: number;
  height: number;
}

export interface Barcode {
  code: string;
  format?: string;
}

export interface Item {
  id: number;
  kind: Kind;
  parent_id: number | null;
  fields: Record<string, unknown>;
  rev: number;
  created_at: number;
  updated_at: number;
  deleted_at?: number;
  path: PathEntry[];
  photos: Photo[];
  barcodes?: Barcode[];
  child_count: number;
}

export interface Field {
  key: string;
  label: string;
  type: "text" | "longtext" | "number" | "icon";
  required?: boolean;
  searchable?: boolean;
  hint?: string;
}

export interface LabelSize {
  key: string;
  name: string;
  width_mm: number;
  height_mm: number;
  compact: boolean;
}

export interface Config {
  user: string;
  base_url: string;
  fields: Field[];
  label_sizes: LabelSize[];
  label_size: string;
}

export interface Change {
  old: unknown;
  new: unknown;
}

export interface HistoryEntry {
  id: number;
  item_id: number;
  item_name?: string;
  rev: number;
  at: number;
  actor: string;
  op: string;
  changes: {
    fields?: Record<string, Change>;
    kind?: Change;
    parent?: Change;
    barcodes?: Change;
    photo?: string;
  };
  names: Record<string, string>;
}

export interface Suggestion {
  source: string;
  name: string;
  description?: string;
  image_url?: string;
}

export interface BarcodeResult {
  code: string;
  items: Item[];
  suggestion: Suggestion | null;
}

export class ApiError extends Error {
  constructor(
    public status: number,
    message: string,
  ) {
    super(message);
  }
}

let onUnauthorized: () => void = () => {};
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn;
}

export async function request<T>(method: string, url: string, body?: unknown): Promise<T> {
  const init: RequestInit = { method, headers: {} };
  if (body instanceof Blob) {
    init.body = body;
    (init.headers as Record<string, string>)["Content-Type"] = body.type || "application/octet-stream";
  } else if (body !== undefined) {
    init.body = JSON.stringify(body);
    (init.headers as Record<string, string>)["Content-Type"] = "application/json";
  }
  let res: Response;
  try {
    res = await fetch(url, init);
  } catch {
    throw new ApiError(0, "Can't reach the server. Are you offline?");
  }
  if (res.status === 401 && url.startsWith("/api/")) {
    onUnauthorized();
  }
  const text = await res.text();
  let data: any = undefined;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = undefined;
    }
  }
  if (!res.ok) {
    throw new ApiError(res.status, data?.error ?? `${res.status} ${res.statusText}`);
  }
  return data as T;
}

export const api = {
  config: () => request<Config>("GET", "/api/config"),
  item: (id: number) => request<Item>("GET", `/api/items/${id}`),
  children: (id: number) => request<Item[]>("GET", `/api/items/${id}/children`),
  history: (id: number) => request<HistoryEntry[]>("GET", `/api/items/${id}/history`),
  create: (body: { kind: Kind; parent_id: number | null; fields: Record<string, unknown>; barcodes?: Barcode[] }) =>
    request<Item>("POST", "/api/items", body),
  update: (
    id: number,
    patch: { fields?: Record<string, unknown>; kind?: Kind; barcodes?: Barcode[]; expect_rev?: number },
  ) => request<Item>("PATCH", `/api/items/${id}`, patch),
  move: (id: number, parent_id: number | null) =>
    request<{ item: Item; previous_parent_id: number | null }>("POST", `/api/items/${id}/move`, { parent_id }),
  remove: (id: number, contents: "" | "move_up" | "recursive" = "") =>
    request<void>("DELETE", `/api/items/${id}${contents ? `?contents=${contents}` : ""}`),
  restore: (id: number) => request<Item>("POST", `/api/items/${id}/restore`),
  addPhoto: (id: number, blob: Blob) => request<Photo>("POST", `/api/items/${id}/photos`, blob),
  addPhotoFromURL: (id: number, url: string) => request<Photo>("POST", `/api/items/${id}/photos/from-url`, { url }),
  reorderPhotos: (id: number, order: string[]) => request<void>("PUT", `/api/items/${id}/photos`, { order }),
  deletePhoto: (pid: string) => request<void>("DELETE", `/api/photos/${pid}`),
  search: (q: string, kind = "") =>
    request<Item[]>("GET", `/api/search?q=${encodeURIComponent(q)}${kind ? `&kind=${kind}` : ""}`),
  top: () => request<Item[]>("GET", "/api/top"),
  recent: () => request<Item[]>("GET", "/api/recent"),
  trash: () => request<Item[]>("GET", "/api/trash"),
  containers: () => request<Item[]>("GET", "/api/containers"),
  activity: () => request<HistoryEntry[]>("GET", "/api/activity"),
  barcode: (code: string) => request<BarcodeResult>("GET", `/api/barcode/${encodeURIComponent(code)}`),
};

export function name(it: { fields: Record<string, unknown> }): string {
  return (it.fields.name as string) ?? "";
}

export function icon(it: { fields: Record<string, unknown> }): string {
  return (it.fields.icon as string) ?? "";
}

const graphemes = new Intl.Segmenter(undefined, { granularity: "grapheme" });

/** True for two-character icons, which need a smaller font to fit a tile. */
export function iconWide(it: { fields: Record<string, unknown> }): boolean {
  return Array.from(graphemes.segment(icon(it))).length > 1;
}

export function pathString(it: Item): string {
  return it.path.map((p) => p.name).join(" › ");
}

export function thumb(p: Photo): string {
  return `/photos/${p.id}.t.jpg`;
}

export function full(p: Photo): string {
  return `/photos/${p.id}.jpg`;
}
