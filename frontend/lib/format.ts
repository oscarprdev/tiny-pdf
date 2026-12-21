const date = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", year: "numeric" });

/** 19 Dec 2026 */
export const formatDate = (iso: string) => date.format(new Date(iso));

/** 1.2 MB, with a no-break space so the unit stays with the number. */
export function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1_048_576) return `${Math.round(bytes / 1024)} KB`;
  return `${(bytes / 1_048_576).toFixed(1)} MB`;
}

/** Stored ids start with a timestamp: "1766300000000-form.pdf" is shown as "form.pdf". */
export const displayName = (id: string) => id.replace(/^\d+-/, "");
