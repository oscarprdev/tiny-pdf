# Build frontend
FROM node:22-alpine AS frontend-build
ENV NEXT_TELEMETRY_DISABLED=1
WORKDIR /app
COPY frontend/package*.json ./
RUN npm ci --no-audit --no-fund
COPY frontend .
RUN npm run build

# Build backend
FROM golang:1.27.5-alpine AS backend-build
RUN apk add --no-cache build-base
WORKDIR /app
COPY backend ./
RUN CGO_ENABLED=1 GOOS=linux GOARCH=amd64 go build -ldflags=-linkmode=external -o /tmp/tiny-pdf .

# Final image
FROM alpine:latest
RUN apk add --no-cache ca-certificates
WORKDIR /app

# Copy backend binary
COPY --from=backend-build /tmp/tiny-pdf /app/tiny-pdf

# Copy the frontend's static export (the backend serves it)
COPY --from=frontend-build /app/out /app/dist

# Files are kept in Postgres (DATABASE_URL). This folder is only used without
# one, and the server then listens on 127.0.0.1 unless LISTEN_HOST says otherwise.
ENV DATA_DIR=/tmp/tiny-pdf-data
ENV STATIC_DIR=/app/dist
RUN mkdir -p $DATA_DIR

EXPOSE 8080
CMD ["/app/tiny-pdf"]
