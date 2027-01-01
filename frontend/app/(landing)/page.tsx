import type { Metadata } from "next";
import { Accounts } from "@/components/landing/accounts";
import { Examples } from "@/components/landing/examples";
import { Footer } from "@/components/landing/footer";
import { Header } from "@/components/landing/header";
import { Hero } from "@/components/landing/hero";
import { Originals } from "@/components/landing/originals";
import { Questions } from "@/components/landing/questions";
import { Signing } from "@/components/landing/signing";
import { Stats } from "@/components/landing/stats";
import { Tools } from "@/components/landing/tools";
import { Workflows } from "@/components/landing/workflows";

export const metadata: Metadata = {
  title: { absolute: "tiny-pdf · Convert, merge and sign PDFs" },
  description: "Read, convert, organize, split, merge, compress, protect, sign and watermark PDFs. No account needed to start.",
};

export default function Page() {
  return (
    <div id="top" className="landing">
      <a
        href="#main"
        className="sr-only z-50 rounded-pill bg-primary px-4 py-2 text-primary-foreground focus:not-sr-only focus:fixed focus:start-4 focus:top-4"
      >
        Skip to content
      </a>
      <Header />
      <main id="main">
        <Hero />
        <Stats />
        <Originals />
        <Workflows />
        <Tools />
        <Signing />
        <Examples />
        <Questions />
        <Accounts />
      </main>
      <Footer />
    </div>
  );
}
