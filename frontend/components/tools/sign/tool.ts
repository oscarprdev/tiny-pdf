import { Signature } from "lucide-react";
import type { Tool } from "@/lib/tools";
import { SignPanel } from "./sign-panel";

// Drawing is what every server can do; the panel gates the other ways itself.
export const tool: Tool | null = { id: "sign", label: "Sign", icon: Signature, Panel: SignPanel, backend: "sign-draw" };
