// What the landing page says. Every claim here is about what the app and the
// server do today: check it against the code before changing it.

import { ArrowLeftRight, LayoutGrid, Lock, Merge, Shrink, Signature, type LucideIcon } from "lucide-react";

export interface ToolEntry {
  id: string; // of the row, as #tool-<id>
  name: string;
  icon: LucideIcon;
  text: string;
  facts: string[];
}

export const TOOL_ENTRIES: readonly ToolEntry[] = [
  {
    id: "convert",
    name: "Convert",
    icon: ArrowLeftRight,
    text: "Turn a PDF into Word, Excel, PowerPoint, HTML or pictures, and turn those files into a PDF.",
    facts: ["PDF to Word works without an account", "Every other conversion asks you to sign in", "Converted Word documents can be edited here"],
  },
  {
    id: "organize",
    name: "Organize and split",
    icon: LayoutGrid,
    text: "Move, turn, duplicate and delete pages, or cut a PDF into new ones.",
    facts: ["Drag pages or use the arrows", "Split every page, or ranges like 1-3, 5", "Up to 100 PDFs from one split"],
  },
  {
    id: "merge",
    name: "Merge",
    icon: Merge,
    text: "Put other PDFs after the one you have open, in the order you tick them.",
    facts: ["Add up to 20 PDFs at a time", "Form fields stay fillable", "The result is a new PDF"],
  },
  {
    id: "compress",
    name: "Compress",
    icon: Shrink,
    text: "Make a smaller copy and see its size before and after.",
    facts: ["Photos and scans may lose a little quality", "No new file if it can’t get smaller", "Signed and encrypted PDFs are left alone"],
  },
  {
    id: "protect",
    name: "Protect",
    icon: Lock,
    text: "Make a copy encrypted with AES-256, with a password to open it.",
    facts: ["Ask readers to block printing or changes", "Those restrictions can be ignored by a program", "A forgotten password can’t be recovered"],
  },
  {
    id: "sign",
    name: "Sign and watermark",
    icon: Signature,
    text: "Draw your signature on a page, sign with a certificate, or stamp text or a picture on every page.",
    facts: ["A drawn signature is a picture, not a digital one", "Certificate signing takes a .p12 or .pfx file", "Watermarks have nine places to sit"],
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
      "No. You can upload a PDF and use most tools as a guest. Converting to anything but Word, and turning other files into PDFs, asks you to sign in.",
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
      "From PDF: .docx, .xlsx, .pptx, .html, .jpg and .png. To PDF: .docx, .xlsx, .pptx, .html, .jpg and .png. Word and HTML guess paragraphs from where the text sits, Excel guesses the cells, and a scan without a text layer has no text to take.",
  },
  {
    id: "limits",
    question: "What are the size limits?",
    answer:
      "An upload can be up to 25 MB. As a guest, the files sent for one job can’t pass 64 MB together. Signed in, you can keep 500 MB by default, and whoever runs the server can change that.",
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
