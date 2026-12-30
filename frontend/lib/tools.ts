import type { LucideIcon } from "lucide-react";
import type { ComponentType } from "react";

export type ToolId = "convert" | "compress" | "organize" | "split" | "merge" | "protect" | "sign" | "watermark" | "ocr";

/** An action of the left sidebar. It works on the PDF that is open. */
export interface Tool {
  id: ToolId;
  label: string;
  icon: LucideIcon;
  Panel: ComponentType<{ pdfId: string }>; // the body of the right panel
  backend?: string; // the backend tool that decides who may use it; without it, everyone
}

/** A backend tool, as GET /api/health lists it. */
export interface ToolSupport {
  guests: boolean;
  available: boolean; // the server has the programs it runs
}

export type ToolAccess = "ok" | "sign-in" | "unavailable";

/**
 * Whether a backend tool can be used; the backend enforces it, this only lets
 * the UI say why not. A tool the backend doesn't list is unavailable, and a
 * guest is only asked to sign in for one that would then work.
 */
export function toolAccess(support: ToolSupport | undefined, guest: boolean): ToolAccess {
  if (!support?.available) return "unavailable";
  return guest && !support.guests ? "sign-in" : "ok";
}
