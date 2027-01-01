import { Faq } from "./faq";
import { Section, h2, lead } from "./primitives";

export function Questions() {
  return (
    <Section id="faq" labelledBy="faq-heading" className="grid gap-10 lg:grid-cols-[1fr_2fr] lg:gap-14">
      {/* Stays beside the answers while they are read. */}
      <div className="flex flex-col gap-6 lg:sticky lg:top-28 lg:self-start">
        <h2 id="faq-heading" className={h2}>
          Frequently asked questions.
        </h2>
        <p className={lead}>What is worth knowing about your files before you open one.</p>
      </div>
      <Faq />
    </Section>
  );
}
