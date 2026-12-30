# Deployment Guide

Tiny-pdf deploys to Railway as one service: the Go backend serves the API and the built frontend. It needs a Postgres database and sign-in to be reachable.

## Before you deploy this version

A server without both `AUTH_URL` and `DATABASE_URL` listens on `127.0.0.1` only, so the deployment can't be reached. Add the database and both variables **before** this version goes out.

Files stored by earlier versions (in the bucket, in R2 or on disk) are not moved into the database and no longer show in the app. They are not deleted. See “Files stored by earlier versions” in the README.

The shared demo account is gone from the app, but it may still exist in Auth Manager, and sessions already handed out keep working until they are revoked. If you had it enabled: delete or ban the demo user in Auth Manager and revoke its sessions, delete its stored files, and remove `DEMO_EMAIL` and `DEMO_PASSWORD` from the service variables.

## Railway

1. **Create the project**: “New Project” → “Deploy from GitHub repo” → your `tiny-pdf` repository. `railway.json` tells Railway to build the Dockerfile.

2. **Add Postgres** to the project (“New” → “Database” → “PostgreSQL”).

3. **Set the variables** on the tiny-pdf service:

   | Variable | Value |
   | --- | --- |
   | `DATABASE_URL` | `${{Postgres.DATABASE_URL}}` (a reference to the database service) |
   | `AUTH_URL` | `https://tiny-auth-manager.vercel.app` |
   | `AUTH_APP_ID` | Only if the slug is not `tiny-pdf` |
   | `BUCKET_URL`, `BUCKET_API_KEY` | Optional, for the admin's Save to the bucket |

   The driver asks for SSL (`sslmode=require`). If the database refuses it, the log says so at start; add `?sslmode=disable` to the URL for a server without SSL.

   Remove `BUCKET_FOLDER` and any `R2_*` variables: they are no longer read.

4. **Set up Auth Manager**: register the app with `https://tiny-pdf-production.up.railway.app` as an origin. For admins, define a role called `admin` for tiny-pdf (under **Roles**) and give it to your user's membership.

5. **Deploy**. Whether a push to `main` deploys by itself is a setting of the Railway service that nothing in this repo sets: check it there. The log should say `listening on :8080 (storage postgres)`. If it says `local development mode`, a variable is missing.

On Railway the per-client limits take the client’s address from `X-Real-IP`, with nothing to set. That Railway’s proxy puts the right address there is its behaviour, which nothing in this repo can check. See “Client addresses” in the README.

## What the image needs

The [Dockerfile](Dockerfile) builds the whole service. Its last stage is Debian (`trixie-slim`), for a Poppler that is built with NSS and so can sign, and holds:

| Packages | For |
| --- | --- |
| `libreoffice-{writer,calc,impress,draw}-nogui` | PDF to PowerPoint, Office and HTML files to PDF |
| `tesseract-ocr` with `-eng`, `-spa`, `-osd` | OCR in English and Spanish |
| `poppler-utils`, `poppler-data` | Pictures of pages, OCR, signatures |
| `libnss3-tools` | Certificates for signing |
| `qpdf` | Compress, Protect |
| `fontconfig` and the Liberation, DejaVu, Carlito, Caladea and Noto fonts | What LibreOffice and Poppler draw text with |

A new OCR language needs its package here and its code in `backend/internal/api/ocr.go` and the OCR panel.

Give it memory for the worst case you expect: see “Limits” in the README. Each program runs in a folder under `/tmp`, which needs more than 256 MB free.

### Why the server runs as root

The files the tools read come from anyone, and LibreOffice, Poppler and the others are large programs. As root, the server gives every run of one a user of its own (an id from 20000 to 59999) with no rights: the server’s files and processes, and those of other runs, are closed to it. That takes the right to change owners and users, which a container has unless it was taken away. There is no `USER` line in the Dockerfile on purpose.

### What the sandbox relies on

On Linux (amd64 or arm64), see `backend/internal/native`:

- **seccomp**, always: it closes the network and the parts of the kernel no tool needs.
- **A user of its own** (the server is root) **or Landlock** (kernel 5.19 or later), at least one, and both where possible: Landlock lets a run open only the system’s programs and its own folder.
- **Limits** on time, memory, processes and output, watched by a process beside the tool.

At start the server tries the sandbox. Where it can’t be made it logs `the tools that need a program are off: …`, runs none of them, and the rest of the app works; `GET /api/health` then lists those tools as not available. Whether a hosting platform allows all of this has to be checked there, with that log line and that answer.

## Local build and run with Docker

With a database and sign-in:

```bash
docker build -t tiny-pdf .
docker run -p 8080:8080 \
  -e DATABASE_URL='postgres://user:password@host:5432/tinypdf?sslmode=disable' \
  -e AUTH_URL=https://tiny-auth-manager.vercel.app \
  tiny-pdf
```

Without them the server only listens inside the container, so ask it to listen on every interface. **Anyone who can reach the port can then use it without signing in**, and files are lost with the container:

```bash
docker run -p 127.0.0.1:8080:8080 -e LISTEN_HOST=0.0.0.0 tiny-pdf
```

Then open http://localhost:8080

## Notes

- The frontend is built into the image at `/app/dist`; the backend serves it next to `/api`.
- The app listens on port 8080 (`PORT`).
- Every file and every version of it is a row in `tinypdf_files`, so watch the database size.
