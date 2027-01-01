# Deployment Guide

Tiny-pdf deploys to Railway as one service: the Go backend serves the API and the built frontend. It needs a Postgres database and sign-in to be reachable.

## Before you deploy this version

**Deploy Auth Manager with account deletion first** (its `/api/auth/account-deletion` endpoints). Against an older one, **Delete my account** says that accounts can’t be deleted yet and deletes nothing. No variable is new: `AUTH_URL` and `AUTH_APP_ID` are enough, and the page’s origin must be registered in Auth Manager, as for signing in.

A server without both `AUTH_URL` and `DATABASE_URL` listens on `127.0.0.1` only, so the deployment can't be reached. Add the database and both variables **before** this version goes out.

Files stored by earlier versions (in the bucket, in R2 or on disk) are not moved into the database and no longer show in the app. They are not deleted. See “Files stored by earlier versions” in the README.

The shared demo account is gone from the app, but it may still exist in Auth Manager, and sessions already handed out keep working until they are revoked. If you had it enabled: delete or ban the demo user in Auth Manager and revoke its sessions, delete its stored files, and remove `DEMO_EMAIL` and `DEMO_PASSWORD` from the service variables.

## Railway

1. **Create the project**: “New Project” → “Deploy from GitHub repo” → your `tiny-pdf` repository. Railway builds the Dockerfile.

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

5. **Deploy**. Railway deploys on every push to `main`. The log should say `listening on :8080 (storage postgres)`. If it says `local development mode`, a variable is missing.

Railway’s proxy gives the client’s address in `X-Real-IP`, which the per-client limits use with nothing to set. See “Client addresses” in the README.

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
