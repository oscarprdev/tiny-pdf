import { useEffect, useEffectEvent } from "react";

/**
 * Calls `show` with the rest of the id when the address or a clicked link
 * points at "#<prefix>…". A click counts too: following the same anchor twice
 * changes no address.
 */
export function useAnchor(prefix: string, show: (id: string) => void) {
  const follow = useEffectEvent((hash: string) => {
    if (hash.startsWith(`#${prefix}`)) show(hash.slice(prefix.length + 1));
  });

  useEffect(() => {
    const changed = () => follow(window.location.hash);
    const clicked = (e: MouseEvent) => {
      const link = e.target instanceof Element ? e.target.closest("a[href^='#']") : null;
      if (link) follow(link.getAttribute("href") ?? "");
    };
    changed();
    window.addEventListener("hashchange", changed);
    document.addEventListener("click", clicked);
    return () => {
      window.removeEventListener("hashchange", changed);
      document.removeEventListener("click", clicked);
    };
  }, []);
}
