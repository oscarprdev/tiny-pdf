# tiny-pdf

A tiny PDF platform. Upload PDFs, find them in a grid, open one to read it and download it, convert it to Word, Excel, PowerPoint, HTML or pictures (and those to PDF), compress it, organize its pages, split it into new PDFs, merge PDFs into a new one, protect one with a password, sign one, watermark its pages, and recognize the text of a scan (OCR).

- `frontend/`: Next.js (App Router, React 19) with Tailwind and lucide icons, built as a static export. Dark mode only.
- `backend/`: Go standard library, plus `github.com/lib/pq` for Postgres. Keeps files in Postgres, or in `backend/data/` when `DATABASE_URL` is not set. Some tools run [other programs](#programs-for-the-tools).

## Quick start

Requirements: Go and Node 20.9+. `backend/go.mod` asks for Go 1.27.5; an installed Go 1.21 or later downloads it by itself on first use.

```sh
make run      # backend on :8080, frontend on http://localhost:5173
make stop     # stops a tiny-pdf left running in another terminal
make sample   # optional: writes sample-form.pdf to try it with
```

`make run` stops an earlier tiny-pdf and builds the current code first, so the API always matches the UI. If the UI says the backend is an older version, a server from before is still running: run `make stop`, then `make run`.

The dev server listens on `127.0.0.1` only: it forwards `/api` to the backend, so another computer that reached it would reach the API too.

`make help` lists the other targets (`test`, `build`, `start`, ...).

### Programs for the tools

Some tools run a program that Go can’t replace. None is needed to start the app: a tool whose program is missing shows as not available and answers `501`.

| Program | Used by |
| --- | --- |
| [LibreOffice](https://www.libreoffice.org) | PDF to PowerPoint, and Office and HTML files to PDF |
| [Tesseract](https://github.com/tesseract-ocr/tesseract), with its `eng` and `spa` data | OCR |
| [Poppler](https://poppler.freedesktop.org) (`pdftoppm`, `pdfsig`) | Pictures of pages, OCR, certificate signing and checking |
| [qpdf](https://qpdf.sourceforge.io), 11.7 or later | Compress, Protect |
| NSS tools (`certutil`, `pk12util`) | Certificate signing and checking |

On macOS, with [Homebrew](https://brew.sh):

```sh
brew install --cask libreoffice
brew install tesseract tesseract-lang poppler qpdf nss
```

On Debian, the packages the [Dockerfile](Dockerfile) installs:

```sh
sudo apt-get install libreoffice-writer-nogui libreoffice-calc-nogui libreoffice-impress-nogui libreoffice-draw-nogui \
  tesseract-ocr tesseract-ocr-eng tesseract-ocr-spa tesseract-ocr-osd poppler-utils poppler-data libnss3-tools qpdf \
  fontconfig fonts-liberation fonts-dejavu-core fonts-crosextra-carlito fonts-crosextra-caladea fonts-noto-core
```

Protect needs qpdf 11.7 or later. The image takes it from Debian trixie; the package of an older release of a distribution may be earlier than that, so check with `qpdf --version`.

Programs are looked for in `/usr/bin`, `/usr/local/bin` and `/opt/homebrew/bin`, and LibreOffice in `/usr/lib/libreoffice`, `/opt/libreoffice`, `/usr/bin` and `/Applications`, never through `PATH`. They run in a sandbox: macOS’s `sandbox-exec`, or on Linux (amd64 or arm64) seccomp together with a user of its own (the server runs as root) or Landlock (kernel 5.19 or later). Where no sandbox can be made, as on any other system, the server logs “the tools that need a program are off” and runs none.

`make test` skips the tests that need a program you don’t have. The CI job `image` runs them all in the Docker image.

## Who can do what

| | Guest (not signed in) | Signed-in user | Admin |
| --- | --- | --- | --- |
| Upload, open, download, rename, delete | Yes | Yes | Yes |
| Convert a PDF to Word, compress, organize, split, merge, protect, sign, watermark, edit documents | Yes | Yes | Yes |
| Every other conversion, from and to PDF, and OCR | No | Yes | Yes |
| Where the files are | In their browser (IndexedDB) | Postgres, only their own | Postgres, only their own |
| Save a copy to the bucket | No | No | Yes |

The backend enforces this; the UI only follows. Without sign-in set up, the single local user may use every tool. An **admin** is someone whose role in Auth Manager is exactly `admin`.

**Guest mode.** The sign-in page has **Continue as guest**. A guest's files stay in this browser and are not moved into an account on sign-in. Clearing the browser's site data deletes them, and anyone using the same browser profile can see them. To work on a file, the page sends it to the backend, which answers and keeps nothing (see `/api/guest` below). Guest mode exists only when sign-in is set up.

## Storage

Files (PDFs, converted documents and their pictures, other converted files, versions) are kept in **Postgres** when `DATABASE_URL` is set, and on local disk (`DATA_DIR`) when it isn't. Each signed-in user has their own namespace, so nobody reaches another's files. Without sign-in there is a single local user.

| Variable | Meaning |
| --- | --- |
| `DATABASE_URL` | `postgres://user:password@host:5432/dbname`. The table `tinypdf_files` is created on start. The server doesn't start when the database can't be reached. The driver asks for SSL by default (`sslmode=require`): for a server without it, add `?sslmode=disable` (`prefer` and `allow` are not supported) |
| `DATA_DIR` | Folder used without `DATABASE_URL`, default `data` |
| `PORT` | Backend port, default `8080` |
| `LISTEN_HOST` | Address to listen on. See below |
| `USER_QUOTA_MB` | What each signed-in user may keep, in megabytes, default `500`. Anything but a whole number above zero stops the server at start. Ignored without sign-in |

### Which address the server listens on

The server is reachable from other computers only when sign-in **and** a database are both set up, so a deployment that lost a variable can't be reached instead of running open, or on a disk that is wiped on the next deploy. `LISTEN_HOST` overrides it (`0.0.0.0` for every interface).

| `AUTH_URL` | `DATABASE_URL` | Sign-in | Files | Listens on (without `LISTEN_HOST`) |
| --- | --- | --- | --- | --- |
| set | set | yes | Postgres | every interface |
| set | empty | yes | disk | `127.0.0.1` |
| empty | set | no | Postgres | `127.0.0.1` |
| empty | empty | no | disk | `127.0.0.1` |

### The bucket (admins only)

The bucket is never where files are kept. It only receives the copy an admin asks for with **Save**, through a [my-r2-bucket](https://github.com/oscarprdev/my-r2-bucket) service. The credentials stay on the server. Without sign-in nobody is an admin, so Save is off.

| Variable | Meaning |
| --- | --- |
| `BUCKET_URL` | Service URL, e.g. `https://my-r2-bucket-production.up.railway.app` |
| `BUCKET_API_KEY` | One of the service's `API_KEYS`, sent as `Authorization: Bearer` |

`BUCKET_FOLDER` and the `R2_*` variables are no longer read.

### Files stored by earlier versions

Nothing is deleted or moved. With Postgres, the app no longer lists what earlier versions stored, and it stays where it is:

- my-r2-bucket service: under the `tiny-pdf/` folder (or what `BUCKET_FOLDER` named).
- Cloudflare R2 directly: at the root of the R2 bucket.
- Local disk: in `backend/data/`. Without `DATABASE_URL` and without `AUTH_URL`, those files still show.

### Environment file

The backend also reads a `.env` file on start. These are the lines for storage:

```sh
# Postgres for users' files. Empty means local disk, and the server then only
# listens on this computer.
DATABASE_URL=

# Address to listen on. Empty: every interface when AUTH_URL and DATABASE_URL
# are both set, else 127.0.0.1.
LISTEN_HOST=

# Megabytes each signed-in user may keep. Empty means 500.
USER_QUOTA_MB=

# Header with the caller's address, set by a proxy you trust. Empty means
# X-Real-IP on Railway and the connection's address elsewhere.
CLIENT_IP_HEADER=

# my-r2-bucket service, only used by the admin's Save.
BUCKET_URL=
BUCKET_API_KEY=
```

## Sign-in

tiny-pdf signs users in through [Auth Manager](https://tiny-auth-manager.vercel.app), the Better Auth server shared by all the apps. Set `AUTH_URL` on the backend and the UI asks for an account (sign in or create one), or lets you continue as a guest. Leave it empty and the API is open to whoever can reach it, which is only this computer unless `LISTEN_HOST` says otherwise.

| Variable | Meaning |
| --- | --- |
| `AUTH_URL` | Auth Manager URL, e.g. `https://tiny-auth-manager.vercel.app`. Empty means no sign-in |
| `AUTH_APP_ID` | This app's slug in Auth Manager, default `tiny-pdf` |

Register the app in the Auth Manager dashboard first (slug `tiny-pdf`, origins `https://tiny-pdf-production.up.railway.app` and `http://localhost:5173`). In development open the app as `localhost`, not the `127.0.0.1` address Next prints: the browser treats it as another origin.

To make someone an admin, define a role called `admin` for tiny-pdf in the Auth Manager dashboard (under **Roles**) and give it to their membership of the app. They become a member when they first sign in. A role change can take a minute to apply, and the UI picks it up when the page is reloaded.

How it works: the page signs in against Auth Manager directly and keeps the bearer token in `localStorage`. It sends the token to the backend on every request. The backend checks it with Auth Manager's `get-session` (answers are cached for a minute) and answers 401 when it is missing or expired. The token is only read from the `Authorization` header, never from the address, so the page fetches downloads and pictures itself and hands them to the browser as object URLs. Every `/api` answer is sent with `Cache-Control: no-store` and `X-Content-Type-Options: nosniff`, so nothing of one account stays in the browser for the next. `/api/health` is public and tells the UI where to sign in.

## The app

The screen has three columns:

| Where | What it is for |
| --- | --- |
| **Sidebar** (left) | **Overview**, and the **Tools** (Convert, Compress, Organize, Split, Merge, Protect, Sign, Watermark, OCR). The tools are greyed out until a PDF is open |
| **Main view** | The overview, or the PDF that is open |
| **Details** (right) | The options of the chosen tool. Closed on the overview and until a tool is chosen |

Below `lg` (1024 px) the sidebar shrinks to icons, with a label on hover and focus, and below `xl` (1280 px) the details float over the main view.

### Tools at a glance

| Tool | Guests | Programs | Pages, at most | Time (signed in / guest) |
| --- | --- | --- | --- | --- |
| PDF to Word | Yes | none | no limit of its own | 60 s / 30 s |
| PDF to Excel, HTML | No | none | 500 | 45 s |
| PDF to JPG, PNG | No | Poppler | 100 | 3 min |
| PDF to PowerPoint | No | LibreOffice | 100 | 4 min |
| Office or HTML file to PDF | No | LibreOffice | not counted | 2 min |
| JPG or PNG to PDF | No | none | 1 | 45 s |
| Compress | Yes | qpdf | 500 | 2 min / 1 min |
| Organize | Yes | none | 500 | 45 s / 25 s |
| Split, Merge | Yes | none | no limit of their own | 60 s / 30 s |
| Protect | Yes | qpdf | 2000 | 1 min |
| Sign: draw | Yes | none | 2000 | 45 s / 25 s |
| Sign: certificate | Yes | Poppler, NSS tools | 2000 | 1 min |
| Sign: check | Yes | Poppler, NSS tools | 2000 | 1 min |
| Watermark | Yes | none | 500 | 45 s / 25 s |
| OCR | No | Poppler, Tesseract | 500, of which 20 without text | 4 min |

A tool takes a PDF of up to 50 MB. Signed in, the PDF is already on the server and the request carries the options, or the file to turn into a PDF, in at most 25 MB. A guest’s request carries the files along with the options, in at most 64 MB. Each tool has its own section below, and [Limits](#limits) has those shared by all.

### Overview

A box to drop files on, or to choose from your computer (one after the other), and below it a grid of every file: the PDFs and what was made from them. A PDF is kept as it is; for someone signed in, a Word, Excel, PowerPoint, HTML, JPG or PNG file becomes a new PDF, and is not kept itself (see [Convert](#convert)). Search by name and sort by date, name or size above the grid. Click a PDF or a Word document to open it; any other file is downloaded.

Each card has a **⋯** menu in its corner (on hover or focus): **Edit** gives the file a new name, **Delete** removes it after asking, and, for admins only, **Save** puts a copy (a document as `.docx`) at the root of your my-r2-bucket service under its name, after asking. A name that is already there asks again before replacing it. Save needs `BUCKET_URL` and `BUCKET_API_KEY`; without them it shows as “Not set up”.

### A PDF

The main view becomes the PDF: its pages, drawn by the backend as SVG with real text you can select and copy, and a **Download** button. Each PDF you open gets a **tab** above the main view, next to **Overview**. Leaving a PDF keeps its tab, so one click takes you back to it; the × on a tab closes it. The open tabs are kept in the browser between visits. Signing in or out, or switching to or from guest mode, reloads the app (in every browser tab) and drops them.

The address is `/pdf?id=<id>`, so an open PDF can be reloaded or bookmarked. An id only opens for the user it belongs to.

### Convert

With a PDF open, **Convert** in the sidebar opens the right panel: pick a format and press **Convert**. The result is a **new file** in the overview; the PDF is never changed. A Word document can be edited here; the other files are only downloaded.

| PDF to | What you get |
| --- | --- |
| **Word** `.docx` | Text, headings and pictures. Page breaks, columns and tables are lost (a table row becomes text separated by tabs) |
| **Excel** `.xlsx` | Text in cells, a sheet for each page. The cells are guessed from where the text is, so text that wraps inside a cell takes several rows. Numbers become numbers only when they can be read one way: `1.234` stays text. No pictures |
| **PowerPoint** `.pptx` | A slide for each page, with its pictures and with text that can be edited, a box for each line |
| **HTML** `.html` | The same as Word, in one file with its pictures inside |
| **JPG**, **PNG** | A picture of each page at 150 dpi. One very large page lowers that for all of them, so that no side passes 5000 pixels. Several pages come in a `.zip` |

| To PDF | What to expect |
| --- | --- |
| `.docx`, `.xlsx`, `.pptx` | Laid out by LibreOffice, so it can differ a little from Microsoft Office. Fonts the server doesn't have are replaced |
| `.html` | Text, tables, basic styles and the pictures embedded in the file. Scripts and linked files (styles, pictures, frames) are left out. It has to be in UTF-8 or Windows-1252 (Latin) |
| `.jpg`, `.png` | One page in the shape of the picture. For several pictures in one PDF, merge the results |

A PDF only says where each piece of text goes, so Word and HTML guess the paragraphs from the lines (how far apart, how long, how big) and treat large text as headings. A scanned PDF without a text layer gives pictures in Word and HTML, and nothing in Excel.

- **Who:** PDF to Word is open to everyone. The rest needs a signed-in user, or an app without sign-in.
- **Safety:** nothing a file links to is loaded, from the network or the server, and macros never run: a file that has them is refused. So are files with a password.
- **Not taken:** `.doc`, `.xls`, `.ppt`, files with macros (`.docm`, `.xlsm`, `.pptm`), and WebP, HEIC, TIFF and GIF pictures.
- **Limits:** 25 MB for a sent file and 50 MB for a result; 500 pages, or 100 to make slides or pictures (PDF to Word has no page limit of its own); an Office file up to 250 MB unpacked; a JPG up to 100 megapixels, and a PNG up to 40 and 30,000 pixels on a side. In HTML, a picture counts each time it shows. Office files get 2 minutes, pictures of pages 3 and slides 4.
- **Programs:** slides, Office files and HTML need LibreOffice, and pictures of pages need Poppler. Without one, those formats show as not available.

### A document

A document opens at `/doc?id=<id>`, with its own tab like a PDF. Its text is on a white sheet you can edit: type, use **bold**, *italic* and underline (the toolbar or Cmd/Ctrl + B, I, U) and change a paragraph into a heading. Pasting brings in plain text only. Changes save by themselves a moment after you stop typing, and the header says whether they are saved. **Download** writes the saved text as a `.docx`.

Editing uses the browser's own editing (`contenteditable`), so it is a simple editor: paragraphs, three heading levels, three text styles and the pictures that came with the PDF. Lists, tables and fonts are not part of it.

### Organize

With a PDF open, **Organize** in the sidebar opens the right panel with a small drawing of every page. Move a page by dragging it or with its arrows, turn it clockwise, duplicate it or delete it. To extract pages, tick them and press **Keep only selected**. **Create PDF** makes a **new PDF** (`report-organized.pdf`); the PDF is never changed.

The new PDF holds only what its pages use: what was drawn, noted or filled in on deleted pages alone is not in it. Form fields on the pages stay fillable, and the copies of a duplicated page share their values. Bookmarks, named links, page labels and accessibility tags are not carried over. Digital signatures do not verify in the new file. It takes PDFs of up to 500 pages and makes up to 500, within the 50 MB of any PDF the server writes. Pages can't be left out of a PDF whose pages the server can't read.

### Split

With a PDF open, **Split** in the sidebar opens the right panel. Choose **Every page** (one PDF for each page) or **Page ranges** and type the pages, like `1-3, 5, 7-9`: each range becomes its own PDF. The results are **new files** in the overview, named after the PDF (`report-page-4.pdf`, `report-pages-1-3.pdf`), and the PDF is never changed. The panel lists them so each can be opened. Up to 100 PDFs at a time. A new PDF keeps the form fields that have a widget on its pages, and loses bookmarks and links that jump to pages it doesn't have.

### Merge

With a PDF open, **Merge** in the sidebar opens the right panel with the other PDFs of your library. Tick the ones to add: they go after the open PDF in the order you tick them, and a number on each shows its place (up to 20 at a time). Press **Merge** to make a **new PDF** named after the open one (`report-merged.pdf`). The PDFs that went in are never changed, and the panel links to the new one. Form fields of every PDF stay fillable.

### Compress

With a PDF open, **Compress** in the sidebar makes a **new, smaller PDF** (`report-compressed.pdf`) and shows the size before and after. The PDF is never changed, and guests can use it too. It is `POST /api/pdfs/{id}/tools/compress`, which answers `{"files", "info": {"before", "after", "images"}}`; it needs [qpdf](https://qpdf.sourceforge.io) on the server.

- **What gets smaller:** objects are packed into compressed streams, streams are compressed harder (losslessly), what is no longer used is dropped, and JPEG photos are re-encoded.
- **Image quality:** a re-encoded image keeps its width and height in pixels, and every 16×16 pixel block of it (smaller at the edges) stays at 35 dB PSNR or better, over red, green and blue together, against the image before. A scan with small coloured or very fine detail that can’t keep that is left as it is. An image is only replaced when that makes it at least 10% smaller.
- **Left as they are:** lossless images, JPEG 2000, fax and JBIG2 scans, CMYK, indexed and spot colors, masks (soft mask groups included), images inside the page content, and every image of a PDF whose cross-reference table is broken. Images are not downsampled, and fonts are not subset or merged.
- **Limits:** 500 pages; images up to 20 megapixels, and 200 megapixels per PDF (the rest stay as they are); 2 minutes, 1 for a guest. Signed and encrypted PDFs are refused, and so is one that qpdf finds errors in.
- **Nothing to gain:** when the result would not be smaller, no file is made.

### Protect

With a PDF open, **Protect** in the sidebar opens the right panel. It makes a **new PDF** (`report-protected.pdf`), encrypted with AES-256 by qpdf; the original stays as it is, **without protection**. It is open to guests too, takes PDFs of up to 2000 pages, and needs qpdf 11.7 or later on the server.

- A **password to open** keeps the content private: the new PDF can’t be read without it.
- **Block printing** and **Block changes** (editing, comments, filling in forms) need an **owner password**, which lifts them and has to differ from the password to open. Encryption does not enforce these restrictions: PDF readers are asked to respect them, and a program can ignore them. Without a password to open, anyone can open the PDF.
- A password takes up to 127 bytes. Passwords are neither stored nor logged, so a forgotten one can’t be recovered. Characters that PDF readers may read differently are turned down by the page.
- The app shows the new PDF as protected, without its pages: it can be downloaded, renamed and deleted. Removing protection is not offered.
- The file is rewritten, so a digital signature it had no longer validates in the copy. A signed PDF is therefore only protected when asked to, see [Signed PDFs](#signed-pdfs).

### Sign

With a PDF open, **Sign** in the sidebar offers three ways: **Draw**, **Certificate** and **Check**. It is open to guests; protected PDFs are refused until their password is removed. A drawn signature is made in a box in the panel, then dragged (or moved with the arrow keys, Shift for bigger steps) and sized on a small view of the chosen page. The drawing stays while the panel is open on that PDF; a certificate and its password are dropped when you leave their mode. Certificate and Check say so when the server can’t do them.

- **Draw** (`sign-draw`) puts a picture of a signature, a PNG with a transparent background, on one page of a **new PDF** (`report-signed.pdf`). It is a mark on the page, not a digital signature: nothing proves who drew it. The PNG takes up to 1 MB and 2400×2400 pixels, the PDF up to 2000 pages.
- **Check** (`sign-check`) lists the digital signatures of a PDF: who the certificate says signed, when the signer says it was, whether what was signed is intact and whether the file changed afterwards. It needs Poppler’s `pdfsig` and NSS’s `certutil` on the server, takes up to 50 signatures and 2000 pages, and gets a minute. **It does not say who to trust:** no certificate is trusted and there is no network, so revocation is never checked; a certificate is only reported as expired or not verified. When the answer of `pdfsig` can’t be squared with the file, the signature is reported as unknown.
- **Certificate** (`sign`) adds a digital signature to a **new PDF** (`report-signed.pdf`) with your `.p12` or `.pfx` file (up to 256 KB, password up to 512 bytes) holding one certificate with its key. The signature is appended to the file, so earlier ones stay valid. The result is checked like any other before it is kept, and a certificate that has expired or is not yet valid is turned down. It needs `pdfsig`, `certutil` and `pk12util`, takes up to 2000 pages and 50 signatures, and gets a minute. A PDF certified to allow no changes is refused. **The certificate and its password are never stored or logged:** they are sent with the request, sit in the temporary folders the programs run in while they run, and are gone with them. The signature is as trustworthy as the certificate, which this app does not vouch for.

### Signed PDFs

A digital signature covers the exact bytes of a file. So a request that would save a changed version of a signed PDF (fields, text, cut, merge, moving, splitting or removing its parts), or make a new PDF from it (split, combine, protect and other tools), answers `428 Precondition Required` with “This PDF is digitally signed. What is made from it won’t carry a valid signature.” The app asks first, in a dialog, and adds `?signed=break` to the request, which goes ahead; history keeps the signed version of a changed file. Viewing, downloading, renaming and restoring a version leave the bytes as they are, and Compress refuses a signed PDF either way.

### Watermark

With a PDF open, **Watermark** in the sidebar makes a **new PDF** (`report-watermarked.pdf`) with a mark on every page; the PDF is never changed, and guests can use it too. Choose a line of text or a picture, one of nine places, its size (of the page’s width), opacity and rotation. A mark that would not fit on a page is made smaller. It is placed on the page as it is shown, turned or cropped.

- **Text** is one line of up to 100 characters in gray Helvetica, kept as text. What that font can’t write (Greek, Cyrillic, CJK, Arabic, emoji and so on) is drawn by your browser and added as a picture instead, which can’t be searched or selected.
- **Pictures** are PNG or JPEG, up to 2 MB, 4096 pixels a side and 4 megapixels. Transparency is kept. A JPEG saved in more than about 100 passes is refused.
- **Limits:** PDFs of up to 500 pages, and the new one stays within 50 MB. Encrypted PDFs are refused, and so are those with a part that can’t be read, which the new file would lose.
- **In the new PDF**, comments and form fields are drawn over the mark, as over the rest of the page. Digital signatures do not verify, accessibility tags are lost, XFA is dropped, and the text that was on the pages can no longer be changed with the text-edit API.
- **Watermarking again** adds a mark over the ones already there.

### OCR

With a PDF open, **OCR** in the sidebar makes a **new PDF** (`report-ocr.pdf`) whose scanned text can be selected and searched. Choose **English**, **Spanish** or both. The pages look as they did: an invisible layer of text is laid over them, and the PDF is never changed. It needs a signed-in user, or an app without sign-in.

It is `POST /api/pdfs/{id}/tools/ocr` with `{"languages": ["eng", "spa"]}` (English without a body), which answers `{"files", "info": {"pages", "recognized", "skipped", "empty", "unread"}}`. It needs [Tesseract](https://github.com/tesseract-ocr/tesseract) and [Poppler](https://poppler.freedesktop.org) on the server.

- **Which pages:** those that write no text of their own. A page that already has text is left as it is, even if it also has a scanned picture with words in it. Text only in comments, stamps or filled form fields does not count, and neither does a watermark added by this app. A page that shows no text and can’t be read whole (packed in a way the engine doesn’t read, or holding more than it takes) is left as it is and reported as unread. When there is nothing to add, no file is made.
- **Limits:** 20 pages without text at a time, in a PDF of up to 500 pages and 50 MB (the new one too). Pages are read at 300 dots per inch, fewer for a very large page, and one over 50 inches on a side is refused. So is a PDF whose pages unpack to more than 512 MB of content together, here and when making slides. Each step on a page gets 90 seconds and the whole request 4 minutes. A slow server or dense pages can run out of that time: split the PDF first.
- **Signed PDFs:** the new file doesn’t carry a valid signature, so it asks first. See [Signed PDFs](#signed-pdfs).
- **Accuracy** depends on the scan: turned, faint or handwritten text is often read badly or not at all.
- **Word and HTML** made from the new PDF have the recognized text. A picture that covers at least 85% of a page with text is left out of them, as it would only repeat the text; a smaller one, like a scan with wide margins or one cut into strips, stays along with the text. **Slides** keep the page as it looks and leave the hidden text out.
- **In the app**, the page view draws JPEG pictures and most lossless (Flate) or uncompressed ones. It does not draw stencil masks (`ImageMask`), pictures written inside the page content, or other packings like fax or JBIG2, and some color spaces are drawn wrong or not at all. A scan stored in one of those ways shows as a blank page there with its text still selectable; other PDF readers show it.
- **Searching** the library looks at file names, not at the text inside them.

## How it works

1. An upload is stored as `<timestamp>-<name>.pdf`. A conversion is stored as `docs/<timestamp>-<name>.docx.json` (the text as blocks of styled runs) with its pictures in `docs/<id>/`, and the `.docx` file is written from it on download. Any other format is stored as it is, at `files/<timestamp>-<name>.<ext>`, without versions.
2. The backend parses the PDF (classic or compressed cross-reference tables, object streams) and draws every page as SVG.
3. Changes are written as an **incremental update** (the original bytes stay untouched). The stored file is saved to storage, and every change is also kept as a version (`history/<id>/<timestamp>-<kind>.pdf`).
4. Download serves the stored, already updated file.

For a guest the files are in the browser instead, and steps 1 to 4 run on the backend against a store in memory that is thrown away with the request.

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

Every `/api/pdfs`, `/api/docs`, `/api/files`, `/api/tools` and `/api/me` request needs a session when sign-in is set up, and only reaches the caller's own files.

| Method | Path | |
| --- | --- | --- |
| `GET` | `/api/health` | Public: version, storage kind, where to sign in, and for each tool whether guests may use it and whether the server has its programs |
| `GET` | `/api/me` | `{"admin", "save"}`: `save` is true for an admin when the bucket is set up |
| `POST` | `/api/guest` | Public: runs one request on the files sent with it (below) |
| `GET` | `/api/pdfs` | List PDFs, newest first |
| `POST` | `/api/pdfs?name=file.pdf` | Upload (raw PDF body, max 25 MB) |
| `GET` | `/api/pdfs/{id}` | PDF bytes (`?download=1` for an attachment) |
| `DELETE` | `/api/pdfs/{id}` | Delete |
| `PATCH` | `/api/pdfs/{id}` | Rename: `{"name"}`; the id changes with the name |
| `POST` | `/api/pdfs/{id}/save` | Admins only (`403`): copy the PDF to the root of the bucket (`409` when the name is taken, `?replace=1` to replace) |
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
| `POST` | `/api/pdfs/{id}/tools/compress` | Make a smaller copy. Needs qpdf (`501` without it). See [Compress](#compress) |
| `POST` | `/api/pdfs/{id}/tools/organize` | Make a new PDF of the pages in the order given: `{"pages": [{"page": 3}, {"page": 1, "rotate": 90}]}` (from 1, turned clockwise; up to 500). The PDF is not touched |
| `POST` | `/api/pdfs/{id}/tools/watermark` | Make a watermarked copy: `{"text"}` or `{"image"}` (a PNG or JPEG in base64), and optionally `position` (`top-left` … `center` … `bottom-right`), `size`, `opacity` and `rotation`. The PDF is not touched |
| `POST` | `/api/pdfs/{id}/split` | Make new PDFs from pages: `{"mode": "pages"}` or `{"mode": "ranges", "ranges": "1-3, 5"}`. Replies with the new files; the PDF is not touched |
| `POST` | `/api/pdfs/{id}/tools/protect` | Make an encrypted copy: `{"openPassword", "ownerPassword", "blockPrinting", "blockChanges"}`, each optional, but at least a password to open or something to block, and blocking needs an owner password that differs. Replies with the new file; needs qpdf (`501` without it) |
| `POST` | `/api/pdfs/{id}/tools/sign-draw` | Make a copy with a drawn signature: `{"page", "x", "y", "width", "image"}`, page from 1, the place as fractions of the page as shown, the image a base64 PNG. Replies with the new file |
| `POST` | `/api/pdfs/{id}/tools/sign-check` | Check the digital signatures: `{"files": [], "info": {"signatures": [{"signer", "subject", "date", "integrity", "changedAfter", "certificate"}], "empty"}}`, where `integrity` is `intact`, `altered`, `invalid` or `unknown`, `changedAfter` is `null` when it can’t be told and `certificate` is `expired` or `not-verified`. Needs `pdfsig` and `certutil` (`501` without them) |
| `POST` | `/api/pdfs/{id}/tools/sign` | Sign a copy with a certificate: `{"certificate", "password"}`, the certificate a base64 `.p12` or `.pfx`. Replies with the new file and `"info": {"signer", "date"}`. Needs `pdfsig`, `certutil` and `pk12util` (`501` without them) |
| `POST` | `/api/pdfs/{id}/tools/ocr` | Make a copy of a scanned PDF with selectable text: `{"languages"}`, any of `eng` and `spa`. Not for guests (`403`); needs Tesseract and Poppler (`501` without them). See [OCR](#ocr) |
| `POST` | `/api/pdfs/{id}/convert?to=docx` | Create a document from the PDF (a new file, the PDF is not touched) |
| `POST` | `/api/pdfs/{id}/convert?to={ext}` | The same for `xlsx`, `pptx`, `html`, `png` or `jpg`. Not for guests (`403`). Replies `{"files": [file]}`, a file of `/api/files` |
| `POST` | `/api/tools/office-to-pdf?name=a.docx` | Make a PDF from a `.docx`, `.xlsx`, `.pptx` or `.html` file. Not for guests (`403`). The body is `{}` and a line break, then the file. Replies `{"files": [file]}` with the new PDF |
| `POST` | `/api/tools/image-to-pdf?name=a.png` | The same from a `.jpg` or `.png` picture |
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
| `POST` | `/api/docs/{id}/save` | Admins only (`403`): copy the document as a file to the root of the bucket (same as for a PDF) |
| `GET` | `/api/docs/{id}/images/{name}` | An image of the document |
| `GET` | `/api/files` | List the files in other formats, newest first |
| `GET` | `/api/files/{id}` | The file, always as an attachment |
| `PATCH` | `/api/files/{id}` | Rename: `{"name"}`; the id changes with the name |
| `DELETE` | `/api/files/{id}` | Delete the file |
| `POST` | `/api/files/{id}/save` | Admins only (`403`): copy the file to the root of the bucket (same as for a PDF) |

### Client addresses

The limits “for one client” are counted by the caller’s address (its `/64` network for IPv6). It is never logged.

| Variable | Meaning |
| --- | --- |
| `CLIENT_IP_HEADER` | Header in which a proxy you trust puts the caller’s address. Empty: `X-Real-IP` on Railway (when `RAILWAY_ENVIRONMENT_NAME` is set), else the address of the connection and no header is believed |

That `X-Real-IP` holds the client’s address, and not a value the client sent, is behaviour of Railway’s proxy that nothing in this repo can check, so every per-client limit also has a limit for everyone together.

### Guest requests

`POST /api/guest` takes `multipart/form-data` and no token:

| Part | |
| --- | --- |
| `method`, `path` | The request to run, under `/api/pdfs` or `/api/docs` |
| `body` | Its body, if it has one |
| `file:<key>` | Each stored file it reads: `<id>.pdf`, `docs/<id>.json`, `docs/<id>/<picture>` |

A request that runs a tool also names it in the address, like `/api/guest?tool=compress`; a tool that guests may not use answers `403`.

A request that fails answers its own status and `{"error"}`. Otherwise the answer is `multipart/form-data`: `result` (the response), a `file:<key>` for every file made or changed, and `deleted` (a JSON array of keys). Nothing is stored, no file names or contents are logged, and the bucket is out of reach.

## Limits

- One guest request takes up to 64 MB, may hold 128 MB of files while it is worked on, and answers with at most 64 MB (`413`). Four are held at once (`503`), two of them for one client (`429`). An upload is still limited to 25 MB.
- Each guest request is worked on by a short-lived process of its own (the same binary, with an empty environment), two at a time. A request waits up to 30 seconds for a free one (`503`), and the work is stopped after another 30 seconds or past 512 MB of memory (`422`); the server carries on.
- A signed-in user’s work on the inside of a PDF (viewing, filling, editing, merging, combining, splitting, converting, checking an upload) runs in a process of its own too, with an empty environment: no database credentials, no user id, no bucket. Two run at a time, one per user. A request waits up to 30 seconds for a free one (`503`), and the work is stopped after 60 seconds or past 768 MB of memory (`422`); the server carries on. These are separate from the guests’ processes. There is no limit on how often a user asks.
- One user’s changes run one at a time and never wait for another user’s. The server holds the bodies of at most six signed-in uploads or changes at once, two for one user (`503`).
- The tools that run a program have processes of their own, apart from those above. For signed-in users two run at a time, one per user; a request waits up to 30 seconds for one (`503`) and gets the time of its tool and 30 seconds more. Guests share one, hold two requests at once (`503`), one for one client (`429`), and get at most a minute.
- One run of a program may use 512 MB of memory and write 100 MB, and LibreOffice 1 GB; for a guest, 512 MB and 64 MB. Each runs in a folder of its own under `/tmp`, which is removed afterwards, and is stopped if less than 256 MB of disk would be left.
- Transfers must keep moving, or the connection is cut. A guest’s request: never silent for 15 seconds, at least 64 KB/s on average after the first 10, and done in 5 minutes. A signed-in upload or change: the same with 32 KB/s and 10 minutes. A reply: never stuck for a minute, at least 32 KB/s, and done in 12 minutes. A proxy in front, like Railway’s, has limits of its own that this repo neither sets nor can check: look up how long yours lets an upload take.
- The server takes 512 connections at once, gives up on request headers after 10 seconds and on an idle connection after 90, and no request is read or answered for longer than 12 minutes.
- Worst-case memory is about 1.5 GB for guests (four requests of 64 MB with their replies of 64 MB, plus two processes of 512 MB) and 1.7 GB for signed-in work (six bodies of 25 MB, plus two processes of 768 MB), a little more while a reply is being collected. The tools that run programs come on top: up to about 3.5 GB for two signed-in runs of LibreOffice (768 MB for each process and 1 GB for the program) and 1 GB for a guest’s. On top of that, signed-in downloads and pages are held while they are read: their time is limited, their number only by the connection limit.
- A PDF the server writes (merge, combine, an edit) is at most 50 MB, and the files of one split at most 100 MB together (`413`). A file already past that stays readable, renamable and deletable. A split range or a combined PDF can be named only once.
- With sign-in on, each user keeps up to `USER_QUOTA_MB` (500 MB by default), counting PDFs, documents, pictures, converted files and versions. A change that needs more is refused whole (`507`), including its version in the history. Renaming and deleting always work, and nothing is deleted to make room. The check is made by the server process, so several instances sharing a database could let requests arriving at once go past it.
- Merging appends; the PDFs of a document can be moved or removed as a whole, and splitting makes single pages movable too; to rotate or copy pages, use Organize, which makes a new PDF. Bookmarks and named destinations of the added PDF are left behind (its links to its own pages keep working).
- Uploads of encrypted PDFs are refused. A PDF made by Protect is kept: it shows as protected, and can be downloaded, renamed and deleted, but the other tools can’t work on it. Only FlateDecode streams are decoded, which covers the structural streams of nearly every form.
- Pure XFA forms (no AcroForm fields) have nothing to fill. Hybrid forms get their XFA dropped on the first edit so viewers show the AcroForm values.
- The page view uses the fonts installed on your computer, so a PDF set in a font you don't have (Calibri on a Mac, for example) shows a similar font. Every character stays in its exact position, and the downloaded PDF uses the real font.
- Text inside scanned pages is an image and cannot be selected until [OCR](#ocr) adds it.
