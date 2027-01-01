import { Section, SectionHeader } from "./primitives";

// [what, as a guest, signed in]
const ROWS = [
  ["Tools", "All eight", "All eight"],
  ["Conversions", "PDF to Word", "All of them"],
  ["Adding JPG, PNG, Office and HTML files", "No", "Yes, each becomes a PDF"],
  ["Where files are kept", "In this browser", "On the server, for your account only"],
  ["Space", "What your browser allows", "500 MB by default"],
];

const cell = "px-1 py-4 text-start align-top sm:px-4";

export function Accounts() {
  return (
    <Section id="accounts" labelledBy="accounts-heading">
      <SectionHeader id="accounts-heading" title="Guest or signed in." />
      <table className="-mt-8 w-full table-fixed text-sm wrap-break-word sm:text-base">
        <thead className="font-serif text-base sm:text-xl">
          <tr className="border-b">
            <td className="w-2/5 sm:w-1/3" />
            <th scope="col" className={`${cell} font-medium`}>
              Guest
            </th>
            <th scope="col" className={`${cell} font-medium`}>
              Signed in
            </th>
          </tr>
        </thead>
        <tbody className="divide-y">
          {ROWS.map(([what, guest, user]) => (
            <tr key={what}>
              <th scope="row" className={`${cell} font-semibold`}>
                {what}
              </th>
              <td className={`${cell} text-muted-foreground`}>{guest}</td>
              <td className={`${cell} text-muted-foreground`}>{user}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </Section>
  );
}
