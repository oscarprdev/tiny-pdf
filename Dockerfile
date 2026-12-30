# Images are pinned by digest, so a build doesn't change by itself. To update
# one, take the new digest of its tag: docker buildx imagetools inspect <image>

# Build frontend
FROM node:22-alpine@sha256:83d923b3c7447fd998cbada9d918d67f64efc7375a104f4ce681f0e8cd496400 AS frontend-build
ENV NEXT_TELEMETRY_DISABLED=1
WORKDIR /app
COPY frontend/package*.json ./
RUN npm ci --no-audit --no-fund
COPY frontend .
RUN npm run build

# Build backend. Without cgo the binary needs no libc, so it runs on this image
# (musl) and on the final one (glibc).
FROM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS go
ENV CGO_ENABLED=0
WORKDIR /app
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend ./

FROM go AS backend-build
RUN go build -o /tmp/tiny-pdf .

# The programs the tools run, see backend/internal/native. Debian, because its
# Poppler can sign (it is built with NSS).
FROM debian:trixie-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979 AS tools
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates \
      libreoffice-writer-nogui libreoffice-calc-nogui libreoffice-impress-nogui libreoffice-draw-nogui \
      tesseract-ocr tesseract-ocr-eng tesseract-ocr-spa tesseract-ocr-osd \
      poppler-utils poppler-data \
      libnss3-tools \
      qpdf \
      fontconfig fonts-liberation fonts-dejavu-core fonts-crosextra-carlito fonts-crosextra-caladea fonts-noto-core \
    && fc-cache -f \
    && rm -rf /var/lib/apt/lists/*

# The Go tests, next to the real programs: docker build --target test
FROM tools AS test
COPY --from=go /usr/local/go /usr/local/go
COPY --from=go /go /go
COPY --from=go /app /app
ENV PATH=/usr/local/go/bin:$PATH GOPATH=/go GOCACHE=/tmp/go-build CGO_ENABLED=0 GOTOOLCHAIN=local
# A missing program fails the tests here, instead of skipping them.
ENV TINYPDF_REQUIRE_TOOLS=1
WORKDIR /app
CMD ["go", "test", "./..."]

# Final image
FROM tools
WORKDIR /app

# Copy backend binary
COPY --from=backend-build /tmp/tiny-pdf /app/tiny-pdf

# Copy the frontend's static export (the backend serves it)
COPY --from=frontend-build /app/out /app/dist

# Files are kept in Postgres (DATABASE_URL). This folder is only used without
# one, and the server then listens on 127.0.0.1 unless LISTEN_HOST says otherwise.
ENV DATA_DIR=/tmp/tiny-pdf-data
ENV STATIC_DIR=/app/dist
RUN mkdir -m 700 $DATA_DIR

# The server stays root on purpose: that lets it give each run of a tool a user
# of its own, with no rights.
EXPOSE 8080
CMD ["/app/tiny-pdf"]
