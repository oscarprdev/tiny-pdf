import { ArrowLeftRight, KeyRound, Signature, UserRound } from "lucide-react";
import { IconChip } from "@/components/ui/icon-chip";
import { Section, SectionHeader } from "./primitives";

const GUIDES = [
  { href: "#faq-account", icon: UserRound, kind: "Accounts", title: "Guest or signed in?", text: "What you can do without an account, and what changes when you sign in.", art: "bg-cream" },
  { href: "#faq-formats", icon: ArrowLeftRight, kind: "Converting", title: "Convert without surprises", text: "Which formats work, and what is guessed when text leaves a PDF.", art: "bg-blush" },
  { href: "#faq-signing", icon: Signature, kind: "Signing", title: "Drawn or digital signature?", text: "A picture on the page and a certificate signature are not the same thing.", art: "bg-blush-deep" },
  { href: "#faq-password", icon: KeyRound, kind: "Protecting", title: "What a PDF password does", text: "What encryption keeps private, and what a program can ignore.", art: "bg-secondary" },
];

export function Guides() {
  return (
    <Section id="guides" labelledBy="guides-heading">
      <SectionHeader id="guides-heading" title="Short guides." href="#faq" link="All questions" />
      <ul className="grid gap-8 sm:grid-cols-2 lg:grid-cols-4">
        {GUIDES.map(({ href, icon, kind, title, text, art }) => (
          <li key={href} className="flex flex-col gap-2">
            <div aria-hidden="true" className={`mb-3 grid aspect-square max-h-72 w-full place-items-center rounded-panel border ${art}`}>
              <IconChip icon={icon} className="size-20 rounded-tile shadow-2xl ring-1 ring-cream-foreground/10 [&_svg]:size-9" />
            </div>
            <p className="text-muted-foreground">{kind}</p>
            <h3 className="text-xl font-medium">
              <a href={href} className="rounded-xs underline decoration-input underline-offset-6 outline-none hover:decoration-foreground focus-visible:ring-3 focus-visible:ring-ring">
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
