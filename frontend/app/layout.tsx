import type { Metadata, Viewport } from "next";
import "./globals.css";
import { Providers } from "./providers";

export const metadata: Metadata = {
  title: { default: "tiny-pdf", template: "%s · tiny-pdf" },
  description: "Upload, view and manage your PDFs.",
};

export const viewport: Viewport = {
  colorScheme: "dark",
  themeColor: "#131312", // the --background token, as the browser chrome needs a plain color
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" className="dark">
      <body>
        <Providers>{children}</Providers>
      </body>
    </html>
  );
}
