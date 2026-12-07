import { request, type LabelSize } from "./api";
import { printLabels } from "./print";
import { app } from "./state.svelte";

export interface PrinterState {
  online: boolean;
  last_seen: number | null;
  version?: string;
  printer: {
    reachable: boolean;
    error?: string;
    known: boolean;
    media_width: number;
    media_length: number;
    errors?: string[];
  };
  size: LabelSize | null;
  unknown_media?: string;
}

export function printerState(): Promise<PrinterState> {
  return request<PrinterState>("GET", "/api/printer");
}

/** Can a job go straight to the printer right now? Otherwise, why not. */
export function readiness(s: PrinterState | null): { ready: boolean; why: string } {
  if (!s) return { ready: false, why: "" };
  if (!s.online) return { ready: false, why: "The printer helper isn't connected." };
  if (!s.printer.reachable) return { ready: false, why: s.printer.error || "The printer helper can't reach the printer." };
  if (s.unknown_media) return { ready: false, why: `The loaded roll (${s.unknown_media}) isn't supported.` };
  if (s.printer.errors?.length) return { ready: true, why: `Printer reports: ${s.printer.errors.join(", ")}` };
  return { ready: true, why: "" };
}

interface Job {
  id: number;
  status: "queued" | "printing" | "done" | "failed";
  error?: string;
}

/** Sends labels to the printer and waits until they're printed (or failed). */
export async function printDirect(ids: number[], withName = true, half = false): Promise<void> {
  let job = await request<Job>("POST", "/api/print", { ids, with_name: withName, half });
  const until = Date.now() + 60_000;
  while (job.status === "queued" || job.status === "printing") {
    if (Date.now() > until) throw new Error("The printer is taking too long; check it.");
    await new Promise((r) => setTimeout(r, 400));
    job = await request<Job>("GET", `/api/print/${job.id}`);
  }
  if (job.status === "failed") throw new Error(job.error || "Printing failed.");
}

/** The label size to use: the printer's loaded roll if known, else the one from Settings. */
export function effectiveSize(s: PrinterState | null): LabelSize {
  const cfg = app.config!;
  return s?.size ?? cfg.label_sizes.find((x) => x.key === cfg.label_size) ?? cfg.label_sizes[0];
}

/**
 * Prints labels: directly if the printer helper is connected, otherwise
 * through the system print dialog. Returns how it was printed.
 */
export async function printAuto(ids: number[], withName = true): Promise<"printer" | "dialog"> {
  const s = await printerState().catch(() => null);
  if (readiness(s).ready) {
    await printDirect(ids, withName);
    return "printer";
  }
  await printLabels(ids, effectiveSize(s), withName);
  return "dialog";
}
