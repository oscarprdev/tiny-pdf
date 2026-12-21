"use client";

import { createContext, use, useState, type ReactNode } from "react";
import type { ToolId } from "@/lib/tools";

interface Workspace {
  tool: ToolId | null; // the action chosen in the left sidebar; its details show on the right
  setTool: (tool: ToolId | null) => void;
}

const WorkspaceContext = createContext<Workspace | null>(null);

export function WorkspaceProvider({ children }: { children: ReactNode }) {
  const [tool, setTool] = useState<ToolId | null>(null);
  return <WorkspaceContext value={{ tool, setTool }}>{children}</WorkspaceContext>;
}

export function useWorkspace(): Workspace {
  const workspace = use(WorkspaceContext);
  if (!workspace) throw new Error("WorkspaceProvider is missing");
  return workspace;
}
