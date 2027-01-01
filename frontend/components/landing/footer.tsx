import { APP_HOME } from "@/lib/files";
import { TOOL_ENTRIES } from "./content";
import { PillLink, h2 } from "./primitives";

const COLUMNS = [
  { title: "Tools", links: TOOL_ENTRIES.map(({ id, name }) => ({ href: `#tool-${id}`, label: name })) },
  {
    title: "Explore",
    links: [
      { href: "#workflows", label: "Workflows" },
      { href: "#signing", label: "Signing" },
      { href: "#examples", label: "Example uses" },
      { href: "#accounts", label: "Guest or signed in" },
    ],
  },
  {
    title: "Your files",
    links: [
      { href: "#faq-storage", label: "Where they are kept" },
      { href: "#faq-guest-server", label: "What the server sees" },
      { href: "#faq-original", label: "Originals" },
      { href: "#faq-limits", label: "Size limits" },
    ],
  },
  {
    title: "App",
    links: [
      { href: APP_HOME, label: "Open tiny-pdf" },
      { href: "#faq", label: "FAQ" },
      { href: "#faq-availability", label: "Tool availability" },
    ],
  },
];

const footerLink =
  "w-fit rounded-xs underline decoration-input underline-offset-6 outline-none hover:decoration-foreground focus-visible:ring-3 focus-visible:ring-ring";

/** The closing call, the link columns and the last line. */
export function Footer() {
  return (
    <footer className="bg-sunken">
      {/* The rails of the sections go on to the end of the page. */}
      <div className="mx-3 border-x px-4 sm:mx-6 sm:px-8 lg:mx-8 lg:px-10">
        <section aria-labelledby="closing-heading" className="flex flex-wrap items-center justify-between gap-6 border-b py-14">
          <div className="flex flex-col gap-2">
            <h2 id="closing-heading" className={h2}>
              Open a PDF and start.
            </h2>
            <p className="text-muted-foreground">You don’t need an account to use the tools.</p>
          </div>
          <div className="flex flex-wrap gap-3">
            <PillLink href={APP_HOME}>Open tiny-pdf</PillLink>
            <a
              href="#faq"
              className="inline-flex h-12 items-center rounded-pill border border-input px-6 font-semibold outline-none transition-colors hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring"
            >
              Read the FAQ
            </a>
          </div>
        </section>
        <div className="grid border-b sm:grid-cols-2 lg:grid-cols-4">
          {COLUMNS.map(({ title, links }) => (
            <nav key={title} aria-label={title} className="flex flex-col gap-4 py-8 lg:border-s lg:px-6 lg:first:border-s-0 lg:first:ps-0">
              <h2 className="font-sans font-semibold">{title}</h2>
              <ul className="flex flex-col gap-3">
                {links.map(({ href, label }) => (
                  <li key={href}>
                    <a href={href} className={footerLink}>
                      {label}
                    </a>
                  </li>
                ))}
              </ul>
            </nav>
          ))}
        </div>
        <div className="flex flex-wrap items-center justify-between gap-3 py-6 text-muted-foreground">
          <p>tiny-pdf · A small PDF toolbox</p>
          <a href="#top" className={footerLink}>
            Back to top
          </a>
        </div>
      </div>
    </footer>
  );
}
