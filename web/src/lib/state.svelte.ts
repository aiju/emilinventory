import type { Config } from "./api";

export interface Toast {
  id: number;
  text: string;
  kind: "info" | "error" | "ok";
  action?: { label: string; run: () => void };
}

export const app = $state<{
  config: Config | null;
  authed: boolean | null;
  toasts: Toast[];
}>({ config: null, authed: null, toasts: [] });

let nextToast = 1;

export function toast(text: string, kind: Toast["kind"] = "info", action?: Toast["action"], ms = 3500) {
  const t: Toast = { id: nextToast++, text, kind, action };
  app.toasts = [...app.toasts.slice(-2), t];
  setTimeout(() => dismiss(t.id), action ? ms + 2500 : ms);
}

export function dismiss(id: number) {
  app.toasts = app.toasts.filter((t) => t.id !== id);
}

export function errorToast(e: unknown) {
  toast(e instanceof Error ? e.message : String(e), "error");
}
