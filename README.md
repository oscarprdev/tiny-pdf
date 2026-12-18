# tiny-pdf

A tiny PDF form editor: upload PDFs, edit their form fields in a side panel, see the PDF update live, download it.

- `frontend/` Qwik (no extra libraries)
- `backend/` Go standard library only, stores PDFs in a Cloudflare R2 bucket (or a local folder when R2 is not configured)
