"use client";

import { ChevronDown, FileText, Menu } from "lucide-react";
import Link from "next/link";
import { useRef, type RefObject } from "react";
import { buttonClass } from "@/components/ui/button";
import { IconChip } from "@/components/ui/icon-chip";
import { APP_HOME } from "@/lib/files";
import { TOOL_ENTRIES } from "./content";

const LINKS = [
  { href: "#workflows", label: "Workflows" },
  { href: "#signing", label: "Signing" },
  { href: "#faq", label: "FAQ" },
  { href: "#accounts", label: "Accounts" },
];

const link = "rounded-pill px-3 py-2 outline-none transition-colors hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring";
// No display utilities on a popover: its own display:none hides it while closed.
const popover = "inset-x-auto top-16 bottom-auto m-0 max-h-[calc(100dvh-5rem)] overflow-y-auto rounded-tile border bg-popover p-2 text-foreground shadow-2xl";

/** The wordmark, the sections of the page and the ways into the app. It stays on top. */
export function Header() {
  const tools = useRef<HTMLDivElement>(null);
  const menu = useRef<HTMLDivElement>(null);
  // A popover stays open when a link inside it is followed on the same page.
  const closeOnLink = (ref: RefObject<HTMLDivElement | null>) => (e: { target: EventTarget }) => {
    if (e.target instanceof Element && e.target.closest("a")) ref.current?.hidePopover();
  };

  return (
    <header className="sticky top-0 z-30 border-b bg-background">
      <div className="flex h-18 items-center gap-2 px-4 sm:px-8">
        <a href="#top" className="me-auto rounded-xs font-serif text-2xl font-semibold outline-none focus-visible:ring-3 focus-visible:ring-ring">
          tiny-pdf<span className="text-ring">.</span>
        </a>

        <nav aria-label="Sections" className="me-auto flex items-center gap-1 text-base max-lg:hidden">
          <button type="button" popoverTarget="tools-menu" className={`${link} flex cursor-pointer items-center gap-1`}>
            Tools
            <ChevronDown aria-hidden="true" className="size-4" />
          </button>
          <div ref={tools} id="tools-menu" popover="auto" onClick={closeOnLink(tools)} className={`${popover} left-1/2 w-64 -translate-x-1/2`}>
            <ul className="flex flex-col gap-1">
              {TOOL_ENTRIES.map(({ id, name, icon }) => (
                <li key={id}>
                  <a href={`#tool-${id}`} className="flex items-center gap-3 rounded-icon p-1.5 outline-none hover:bg-accent focus-visible:bg-accent focus-visible:ring-3 focus-visible:ring-ring">
                    <IconChip icon={icon} className="size-8" />
                    {name}
                  </a>
                </li>
              ))}
            </ul>
          </div>
          {LINKS.map(({ href, label }) => (
            <a key={href} href={href} className={link}>
              {label}
            </a>
          ))}
        </nav>

        <a href="#faq" className={buttonClass({ variant: "secondary", className: "max-sm:hidden" })}>
          Questions
        </a>
        <Link href={APP_HOME} className={buttonClass()}>
          <FileText aria-hidden="true" className="max-[360px]:hidden" />
          Open app
        </Link>

        <button type="button" popoverTarget="sections-menu" aria-label="Menu" className={buttonClass({ variant: "secondary", size: "icon", className: "lg:hidden" })}>
          <Menu aria-hidden="true" />
        </button>
        <div ref={menu} id="sections-menu" popover="auto" onClick={closeOnLink(menu)} className={`${popover} right-3 left-auto w-56`}>
          <nav aria-label="Sections" className="flex flex-col gap-1 text-base">
            <a href="#tools" className={link}>
              Tools
            </a>
            {LINKS.map(({ href, label }) => (
              <a key={href} href={href} className={link}>
                {label}
              </a>
            ))}
          </nav>
        </div>
      </div>
    </header>
  );
}
