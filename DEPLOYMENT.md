# Deployment Guide

Tiny-pdf can be deployed to Railway with both backend and frontend running together.

## Railway Deployment (Recommended)

### Setup

1. **Push to GitHub** (if not already):
   ```bash
   git push origin main
   ```

2. **Create a Railway project**:
   - Go to [railway.app](https://railway.app)
   - Click "New Project" → "Deploy from GitHub repo"
   - Select your `tiny-pdf` repository
   - Railway will auto-detect the Dockerfile and build both backend and frontend

3. **Configure environment variables** in Railway dashboard:

   **For local storage** (default, ephemeral):
   - No extra vars needed. PDFs will be stored in `/tmp/tiny-pdf-data` (lost on redeploy)

   **For the my-r2-bucket service** (persistent, recommended):
   - `BUCKET_URL`: `https://my-r2-bucket-production.up.railway.app`
   - `BUCKET_API_KEY`: one of the service's `API_KEYS`
   - `BUCKET_FOLDER` (optional): folder for tiny-pdf's files, default `tiny-pdf`

   **For Cloudflare R2 directly** (persistent):
   - `R2_ACCOUNT_ID`: Your Cloudflare account ID
   - `R2_ACCESS_KEY_ID`: R2 API access key
   - `R2_SECRET_ACCESS_KEY`: R2 API secret
   - `R2_BUCKET`: Name of your R2 bucket
   - `R2_ENDPOINT` (optional): Custom R2 endpoint

4. **Deploy**:
   - Railway auto-deploys on every push to `main`
   - Watch the logs in the Railway dashboard

### Sign-in

Set `AUTH_URL=https://tiny-auth-manager.vercel.app` (and `AUTH_APP_ID=tiny-pdf` if the slug differs) in Railway. Register the app in Auth Manager with `https://tiny-pdf-production.up.railway.app` as an origin. Add `DEMO_EMAIL` and `DEMO_PASSWORD` (the account from `pnpm db:seed-demo` in Auth Manager) to show a “Try demo” toast on the sign-in page. Without `AUTH_URL` the API is open to everyone.

### Environment Setup

Get your R2 credentials:
1. Log into Cloudflare dashboard
2. Go to R2 → API Tokens → Create API token
3. Copy the credentials into Railway's env vars

## Local Build & Run

```bash
# Build everything
docker build -t tiny-pdf .

# Run locally
docker run -p 8080:8080 \
  -e R2_ACCOUNT_ID=your_account_id \
  -e R2_ACCESS_KEY_ID=your_access_key \
  -e R2_SECRET_ACCESS_KEY=your_secret \
  -e R2_BUCKET=your_bucket \
  tiny-pdf

# Or with local storage (no R2):
docker run -p 8080:8080 tiny-pdf
```

Then open http://localhost:8080

## Traditional VPS Deployment

```bash
# Build
docker build -t tiny-pdf .

# Push to registry (e.g., Docker Hub)
docker push yourusername/tiny-pdf:latest

# On your VPS, pull and run
docker run -d \
  -p 80:8080 \
  -e R2_ACCOUNT_ID=... \
  yourusername/tiny-pdf:latest
```

## Notes

- The frontend is built into the Docker image at `/app/dist`
- The backend serves both `/api/*` endpoints and static files from `/app/dist`
- Storage defaults to local disk (`/tmp/tiny-pdf-data`), which is ephemeral on Railway
- For production, configure the my-r2-bucket service, R2, or mount a persistent volume
- The app listens on port 8080 (configurable via `PORT` env var)
