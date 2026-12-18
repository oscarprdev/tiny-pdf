# tiny-pdf

A tiny PDF form editor. Upload PDFs, edit their form fields in the right-hand panel, watch the PDF update as you type, and download the result.

- `frontend/`: Qwik (client-rendered), no other runtime dependencies. Dark mode only.
- `backend/`: Go standard library only. Stores PDFs in a Cloudflare R2 bucket, or in `backend/data/` when R2 is not configured.

## Quick start

Requirements: Go 1.21+, Node 20+.

```sh
make run      # backend on :8080, frontend on http://localhost:5173
make sample   # optional: writes sample-form.pdf to try it with
```

`make help` lists the other targets (`test`, `build`, `start`, ...).

## Cloudflare R2

Copy `.env.example` to `.env` and fill in an R2 API token (Object Read & Write) and the bucket name. The backend loads `.env` on start and logs which storage it uses. Without it, PDFs are kept on disk.

| Variable | Meaning |
| --- | --- |
| `R2_ACCOUNT_ID` | Cloudflare account id (builds the default endpoint) |
| `R2_ACCESS_KEY_ID`, `R2_SECRET_ACCESS_KEY` | R2 API token credentials |
| `R2_BUCKET` | Bucket name |
| `R2_ENDPOINT` | Optional endpoint override, any S3-compatible URL |
| `PORT` | Backend port, default `8080` |

## How it works

1. An upload is stored as `<timestamp>-<name>.pdf`.
2. The backend parses the PDF (classic or compressed cross-reference tables, object streams) and returns its AcroForm fields: text, checkbox, radio and choice.
3. Each edit in the form is debounced (300 ms) and sent as `{"field": "value"}`. The backend writes the new values as an **incremental update** (the original bytes stay untouched), with fresh appearance streams so every viewer shows the values. It saves the file to storage and the preview reloads.
4. Download serves the stored, already updated file.

## API

| Method | Path | |
| --- | --- | --- |
| `GET` | `/api/pdfs` | List PDFs, newest first |
| `POST` | `/api/pdfs?name=file.pdf` | Upload (raw PDF body, max 25 MB) |
| `GET` | `/api/pdfs/{id}` | PDF bytes (`?download=1` for an attachment) |
| `DELETE` | `/api/pdfs/{id}` | Delete |
| `GET` | `/api/pdfs/{id}/fields` | Form fields |
| `PUT` | `/api/pdfs/{id}/fields` | Apply `{"name": "value"}` and save |

## Limits

- Encrypted PDFs are rejected. Only FlateDecode streams are decoded, which covers the structural streams of nearly every form.
- Pure XFA forms (no AcroForm fields) show no fields. Hybrid forms get their XFA dropped on the first edit so viewers show the AcroForm values.
- The browser PDF viewer goes back to page 1 when the preview reloads.
