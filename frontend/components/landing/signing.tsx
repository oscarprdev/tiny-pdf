import { Check, FileKey, FileUp, ShieldCheck, Signature } from "lucide-react";
import Link from "next/link";
import { buttonClass } from "@/components/ui/button";
import { IconChip } from "@/components/ui/icon-chip";
import { APP_HOME } from "@/lib/files";
import { PinkFrame, Section, h2, lead } from "./primitives";

const CHECKS = [
  "Draw a signature with a mouse, finger or pen",
  "Sign digitally with your own .p12 or .pfx certificate",
  "Check whether a signed PDF was changed",
  "Certificates and passwords are used once and never kept",
];

const WAYS = [
  { icon: Signature, title: "Draw", text: "A picture of your signature on a page" },
  { icon: FileKey, title: "Certificate", text: "A digital signature added to a copy" },
  { icon: ShieldCheck, title: "Check", text: "What the signatures say, not who to trust" },
];

export function Signing() {
  return (
    <Section id="signing" labelledBy="signing-heading" className="grid gap-10 lg:grid-cols-2 lg:gap-14">
      <div className="flex flex-col justify-center gap-6">
        <h2 id="signing-heading" className={h2}>
          Sign it your way.
        </h2>
        <p className={lead}>
          A drawn signature is enough for many forms. When you need a digital one, bring your certificate. Both are open to guests when the
          server supports them.
        </p>
        <ul className="max-w-md divide-y">
          {CHECKS.map((text) => (
            <li key={text} className="flex items-center gap-4 py-3">
              <IconChip icon={Check} className="size-8" />
              {text}
            </li>
          ))}
        </ul>
        <div className="flex max-w-md flex-wrap items-center gap-2 rounded-panel border border-input bg-muted p-1.5 sm:rounded-pill">
          <p className="flex min-w-0 flex-1 items-center gap-2 px-3 py-2 text-muted-foreground">
            <FileUp aria-hidden="true" className="size-4 shrink-0" />
            Start with a PDF you have
          </p>
          <Link href={APP_HOME} className={buttonClass({ className: "max-sm:w-full" })}>
            Open tiny-pdf
          </Link>
        </div>
      </div>
      <PinkFrame className="px-6 pt-10 sm:px-10">
        <div aria-hidden="true" className="flex flex-col gap-3 rounded-t-panel bg-muted p-5 pb-10 text-foreground ring-8 ring-cream-foreground/30">
          <span className="font-serif text-2xl">Sign</span>
          {WAYS.map(({ icon, title, text }) => (
            <span key={title} className="flex items-center gap-3 rounded-tile border bg-card p-3">
              <IconChip icon={icon} />
              <span className="flex min-w-0 flex-col">
                <span className="font-semibold">{title}</span>
                <span className="text-xs text-muted-foreground">{text}</span>
              </span>
            </span>
          ))}
        </div>
      </PinkFrame>
    </Section>
  );
}
