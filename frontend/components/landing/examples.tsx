import { APP_HOME } from "@/lib/files";
import { Section, SectionHeader } from "./primitives";
import { UseCases } from "./use-cases";

export function Examples() {
  return (
    <Section id="examples" tone="raised" labelledBy="examples-heading">
      <SectionHeader
        id="examples-heading"
        title="Ways to use it."
        note="Example use cases, not customer quotes."
        href={APP_HOME}
        link="Try one yourself"
      />
      <UseCases />
    </Section>
  );
}
