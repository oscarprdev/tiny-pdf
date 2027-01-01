import { Section, h2, lead } from "./primitives";
import { ToolExplorer } from "./tool-explorer";

export function Tools() {
  return (
    <Section id="tools" tone="sunken" labelledBy="tools-title" className="flex flex-col gap-10">
      <div className="flex max-w-3xl flex-col gap-4 border-b pb-8">
        <h2 id="tools-title" className={h2}>
          The tools, next to your file.
        </h2>
        <p className={lead}>
          In the app they sit in the left sidebar and work on the PDF you have open. Pick one and its options show on the right.
        </p>
      </div>
      <ToolExplorer />
    </Section>
  );
}
