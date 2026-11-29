import { SvelteMap, SvelteSet } from "svelte/reactivity";
import { api, type Item } from "./api";

const KEY = "treeExpanded";

/** State of the container tree on the start page (expanded nodes are remembered per device). */
export class Tree {
  expanded: SvelteSet<number>;
  children = new SvelteMap<number, Item[]>();
  private loading = new Set<number>();
  /** True if this device has no remembered state yet. */
  fresh: boolean;

  constructor() {
    let saved: number[] | null = null;
    try {
      saved = JSON.parse(localStorage.getItem(KEY) ?? "null");
    } catch {
      saved = null;
    }
    this.fresh = !Array.isArray(saved);
    this.expanded = new SvelteSet(Array.isArray(saved) ? saved : []);
  }

  private save() {
    try {
      localStorage.setItem(KEY, JSON.stringify([...this.expanded]));
    } catch {
      /* storage unavailable */
    }
  }

  toggle(id: number) {
    if (this.expanded.has(id)) this.expanded.delete(id);
    else this.expanded.add(id);
    this.save();
  }

  expand(ids: number[]) {
    for (const id of ids) this.expanded.add(id);
    this.save();
  }

  collapseAll() {
    this.expanded.clear();
    this.save();
  }

  async load(id: number) {
    if (this.loading.has(id) || this.children.has(id)) return;
    this.loading.add(id);
    try {
      this.children.set(id, await api.children(id));
    } catch {
      this.children.set(id, []);
    } finally {
      this.loading.delete(id);
    }
  }
}
