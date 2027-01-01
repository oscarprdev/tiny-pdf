// The bordered rounded rows of the panels.

const row = "flex min-w-0 items-center gap-3 rounded-tile border bg-card p-2.5 transition-colors";

/** A <label> around an sr-only radio or checkbox. */
export const choiceRow = `group ${row} cursor-pointer hover:bg-accent has-checked:border-brand has-checked:bg-accent has-focus-visible:ring-3 has-focus-visible:ring-ring`;

/** A link or a button that leads to a file. */
export const linkRow = `${row} outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring`;

/** A row that only shows something. */
export const staticRow = row;
