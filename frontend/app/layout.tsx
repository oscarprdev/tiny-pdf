import type { Metadata, Viewport } from "next";
import { Source_Sans_3, Source_Serif_4 } from "next/font/google";
import "./globals.css";
import { Providers } from "./providers";

// Downloaded at build time and served by the app itself.
const sans = Source_Sans_3({ subsets: ["latin", "latin-ext"], variable: "--font-source-sans" });
const serif = Source_Serif_4({ subsets: ["latin", "latin-ext"], variable: "--font-source-serif" });

export const metadata: Metadata = {
  title: { default: "tiny-pdf", template: "%s · tiny-pdf" },
  description: "Upload, view and manage your PDFs.",
};

export const viewport: Viewport = {
  colorScheme: "dark",
  themeColor: "#151412", // the --background token, as the browser chrome needs a plain color
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" className={`dark ${sans.variable} ${serif.variable}`}>
      <body>
        <Providers>{children}</Providers>
      </body>
    </html>
  );
}
