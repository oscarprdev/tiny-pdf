import { APP_HOME } from "@/lib/files";
import { Faq } from "./faq";
import { PillLink, Section, h2, lead } from "./primitives";

export function Questions() {
  return (
    <Section id="faq" labelledBy="faq-heading" className="grid gap-10 lg:grid-cols-[1fr_2fr] lg:gap-14">
      <div className="flex flex-col items-start gap-6">
        <h2 id="faq-heading" className={h2}>
          Frequently asked questions.
        </h2>
        <p className={lead}>What is worth knowing about your files before you open one.</p>
        <PillLink href={APP_HOME} variant="outlined">
          Open tiny-pdf
        </PillLink>
      </div>
      <Faq />
    </Section>
  );
}
