// What the landing page says. Every claim here is about what the app and the
// server do today: check it against the code before changing it.

import { ArrowLeftRight, LayoutGrid, Lock, Merge, Shrink, Signature, Split, Stamp, type LucideIcon } from "lucide-react";
import type { StaticImageData } from "next/image";
import compressShot from "./shots/panel-compress.webp";
import convertShot from "./shots/panel-convert.webp";
import mergeShot from "./shots/panel-merge.webp";
import organizeShot from "./shots/panel-organize.webp";
import protectShot from "./shots/panel-protect.webp";
import signShot from "./shots/panel-sign.webp";
import splitShot from "./shots/panel-split.webp";
import watermarkShot from "./shots/panel-watermark.webp";

export interface ToolEntry {
  id: string; // of the row, as #tool-<id>
  name: string; // as the app's sidebar says it
  icon: LucideIcon;
  text: string;
  facts: string[];
  shot: StaticImageData; // its panel in the app
  alt: string;
}

// In the order of the app's sidebar.
export const TOOL_ENTRIES: readonly ToolEntry[] = [
  {
    id: "convert",
    name: "Convert",
    icon: ArrowLeftRight,
    text: "Turn a PDF into Word, Excel, PowerPoint, HTML or pictures, and turn those files into a PDF.",
    facts: ["PDF to Word works without an account", "Every other conversion asks you to sign in", "Converted Word documents can be edited here"],
    shot: convertShot,
    alt: "The Convert panel for a guest: Word document can be picked, the other formats ask to sign in",
  },
  {
    id: "compress",
    name: "Compress",
    icon: Shrink,
    text: "Make a smaller copy and see its size before and after.",
    facts: ["Photos and scans may lose a little quality", "No new file if it can’t get smaller", "Signed and encrypted PDFs are left alone"],
    shot: compressShot,
    alt: "The Compress panel with its one button",
  },
  {
    id: "organize",
    name: "Organize",
    icon: LayoutGrid,
    text: "Move, turn, duplicate and delete pages.",
    facts: ["Drag pages or use the arrows", "The result is a new PDF", "The PDF you started from stays as it is"],
    shot: organizeShot,
    alt: "The Organize panel listing four pages, each with buttons to move, turn, duplicate and delete it",
  },
  {
    id: "split",
    name: "Split",
    icon: Split,
    text: "Cut a PDF into new ones, one for each page or by page ranges.",
    facts: ["Split every page, or ranges like 1-3, 5", "Up to 100 PDFs from one split", "The PDF you split stays as it is"],
    shot: splitShot,
    alt: "The Split panel set to page ranges",
  },
  {
    id: "merge",
    name: "Merge",
    icon: Merge,
    text: "Put other PDFs after the one you have open, in the order you tick them.",
    facts: ["Add up to 20 PDFs at a time", "Form fields stay fillable in your PDF reader", "The result is a new PDF"],
    shot: mergeShot,
    alt: "The Merge panel with one PDF ticked to add",
  },
  {
    id: "protect",
    name: "Protect",
    icon: Lock,
    text: "Make a copy encrypted with AES-256, with a password to open it if you set one.",
    facts: ["Ask readers to block printing or changes", "Those restrictions can be ignored by a program", "A forgotten password can’t be recovered"],
    shot: protectShot,
    alt: "The Protect panel with a password field and two restrictions",
  },
  {
    id: "sign",
    name: "Sign",
    icon: Signature,
    text: "Draw your signature on a page, sign with a certificate, or check a signed PDF.",
    facts: ["A drawn signature is a picture, not a digital one", "Certificate signing takes a .p12 or .pfx file", "The check doesn’t verify who signed"],
    shot: signShot,
    alt: "The Sign panel with a drawn signature",
  },
  {
    id: "watermark",
    name: "Watermark",
    icon: Stamp,
    text: "Stamp text or a picture on every page of a copy.",
    facts: ["A line of text or a picture", "Nine places to sit", "Set its size, opacity and rotation"],
    shot: watermarkShot,
    alt: "The Watermark panel with the text Draft and its position",
  },
];

export interface Question {
  id: string; // as #faq-<id>
  question: string;
  answer: string;
}

export const QUESTIONS: readonly Question[] = [
  {
    id: "account",
    question: "Do I need an account?",
    answer:
      "No. All eight tools work as a guest. Of the conversions, only PDF to Word does: the others, including turning other files into PDFs, ask you to sign in.",
  },
  {
    id: "storage",
    question: "Where are my files kept?",
    answer:
      "As a guest, in this browser. Clearing the site’s data deletes them, and anyone who uses the same browser profile can see them. Signed in, they are kept on the server in a space only your account reaches. Guest files don’t move into an account when you sign in.",
  },
  {
    id: "guest-server",
    question: "Does a guest’s file ever leave the browser?",
    answer:
      "Yes, when it has to be worked on. The page sends the file with the request, the server does the work and answers with the result, and it keeps nothing.",
  },
  {
    id: "original",
    question: "Will a tool change my original PDF?",
    answer: "No. What a tool makes is a new file, so the PDF you started from stays as it is.",
  },
  {
    id: "formats",
    question: "Which formats can I convert?",
    answer:
      "From PDF: .docx, .xlsx, .pptx, .html, .jpg and .png. To PDF: .docx, .xlsx, .pptx, .html, .jpg and .png. Word and HTML guess paragraphs from where the text sits, Excel guesses the cells, and a scan without a text layer has no text to take. Several pictures come as a .zip, and pictures and slides stop at 100 pages.",
  },
  {
    id: "limits",
    question: "What are the size limits?",
    answer:
      "A file you add can be up to 25 MB. As a guest, the files sent for one job can’t pass 64 MB together. Signed in, you get 500 MB of storage by default, and whoever runs the server can change that. A copy kept of each PDF counts too, so a PDF takes about twice its size.",
  },
  {
    id: "signing",
    question: "Is a drawn signature a digital signature?",
    answer:
      "No. It is a picture on the page and proves nothing about who drew it. For a digital signature, sign with your own certificate. The signature check says whether the signed content changed, but it doesn’t verify who signed.",
  },
  {
    id: "password",
    question: "How safe is a password on a PDF?",
    answer:
      "The copy is encrypted with AES-256, so the password to open keeps its content private. Blocking printing or changes is only a request to PDF readers. Passwords are not stored, so a forgotten one can’t be recovered.",
  },
  {
    id: "availability",
    question: "Why is a tool not available?",
    answer:
      "Some tools rely on programs installed on the server, such as LibreOffice, Poppler or qpdf. When one is missing, the app says the tool isn’t available.",
  },
];
