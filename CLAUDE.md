# tiny-pdf

Tiny app to upload, list, fill, edit and download PDFs. Go stdlib backend and a Qwik CSR frontend. PDFs are stored through a my-r2-bucket service, in Cloudflare R2 directly, or on local disk when neither is configured.

## Rules

- **Never test the app yourself.** Don't run `make run`, `make start`, the backend binary, the Vite dev server, headless browsers, curl against a running server, or any e2e test. The user tests the running app. You may run:
  - `make test` / `go test ./...` and `go vet ./...` in `backend/`
  - `npx tsc --noEmit` and `npx vite build` in `frontend/`
- **No external libraries.** The backend uses only the Go standard library. The frontend depends only on Qwik, Vite and TypeScript. Don't add dependencies.
- **No browser dialogs** (`confirm`, `alert`, `prompt`): use `ConfirmDialog` (`frontend/src/components/confirm-dialog.tsx`, state in `app.tsx`).
- **Keep `keepQwikloader` in `frontend/vite.config.ts`.** Without it the production build drops the Qwik event loader and no handler (click, submit, change) runs. Only `vite build` shows it: check that `dist/assets/index-*.js` imports `qwikloader-*.js`.
- **Dark mode only** and a minimal UI, in the tiny-bucket look (skill `tiny-bucket-ui`). It is built with Tailwind and shadcn there; here it is plain CSS in `frontend/src/global.css`, with the same dark tokens, radii and wording. Spacing and fills separate things, never borders. Colors come from the tokens at the top of that file (no hex, nothing new but `--paper`). One primary button per view; ghost for Cancel; icon buttons get a tooltip or `aria-label`. Copy: sentence case, curly quotes “ ” around names, no em dashes, `·` between metadata, no “…” on loading text. Dates look like `19 Dec 2026` (`formatDate`)
- **Swappable implementations use the Strategy pattern:** an interface, one type per provider, and constructor injection. See `backend/internal/storage`.
- **Commits:** one commit per work unit, then push to `origin main`. Every message ends with a blank line and `Co-Authored-By: Raycast Agent <agent@raycast.com>`.
- **Sign-in** goes through Auth Manager: the `auth.Verifier` strategy (`backend/internal/auth`: `Manager` or `Open`) is injected into `api.New`, and the UI keeps the token in `localStorage` (`frontend/src/auth.ts`). Keep `/api/health` public.
- **Bump `api.Version`** (`backend/internal/api/api.go`) together with `BACKEND_VERSION` (`frontend/src/api.ts`) whenever the API changes, so the UI can spot a stale backend.

## Skills to read before implementing

Load these before writing any code:

- `implement-task`: keep to the scope you were asked for.
- `work-unit-commits`: split commits into work units.
- `qwik`: frontend work. The project uses Qwik v1 (`@builder.io/qwik` 1.20) in CSR mode, not Qwik City.
- `frontend-craft`: any UI change.
- `tiny-bucket-ui`: any visible change (look, patterns, wording). Take its rules, not its Tailwind/shadcn code.
- `go-testing`: any backend change. Add or update tests in the same commit.

## Structure

```
Makefile                 run | stop | test | build | start | sample | clean
.env.example             BUCKET_* or R2_* vars (empty means local storage in backend/data)
backend/                 Go module "tinypdf", go 1.21, stdlib only
  main.go                env loader, storage selection, HTTP server on :8080
  cmd/sample/            generates sample PDFs
  internal/storage/      Storage interface; Bucket (my-r2-bucket service), R2 (S3 API + hand-written SigV4) and Local
  internal/pdf/          PDF engine
    object.go parse.go doc.go   objects, parser (xref streams, object streams), document
    form.go                     AcroForm read/fill with appearance streams
    content.go font.go          content stream ops, font decoding (ToUnicode, encodings)
    render.go image.go          page to SVG (<text data-r=opIndex>, <rect class="ff" data-f=field> over fillable widgets), images
    edit.go                     text edits wrapped in /TinyEdit BDC…EMC markers
    rewrite.go                  full rewrite to compact incremental updates
    merge.go parts.go           append another PDF; list, split, move, remove the PDFs of a document
    cut.go                      move a piece of a page: white patch + clipped copy of the page content
  internal/api/          REST under /api/pdfs (fields, pages, text, cut, merge, parts, images, history)
    history.go           versions stored as history/<id>/<unixms>-<kind>.pdf
frontend/                Qwik CSR + Vite, proxies /api to :8080
  src/api.ts             API client and types
  src/app.tsx            app state, side panel (History)
  src/autosave.ts        debounced saves
  src/inline.ts          click-to-edit: the editor opened on a line of text or a form field (lives in <body>, outside Qwik)
  src/cut.ts             cut a piece out of a page and drag it (overlays live in <body>)
  src/components/        sidebar (drag to merge), viewer (part bars), add-menu, confirm-dialog, icons, history
```

## Local quirks (macOS, Go 1.21)

- Build and test with `-ldflags=-linkmode=external`, otherwise binaries fail with "missing LC_UUID".
- Sign binaries built with `go build -o` using `codesign -f -s -`. The Makefile already does this.
- Inside the sandbox, set `GOCACHE="$TMPDIR/go-build"`.
