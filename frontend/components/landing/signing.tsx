import { FileKey, ShieldCheck, Signature } from "lucide-react";
import { IconChip } from "@/components/ui/icon-chip";
import { APP_HOME } from "@/lib/files";
import { PillLink, PinkFrame, Section, Shot, h2, lead } from "./primitives";
import panel from "./shots/panel-sign.webp";

// The three modes of the Sign panel.
const MODES = [
  { icon: Signature, title: "Draw", text: "Your signature as a picture on a page of a copy. It doesn’t prove who drew it." },
  { icon: FileKey, title: "Certificate", text: "A digital signature on a copy, made with your own .p12 or .pfx file. The file and its password aren’t kept." },
  { icon: ShieldCheck, title: "Check", text: "Says whether the signed content changed. It doesn’t verify who signed." },
];

export function Signing() {
  return (
    <Section id="signing" labelledBy="signing-heading" className="grid gap-10 lg:grid-cols-2 lg:gap-14">
      <div className="flex flex-col items-start justify-center gap-6">
        <h2 id="signing-heading" className={h2}>
          Sign it your way.
        </h2>
        <p className={lead}>
          Some forms only ask for a drawn signature. When you need a digital one, bring your certificate. Neither needs an account.
        </p>
        <ul className="divide-y">
          {MODES.map(({ icon, title, text }) => (
            <li key={title} className="flex items-center gap-4 py-4">
              <IconChip icon={icon} className="size-8" />
              <div>
                <h3 className="text-xl font-medium">{title}</h3>
                <p className="text-muted-foreground">{text}</p>
              </div>
            </li>
          ))}
        </ul>
        <PillLink href={APP_HOME} variant="outlined">
          Open tiny-pdf
        </PillLink>
      </div>
      {/* The panel runs off the bottom of the frame at every width. */}
      <PinkFrame className="relative min-h-160 sm:min-h-176">
        <div className="absolute inset-x-6 top-8 bottom-0 sm:inset-x-10">
          <div className="mx-auto h-full max-w-60 overflow-hidden sm:max-w-64 rounded-t-panel ring-8 ring-cream-foreground/30">
            <Shot shot={panel} alt="The Sign panel with a drawn signature placed on the tenant’s line of a rental agreement" className="outline-0" />
          </div>
        </div>
      </PinkFrame>
    </Section>
  );
}
