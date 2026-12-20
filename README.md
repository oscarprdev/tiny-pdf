# tiny-pdf

A tiny PDF editor. Upload PDFs, click any text on the page and type to change it, watch the PDF update as you type, and download the result.

- `frontend/`: Qwik (client-rendered), no other runtime dependencies. Dark mode only.
- `backend/`: Go standard library only. Stores PDFs in a Cloudflare R2 bucket, or in `backend/data/` when R2 is not configured.

## Quick start

Requirements: Go 1.21+, Node 20+.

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

## How it works

1. An upload is stored as `<timestamp>-<name>.pdf`.
2. The backend parses the PDF (classic or compressed cross-reference tables, object streams) and draws every page with its AcroForm fields (text, checkbox, radio and choice) marked, so they can be filled on the page.
3. A filled field is sent as `{"field": "value"}`. The backend writes the new values as an **incremental update** (the original bytes stay untouched), with fresh appearance streams so every viewer shows the values. It saves the file to storage and the preview reloads.
4. Download serves the stored, already updated file.

### Where things are

The screen has one place for each kind of action:

| Where | What it is for | Actions |
| --- | --- | --- |
| **Files** (left, collapsible) | Your PDFs | Upload PDF, open, delete, drag one onto another to merge |
| **Document** (top bar) | The open PDF as a whole | Add PDF (merge), Download |
| **View** (centred bar) | How the page is shown | Editor or Preview |
| **History** (right, collapsible) | Earlier versions | View, restore or download any version |

### Editing text

The **Editor** view draws each page as SVG with real, selectable text (the **Preview** view shows the PDF in the browser's own PDF viewer). **Click a line of text and type**, as in a word processor: an editor opens right on the line (text turns grey under the mouse to show it can be clicked), with the caret where you clicked. Type, delete or paste; the PDF follows as you go, and the text after it on the line moves to make room. Press Enter or Escape, or click elsewhere, to finish. Dragging over text only selects it, to copy. Every change rewrites that text in the PDF.

### Filling in forms

Fillable fields are tinted on the page (a little darker under the mouse). **Click one** and fill it in right there:

- **Checkboxes** switch on and off, and a **radio button** selects its option, at once.
- **Text fields** open an editor over the field (a taller box for multi-line fields). Enter or clicking elsewhere keeps the value, Escape drops it. In a multi-line field Enter adds a line, and Cmd/Ctrl+Enter keeps the value.
- **Lists** open their choices.

Each change is saved as an incremental update (see above) and shows up in **History**. Read-only and hidden fields are left alone, and nothing is tinted while you look at an old version.

- The selection is wrapped in a `/TinyEdit` marked-content sequence inside the page, so the edit can be changed again later, even after a reload.
- New text reuses the original font when it has every character, otherwise it falls back to Helvetica.
- The line is reflowed. Text that follows the edit closely on the same line (a space apart) moves with it: a shorter edit closes the gap and a longer one pushes the rest along. Columns (wider gaps) and other lines stay put. When the new text would run into a column or past the right edge of the page's text, it is squeezed horizontally (down to 40%) instead. Lines are not re-wrapped into the next one: PDFs have no paragraphs to wrap.

### Merging PDFs

Add the pages of one PDF to the end of another, two ways:

- **Drag** a PDF from the list onto another one in the list, or onto the open PDF.
- Click **+ Add PDF** above the open PDF and pick another PDF from the list, or **From this computer…**.

The PDF you add is not changed or removed. The result is a new version of the open PDF, so **History** can take it back. Form fields of the added PDF stay fillable; if a name is already taken it becomes `name (2)`, so the two forms do not share values. Text edits work on the added pages too.

### Moving a piece of a page

Select a PDF (click its bar) and click the scissors icon, then **drag over the area** to cut: an icon, an image, a block of text. Drag the piece **where it should go** and let go. While you drag you see the piece over a white patch where it was; the page keeps that white.

- The piece stays on its page, and Escape or **Cancel** leaves without changing anything.
- Where the piece was becomes white, as the paper is. A page with a coloured background will show a white patch.
- Text, images and drawings move alike. The page content is kept: a copy of it is stored in the PDF and drawn again, clipped to the piece and shifted. Text inside a moved piece is a picture of the text from then on, so it cannot be edited. Form fields stay where they are.
- Each move is a version in **History** ("Moved a piece").

### Splitting, reordering and removing

Once a document holds two or more PDFs, or one PDF with several pages, each PDF gets a header bar above its pages with its name and page count. **Click** it (or any of its pages) to select it. Icon buttons appear in its bar, each with a tooltip:

- **Split into single pages** turns a PDF into one entry per page ("report.pdf · page 1", "· page 2"...), so pages can be moved and removed one by one. It also works on a PDF that was never merged.
- **Move up** and **Move down** swap it with its neighbour.
- **Remove from the document** takes out its pages and its form fields.

Adding or moving scrolls the view to the PDF it concerns, so you can follow it. Each change is a version in **History** (consecutive moves share one), so it can be undone. A removal rewrites the file without the removed PDF, so it is not carried along in the download. Its bookmarks and named destinations are dropped with it. Documents merged before this feature show up as one single PDF (split it to work with its pages).

### History

The **History** tab on the right lists every saved state of the file, newest first. Click a version to see it in the viewer (read only) and what it changed compared with the version before. From there you can download it or **Restore this version**.

- Each version is a full copy of the PDF at `history/<id>/<timestamp>-<kind>.pdf` in the same R2 bucket (or `backend/data/`).
- Edits made less than a minute after the previous one merge into the same version, so typing doesn't create one version per keystroke.
- A restore is itself a new version, so it can be undone. Deleting a PDF deletes its history.
- Files uploaded before history existed start their history on their next save.

## API

| Method | Path | |
| --- | --- | --- |
| `GET` | `/api/pdfs` | List PDFs, newest first |
| `POST` | `/api/pdfs?name=file.pdf` | Upload (raw PDF body, max 25 MB) |
| `GET` | `/api/pdfs/{id}` | PDF bytes (`?download=1` for an attachment) |
| `DELETE` | `/api/pdfs/{id}` | Delete |
| `GET` | `/api/pdfs/{id}/fields` | Form fields |
| `PUT` | `/api/pdfs/{id}/fields` | Apply `{"name": "value"}` and save |
| `GET` | `/api/pdfs/{id}/pages` | Pages as SVG, plus the text edits made so far |
| `POST` | `/api/pdfs/{id}/text` | Start a text edit from a selection, or change one (`{"page", "edit", "text"}`) |
| `POST` | `/api/pdfs/{id}/cut` | Move a piece of a page: `{"page", "x", "y", "w", "h", "dx", "dy"}`, all fractions of the page as shown |
| `POST` | `/api/pdfs/{id}/merge` | Append another PDF to the end: `?source={id}` for a stored one, or a raw PDF body |
| `POST` | `/api/pdfs/{id}/parts/{n}/move?to={k}` | Move the n-th PDF of a merged document to position k |
| `POST` | `/api/pdfs/{id}/parts/{n}/split` | Make each page of the n-th PDF a PDF of its own |
| `DELETE` | `/api/pdfs/{id}/parts/{n}` | Remove the n-th PDF of a merged document |
| `GET` | `/api/pdfs/{id}/images/{n}` | An image embedded in the PDF |
| `GET` | `/api/pdfs/{id}/history` | Versions, newest first |
| `GET` | `/api/pdfs/{id}/history/{version}` | That version's PDF (`?download=1` for an attachment) |
| `GET` | `/api/pdfs/{id}/history/{version}/pages` | That version's pages as SVG |
| `GET` | `/api/pdfs/{id}/history/{version}/changes` | What changed compared with the version before |
| `POST` | `/api/pdfs/{id}/history/{version}/restore` | Make that version current |

## Limits

- Merging appends; the PDFs of a document can be moved or removed as a whole, and splitting makes single pages movable too, but pages cannot be rotated or copied. Bookmarks and named destinations of the added PDF are left behind (its links to its own pages keep working).
- Encrypted PDFs are rejected. Only FlateDecode streams are decoded, which covers the structural streams of nearly every form.
- Pure XFA forms (no AcroForm fields) have nothing to fill. Hybrid forms get their XFA dropped on the first edit so viewers show the AcroForm values.
- The browser PDF viewer goes back to page 1 when the preview reloads.
- The Editor view uses the fonts installed on your computer, so a PDF set in a font you don't have (Calibri on a Mac, for example) shows a similar font. Every character stays in its exact position, and the downloaded PDF uses the real font.
- Text inside scanned pages is an image and cannot be selected.
