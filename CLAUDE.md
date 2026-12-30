# tiny-pdf

Tiny PDF platform: upload, list, open and download PDFs, with tools to convert (from and to Word, Excel, PowerPoint, HTML and pictures), compress, organize, split, merge, protect, sign, watermark and OCR them. Go stdlib backend and a Next.js frontend, built as a static export that the backend serves. Signed-in users' files are kept in Postgres (local disk without `DATABASE_URL`), a guest's in their browser; only an admin can also save a copy to a my-r2-bucket service.

## Rules

- **Never test the app yourself.** Don't run `make run`, `make start`, the backend binary, the Next.js dev server, headless browsers, curl against a running server, or any e2e test. The user tests the running app. You may run:
  - `make test` / `go test ./...` and `go vet ./...` in `backend/`
  - `npm run typecheck` and `npm run build` in `frontend/`
- **Few libraries.** The backend uses only the Go standard library, plus `github.com/lib/pq` for Postgres. The frontend depends only on Next.js, React, Tailwind, lucide-react (icons), `clsx` + `tailwind-merge` (the `cn` helper) and TypeScript. The server also runs LibreOffice, Tesseract, Poppler, qpdf and the NSS tools (see the `Dockerfile`), only through `backend/internal/native`. Don't add dependencies without asking.
- **No browser dialogs** (`confirm`, `alert`, `prompt`): build an in-page dialog when one is needed.
- **Static export.** `next.config.ts` sets `output: "export"` for `next build` (the site lands in `frontend/out/`, which Docker copies to `/app/dist`). That rules out server features: no Server Actions, route handlers that read the request, rewrites or dynamic routes without `generateStaticParams`. Pages that need a value from the address use `?id=` and `useSearchParams` inside `<Suspense>`. Everything that touches the session is client-rendered, because the token lives in `localStorage`.
- **Layout:** three columns, left sidebar (Overview and the tools), main view, right panel (details of the chosen tool; closed on the overview). The tools are disabled until a PDF is open.
- **Dark mode only** and a minimal UI, in the tiny-bucket look (skill `tiny-bucket-ui`) with the craft rules of `pro-ui`. Tailwind v4 with the tokens at the top of `frontend/app/globals.css`: use the semantic utilities (`bg-muted`, `text-muted-foreground`), no raw colors, nothing new but `--paper`. Spacing and fills separate things, never borders. `gap-*`, logical utilities (`ms-`, `pe-`, `text-start`). Icons are `lucide-react`. One primary button per view; ghost for Cancel; icon buttons get an `aria-label`. Copy: sentence case, curly quotes “ ” around names, no em dashes, `·` between metadata. Dates look like `19 Dec 2026` (`formatDate`).
- **Swappable implementations use the Strategy pattern:** an interface, one type per provider, and constructor injection. See `backend/internal/storage`.
- **Commits:** one commit per work unit, then push to `origin main`. Every message ends with a blank line and `Co-Authored-By: Raycast Agent <agent@raycast.com>`.
- **Sign-in** goes through Auth Manager: the `auth.Verifier` strategy (`backend/internal/auth`: `Manager` or `Open`) is injected into `api.New`, and the UI keeps the token in `localStorage` (`frontend/lib/auth.ts`). Keep `/api/health` public.
- **Bump `api.Version`** (`backend/internal/api/api.go`) together with `BACKEND_VERSION` (`frontend/lib/api.ts`) whenever the API changes, so the UI can spot a stale backend.

## Skills to read before implementing

Load these before writing any code:

- `implement-task`: keep to the scope you were asked for.
- `work-unit-commits`: split commits into work units.
- `pro-frontend`: frontend work (Next.js App Router, React 19). Read `frontend/node_modules/next/dist/docs/` before writing framework code.
- `pro-ui`: any UI change (layout, color, type, states, copy).
- `tiny-bucket-ui`: any visible change (look, patterns, wording). Take its rules; the components here are hand-written, not shadcn.
- `go-testing`: any backend change. Add or update tests in the same commit.

## Structure

```
Makefile                 run | stop | test | build | start | sample | clean
.env.example             example settings; README.md lists every variable the server reads
backend/                 Go module "tinypdf", go 1.27, stdlib + lib/pq
  main.go                env loader, storage and sandbox selection, HTTP server on :8080
  cmd/sample/            generates sample PDFs
  internal/storage/      Storage interface; Postgres, Local, Memory (guest requests), PerOwner (a namespace per user) and Limited (quota per user)
  internal/auth/         auth.Verifier: Manager (Auth Manager) or Open (no sign-in)
  internal/native/       runs the programs of the tools: Runner (Sandbox or Off) and one Tool type per program
    sandbox.go guard.go exec.go      the chain of processes of a run, its folder and its limits
    confine_*.go seccomp_linux*.go   what keeps a program in, per system
    nativetest/                      a sandbox for tests: skips without the program, fails with TINYPDF_REQUIRE_TOOLS
  internal/pdf/          PDF engine
    object.go parse.go doc.go   objects, parser (xref streams, object streams), document
    form.go                     AcroForm read/fill with appearance streams
    content.go font.go          content stream ops, font decoding (ToUnicode, encodings)
    render.go image.go          page to SVG (<text data-r=opIndex>, <rect class="ff" data-f=field> over fillable widgets), images
    edit.go                     text edits wrapped in /TinyEdit BDC…EMC markers
    rewrite.go                  full rewrite to compact incremental updates
    merge.go parts.go           append another PDF; list, split, move, remove the PDFs of a document
    cut.go                      move a piece of a page: white patch + clipped copy of the page content
    signatures.go               the signature fields and whether their byte ranges can be trusted
    compress.go                 what of a PDF can be made smaller around qpdf: images re-encoded at a kept quality
    organize.go                 a new PDF of chosen pages, reordered, repeated or turned
    watermark.go watermark_again.go   a mark on every page, and marking a marked PDF again
    textlayer.go                pages without text, and invisible OCR text laid over them
    hidden.go                   the document without its invisible text, for readers that paint it
    limits.go                   what the parser allows one file
    stamp.go                    draw a picture on a page as an incremental update (drawn signatures)
    extract_pages.go            take pages out as a new, standalone PDF (the Split tool)
    table.go                    the text of each page as rows of cells, guessed from positions (PDF to Excel)
    picture.go                  a one-page PDF from a JPG or a PNG
    extract.go                  text and images as a flowing document: lines, paragraphs and headings are guessed from positions
  internal/save/         save.Target: where Save puts a real copy of a file under its name (Bucket: my-r2-bucket root, Off)
  internal/document/     the editable text of a converted PDF (blocks of styled runs), the Exporter interface, docx.go (Word files), html.go and xlsx.go
  internal/api/          REST under /api/pdfs (fields, pages, text, cut, merge, combine, parts, images, history, convert, split, save) /api/docs (the converted documents: docs.go) and /api/files (converted files that are only downloaded: files.go)
    api.go               the server, its routes, Version
    tools.go             the tool registry: Tool, registerTool, and what every tool shares
    limits.go            every limit of the API
    pace.go              deadlines that move with a transfer: stalled senders and readers are cut
    clients.go           the caller's address, and the limits counted by it (slots)
    pdfwork.go           signed-in PDF work in a child process that reaches the user's files through the server
    sign_draw.go         sign-draw: a drawn signature put on a page of a copy
    sign.go              sign: a digital signature with a .p12, checked before it is kept
    sign_check.go        sign-check: pdfsig on the file, and how far what it prints is believed
    signed.go            a signed PDF is only changed, or made something from, with ?signed=break
    access.go            the admin role (the only one that may save to the bucket), GET /api/me
    guest.go             POST /api/guest: a file request run on the files sent with it, nothing kept
    guestrun.go          the processes guest requests are worked on in
    files.go             /api/files: files in other formats
    turns.go             one change at a time for each user
    split.go             split: new PDFs from page ranges or every page (the PDF is only read)
    combine.go           combine: a new PDF made of one PDF followed by others (the PDFs are only read)
    compress.go          tool: a smaller copy, made with qpdf
    organize.go          tool: a copy with its pages rearranged
    watermark.go         tool: a marked copy
    ocr.go               tool: a copy of a scan with selectable text (pdftoppm and Tesseract)
    protect.go           tool: an encrypted copy of a PDF, made by qpdf (passwords only in its secret file)
    convert.go           tools: a PDF to HTML, Excel, PowerPoint and pictures (Word is in docs.go)
    topdf.go             tools: a sent Office, HTML or picture file to a PDF; cleanhtml.go rewrites a page before LibreOffice reads it
    manage.go            rename (PATCH: the name is part of the id, so the file moves) and delete of documents
    history.go           versions stored as history/<id>/<unixms>-<kind>.pdf
frontend/                Next.js 16 (App Router) + Tailwind v4, static export; `next dev` proxies /api to :8080
  app/                   layout, providers (gate + shell), page.tsx (overview), pdf/page.tsx (a PDF, ?id=), doc/page.tsx (a converted document, ?id=)
  components/auth/       sign-in gate (health + session), login form, session context
  components/shell/      app-shell (three columns), sidebar, right-panel, tab-bar, workspace (chosen tool)
  components/overview/   upload-zone, library (search + sort + grid), file-card (⋯ menu), file-dialogs (edit name, save to bucket, delete)
  components/pdf/        pdf-view (pages as SVG, download)
  components/doc/        doc-view (loads a document), doc-editor (header, toolbar, sheet), doc-sheet (the contenteditable), doc-toolbar, use-autosave
  components/tools/      a folder per tool: tool.ts (its entry in the sidebar) and its panel; registry.ts lists them, tool-gate.tsx and use-tool-access.ts say why one can't be used
  components/ui/         button, input, skeleton, spinner, empty/error state, rail-tip, menu (popover API), dialog (<dialog> showModal)
  components/files-provider.tsx   the list request, read with use() under <Suspense>
  components/download-button.tsx  Download, for any file, with its error (use-download.ts)
  components/file-error.tsx       the error boundary body of a file's view (gone: close its tab; failed: try again)
  lib/                   api.ts (FileStore, the server one), guest.ts + guest-db.ts (the guest one, in IndexedDB), auth.ts, tabs.ts (open tabs, localStorage store), tools.ts (the Tool type and who may use one), files.ts (kinds, hrefs), signed.ts (asks before a signature is broken; components/signed-dialog), doc-dom.ts (document <-> DOM), format.ts
```

## Adding a tool

1. **Backend:** one file in `backend/internal/api` with `var _ = registerTool(Tool{ID: ..., Run: ...})`. The zero `Access` is signed-in only; `Access: Guests` opens it to guests. `Needs` names its programs, `Limits` its time, pages, files and size. `Run` gets the bytes of the file and returns new files and `Info`; it never touches storage. Put new limits in `limits.go`, and return `Refuse(...)` for what the person can fix. It is then served at `POST /api/pdfs/{id}/tools/{ID}` (`convert/...` and `Upload` tools have their own addresses, see `tools.go`), and listed in `GET /api/health`.
2. **A new program:** one type implementing `native.Tool` in `backend/internal/native`, its package in the `Dockerfile`, and a test with `nativetest.Sandbox`. Run programs only through `in.Runner`; never put a password or typed text in `Args` unchecked (`Secrets` is for secrets).
3. **Frontend:** `frontend/components/tools/<id>/tool.ts` exports the `Tool` (`backend` is the backend ID) next to its panel. A new ID also goes in `ToolId` (`lib/tools.ts`) and `registry.ts`. The panel calls `store.runTool` from `useSession()`, so it works for guests too, and shows `ToolGate` when access isn't `ok`.
4. **Version:** bump `api.Version` and `BACKEND_VERSION`. Document the tool in `README.md`.

## Local quirks

- `backend/go.mod` asks for Go 1.27.5. An older installed Go (1.21+) downloads that toolchain on first use (`GOTOOLCHAIN=auto`).
- Inside the sandbox, set `GOCACHE="$TMPDIR/go-build"`.
- Tests that need a program skip when it isn't installed. The CI job `image` runs them with `TINYPDF_REQUIRE_TOOLS=1` in the image (`Dockerfile`, target `test`).
