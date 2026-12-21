# tiny-pdf

A tiny PDF platform. Upload PDFs, find them in a grid, open one to read it and download it, convert it to a Word document, split it into new PDFs, and merge PDFs into a new one.

- `frontend/`: Next.js (App Router, React 19) with Tailwind and lucide icons, built as a static export. Dark mode only.
- `backend/`: Go standard library only. Stores PDFs in a Cloudflare R2 bucket, or in `backend/data/` when R2 is not configured.

## Quick start

Requirements: Go 1.21+, Node 20.9+.

```sh
make run      # backend on :8080, frontend on http://localhost:5173
make stop     # stops a tiny-pdf left running in another terminal
make sample   # optional: writes sample-form.pdf to try it with
```

`make run` stops an earlier tiny-pdf and builds the current code first, so the API always matches the UI. If the UI says the backend is an older version, a server from before is still running: run `make stop`, then `make run`.

`make help` lists the other targets (`test`, `build`, `start`, ...).

## Storage

PDFs go to the first storage that is configured: a [my-r2-bucket](https://github.com/oscarprdev/my-r2-bucket) service, Cloudflare R2 directly, or local disk.

### my-r2-bucket service

Set the service URL and one of its API keys. tiny-pdf keeps its files under one folder of the bucket, so the bucket can be shared with other apps.

| Variable | Meaning |
| --- | --- |
| `BUCKET_URL` | Service URL, e.g. `https://my-r2-bucket-production.up.railway.app` |
| `BUCKET_API_KEY` | One of the service's `API_KEYS`, sent as `Authorization: Bearer` |
| `BUCKET_FOLDER` | Optional folder in the bucket, default `tiny-pdf` |

### Cloudflare R2

Copy `.env.example` to `.env` and fill in an R2 API token (Object Read & Write) and the bucket name. The backend loads `.env` on start and logs which storage it uses. Without it, PDFs are kept on disk.

| Variable | Meaning |
| --- | --- |
| `R2_ACCOUNT_ID` | Cloudflare account id (builds the default endpoint) |
| `R2_ACCESS_KEY_ID`, `R2_SECRET_ACCESS_KEY` | R2 API token credentials |
| `R2_BUCKET` | Bucket name |
| `R2_ENDPOINT` | Optional endpoint override, any S3-compatible URL |
| `PORT` | Backend port, default `8080` |

## Sign-in

tiny-pdf signs users in through [Auth Manager](https://tiny-auth-manager.vercel.app), the Better Auth server shared by all the apps. Set `AUTH_URL` on the backend and the UI asks for an account (sign in or create one) before it shows any PDF. Leave it empty and the API is open, which is fine on a laptop.

| Variable | Meaning |
| --- | --- |
| `AUTH_URL` | Auth Manager URL, e.g. `https://tiny-auth-manager.vercel.app`. Empty means no sign-in |
| `AUTH_APP_ID` | This app's slug in Auth Manager, default `tiny-pdf` |
| `DEMO_EMAIL`, `DEMO_PASSWORD` | Optional shared demo account. The sign-in page then offers a “Try demo” toast. The backend signs in with it (`POST /api/demo-login`), so the password never reaches the browser |

Register the app in the Auth Manager dashboard first (slug `tiny-pdf`, origins `https://tiny-pdf-production.up.railway.app` and `http://localhost:5173`).

How it works: the page signs in against Auth Manager directly and keeps the bearer token in `localStorage`. It sends the token to the backend on every request. The backend checks it with Auth Manager's `get-session` (answers are cached for a minute) and answers 401 when it is missing or expired. PDFs, downloads and page images are loaded by the browser itself, so on `GET` requests the token may also travel as `?token=`. `/api/health` is public and tells the UI where to sign in.

## The app

The screen has three columns:

| Where | What it is for |
| --- | --- |
| **Sidebar** (left) | **Overview**, and the **Tools** (Convert, Split, Merge). The tools are greyed out until a PDF is open |
| **Main view** | The overview, or the PDF that is open |
| **Details** (right) | The options of the chosen tool. Closed on the overview and until a tool is chosen |

Below `lg` (1024 px) the sidebar shrinks to icons, with a label on hover and focus, and below `xl` (1280 px) the details float over the main view.

### Overview

A box to drop PDFs on, or to choose from your computer (they upload one after the other), and below it a grid of every file: the PDFs and the documents made from them. Search by name and sort by date, name or size above the grid. Click a file to open it.

Each card has a **⋯** menu in its corner (on hover or focus): **Edit** gives the file a new name, **Delete** removes it after asking, and **Save** puts a copy (the PDF, or the document as `.docx`) at the root of your my-r2-bucket service under its name, after asking. A name that is already there asks again before replacing it. Save needs `BUCKET_URL` and `BUCKET_API_KEY`; without them it shows as “Not set up”.

### A PDF

The main view becomes the PDF: its pages, drawn by the backend as SVG with real text you can select and copy, and a **Download** button. Each PDF you open gets a **tab** above the main view, next to **Overview**. Leaving a PDF keeps its tab, so one click takes you back to it; the × on a tab closes it. The open tabs are kept in the browser between visits (and dropped when you sign out).

The address is `/pdf?id=<id>`, so an open PDF can be reloaded or shared with whoever has access.

### Convert

With a PDF open, **Convert** in the sidebar opens the right panel: pick the format (Word, `.docx`) and press **Convert**. The result is a **new file** in the overview; the PDF is never changed. The panel then offers to open the new document or download it as a `.docx`.

A PDF only says where each piece of text goes, so the backend guesses the paragraphs from the lines (how far apart, how long, how big) and treats large text as headings. Pictures come along; page breaks, columns and tables do not (a table row becomes text separated by tabs). Scanned PDFs without a text layer give a document of pictures.

### A document

A document opens at `/doc?id=<id>`, with its own tab like a PDF. Its text is on a white sheet you can edit: type, use **bold**, *italic* and underline (the toolbar or Cmd/Ctrl + B, I, U) and change a paragraph into a heading. Pasting brings in plain text only. Changes save by themselves a moment after you stop typing, and the header says whether they are saved. **Download** writes the saved text as a `.docx`.

Editing uses the browser's own editing (`contenteditable`), so it is a simple editor: paragraphs, three heading levels, three text styles and the pictures that came with the PDF. Lists, tables and fonts are not part of it.

### Split

With a PDF open, **Split** in the sidebar opens the right panel. Choose **Every page** (one PDF for each page) or **Page ranges** and type the pages, like `1-3, 5, 7-9`: each range becomes its own PDF. The results are **new files** in the overview, named after the PDF (`report-page-4.pdf`, `report-pages-1-3.pdf`), and the PDF is never changed. The panel lists them so each can be opened. Up to 100 PDFs at a time. A new PDF keeps the form fields that have a widget on its pages, and loses bookmarks and links that jump to pages it doesn't have.

### Merge

With a PDF open, **Merge** in the sidebar opens the right panel with the other PDFs of your library. Tick the ones to add: they go after the open PDF in the order you tick them, and a number on each shows its place (up to 20 at a time). Press **Merge** to make a **new PDF** named after the open one (`report-merged.pdf`). The PDFs that went in are never changed, and the panel links to the new one. Form fields of every PDF stay fillable.

## How it works

1. An upload is stored as `<timestamp>-<name>.pdf`. A conversion is stored as `docs/<timestamp>-<name>.docx.json` (the text as blocks of styled runs) with its pictures in `docs/<id>/`, and the `.docx` file is written from it on download.
2. The backend parses the PDF (classic or compressed cross-reference tables, object streams) and draws every page as SVG.
3. Changes are written as an **incremental update** (the original bytes stay untouched). The stored file is saved to storage, and every change is also kept as a version (`history/<id>/<timestamp>-<kind>.pdf`).
4. Download serves the stored, already updated file.

The frontend is a static site (`next build` with `output: "export"`): the Go backend serves it from `STATIC_DIR` next to `/api`. Every page is rendered in the browser, because the sign-in token lives in `localStorage`. While developing, `next dev` forwards `/api` to the backend on `:8080`.

## What the backend can do

These features have no screen in the new UI yet. They are tested and available through the API below.

- **Edit text.** A line of text is replaced and the text that follows it on the line moves to make room. The edit is wrapped in a `/TinyEdit` marked-content sequence inside the page, so it can be changed again later, even after a reload. New text reuses the original font when it has every character, otherwise it falls back to Helvetica. Text that follows the edit closely (a space apart) moves with it; columns and other lines stay put. When the new text would run into a column or past the right edge, it is squeezed horizontally (down to 40%) instead.
- **Fill forms.** Text, checkbox, radio and choice fields, with fresh appearance streams so every viewer shows the values. The page marks each fillable field (`<rect class="ff" data-f=…>`).
- **Move a piece of a page.** A rectangle of a page moves to another place on it, and the old place turns white. A copy of the page content is stored in the PDF and drawn again, clipped to the piece and shifted. Text inside a moved piece is a picture of the text from then on.
- **Merge in place.** Append the pages of another PDF to a PDF, which changes it (the Merge tool makes a new PDF instead). Form fields of the added PDF stay fillable; a name already taken becomes `name (2)`.
- **Split, reorder and remove** the PDFs a merged document is made of. A removal rewrites the file without the removed PDF.
- **History.** Every version can be viewed, compared with the one before, downloaded and restored. Edits made less than a minute after the previous one merge into one version. A restore is itself a version. Deleting a PDF deletes its history.

## API

| Method | Path | |
| --- | --- | --- |
| `GET` | `/api/pdfs` | List PDFs, newest first |
| `POST` | `/api/pdfs?name=file.pdf` | Upload (raw PDF body, max 25 MB) |
| `GET` | `/api/pdfs/{id}` | PDF bytes (`?download=1` for an attachment) |
| `DELETE` | `/api/pdfs/{id}` | Delete |
| `PATCH` | `/api/pdfs/{id}` | Rename: `{"name"}`; the id changes with the name |
| `POST` | `/api/pdfs/{id}/save` | Copy the PDF to the root of the bucket (`409` when the name is taken, `?replace=1` to replace) |
| `GET` | `/api/pdfs/{id}/fields` | Form fields |
| `PUT` | `/api/pdfs/{id}/fields` | Apply `{"name": "value"}` and save |
| `GET` | `/api/pdfs/{id}/pages` | Pages as SVG, plus the text edits made so far |
| `POST` | `/api/pdfs/{id}/text` | Start a text edit from a selection, or change one (`{"page", "edit", "text"}`) |
| `POST` | `/api/pdfs/{id}/cut` | Move a piece of a page: `{"page", "x", "y", "w", "h", "dx", "dy"}`, all fractions of the page as shown |
| `POST` | `/api/pdfs/{id}/merge` | Append another PDF to the end: `?source={id}` for a stored one, or a raw PDF body |
| `POST` | `/api/pdfs/{id}/combine` | Make a new PDF from this one followed by others: `{"sources": ["{id}", ...]}`, up to 20. Replies with the new file; none of the PDFs is touched |
| `POST` | `/api/pdfs/{id}/parts/{n}/move?to={k}` | Move the n-th PDF of a merged document to position k |
| `POST` | `/api/pdfs/{id}/parts/{n}/split` | Make each page of the n-th PDF a PDF of its own |
| `DELETE` | `/api/pdfs/{id}/parts/{n}` | Remove the n-th PDF of a merged document |
| `GET` | `/api/pdfs/{id}/images/{n}` | An image embedded in the PDF |
| `POST` | `/api/pdfs/{id}/split` | Make new PDFs from pages: `{"mode": "pages"}` or `{"mode": "ranges", "ranges": "1-3, 5"}`. Replies with the new files; the PDF is not touched |
| `POST` | `/api/pdfs/{id}/convert?to=docx` | Create a document from the PDF (a new file, the PDF is not touched) |
| `GET` | `/api/pdfs/{id}/history` | Versions, newest first |
| `GET` | `/api/pdfs/{id}/history/{version}` | That version's PDF (`?download=1` for an attachment) |
| `GET` | `/api/pdfs/{id}/history/{version}/pages` | That version's pages as SVG |
| `GET` | `/api/pdfs/{id}/history/{version}/changes` | What changed compared with the version before |
| `POST` | `/api/pdfs/{id}/history/{version}/restore` | Make that version current |
| `GET` | `/api/docs` | List converted documents, newest first |
| `GET` | `/api/docs/{id}` | The document: `{"source", "blocks": [{"kind", "runs", ...}]}` |
| `PUT` | `/api/docs/{id}` | Save an edited document (same shape) |
| `PATCH` | `/api/docs/{id}` | Rename: `{"name"}`; the id changes with the name |
| `DELETE` | `/api/docs/{id}` | Delete the document and its pictures |
| `GET` | `/api/docs/{id}/download` | The document as a file in the format of its id (`.docx`) |
| `POST` | `/api/docs/{id}/save` | Copy the document as a file to the root of the bucket (same as for a PDF) |
| `GET` | `/api/docs/{id}/images/{name}` | An image of the document |

## Limits

- Merging appends; the PDFs of a document can be moved or removed as a whole, and splitting makes single pages movable too, but pages cannot be rotated or copied. Bookmarks and named destinations of the added PDF are left behind (its links to its own pages keep working).
- Encrypted PDFs are rejected. Only FlateDecode streams are decoded, which covers the structural streams of nearly every form.
- Pure XFA forms (no AcroForm fields) have nothing to fill. Hybrid forms get their XFA dropped on the first edit so viewers show the AcroForm values.
- The page view uses the fonts installed on your computer, so a PDF set in a font you don't have (Calibri on a Mac, for example) shows a similar font. Every character stays in its exact position, and the downloaded PDF uses the real font.
- Text inside scanned pages is an image and cannot be selected.
