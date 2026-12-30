import { useSession } from "@/components/auth/session";
import { toolAccess, type ToolAccess } from "@/lib/tools";

/** Says whether this session may use a backend tool. Without one there is nothing to ask for. */
export function useToolAccess() {
  const { guest, tools } = useSession();
  return (backend?: string): ToolAccess => (backend ? toolAccess(tools[backend], guest) : "ok");
}
