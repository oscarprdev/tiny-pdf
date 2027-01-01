import { ArrowLeftRight, KeyRound, Signature, UserRound } from "lucide-react";
import { IconChip } from "@/components/ui/icon-chip";
import { Section, SectionHeader } from "./primitives";

// Each one opens an answer of the FAQ: keep its text true to that answer.
const GUIDES = [
  { href: "#faq-account", icon: UserRound, kind: "Accounts", title: "Guest or signed in?", text: "What you can do without an account, and what asks you to sign in." },
  { href: "#faq-formats", icon: ArrowLeftRight, kind: "Converting", title: "Convert without surprises", text: "Which formats work, and what is guessed when text leaves a PDF." },
  { href: "#faq-signing", icon: Signature, kind: "Signing", title: "Drawn or digital signature?", text: "A picture on the page and a certificate signature are not the same thing." },
  { href: "#faq-password", icon: KeyRound, kind: "Protecting", title: "What a PDF password does", text: "What encryption keeps private, and what a program can ignore." },
];

export function Guides() {
  return (
    <Section id="guides" labelledBy="guides-heading">
      <SectionHeader id="guides-heading" title="Short guides." href="#faq" link="All questions" />
      <ul className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        {GUIDES.map(({ href, icon, kind, title, text }) => (
          <li key={href} className="relative flex flex-col gap-2 rounded-panel border bg-card p-6 transition-colors hover:bg-secondary">
            <IconChip icon={icon} className="mb-6 size-10" />
            <p className="text-muted-foreground">{kind}</p>
            <h3 className="text-xl font-medium">
              {/* The link covers the whole card. */}
              <a
                href={href}
                className="underline decoration-input underline-offset-6 outline-none after:absolute after:inset-0 after:rounded-panel hover:decoration-foreground focus-visible:after:ring-3 focus-visible:after:ring-ring"
              >
                {title}
              </a>
            </h3>
            <p className="text-muted-foreground">{text}</p>
          </li>
        ))}
      </ul>
    </Section>
  );
}
