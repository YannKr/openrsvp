# Stage 1: Build frontend
# The files are the same for every architecture, so build them once, on the
# machine's own. Under emulation, Vite once hung and held up a release.
FROM --platform=$BUILDPLATFORM node:26-alpine AS frontend
WORKDIR /app/web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# Stage 2: Build Go binary
# Use Go 1.27.5 (or newer) to pick up patched std-lib (html/template XSS
# escaper bypass, net/mail quadratic concat, net/http2 frame infinite loop,
# net/http MaxBytesReader header race, encoding/json and mime/multipart memory
# use).
# go.mod's go directive expresses minimum source compatibility, not the
# toolchain we build with.
# Pin the patch version, and keep it equal to the toolchain directive in
# go.mod. If the two differ, the build downloads that toolchain once per
# architecture under emulation, and the multi-arch release build becomes many
# times slower. Keep this version in step with the govulncheck pin in
# .github/workflows/ci.yml.
FROM golang:1.27.5-alpine AS backend
RUN apk add --no-cache gcc musl-dev
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# Embed frontend build into Go binary
RUN rm -rf internal/server/frontend && \
    mkdir -p internal/server/frontend && \
    cp -r /app/web/build/* internal/server/frontend/ 2>/dev/null || true
COPY --from=frontend /app/web/build ./internal/server/frontend/
RUN CGO_ENABLED=1 GOOS=linux go build -ldflags="-s -w" -o /openrsvp ./cmd/openrsvp

# Stage 3: Final image
FROM alpine:3.24
RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -S openrsvp && adduser -S openrsvp -G openrsvp
COPY --from=backend /openrsvp /usr/local/bin/openrsvp
RUN mkdir -p /data /data/uploads && chown -R openrsvp:openrsvp /data
USER openrsvp
ENV DB_DSN=/data/openrsvp.db
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD wget --no-verbose --tries=1 --spider http://localhost:8080/health || exit 1
ENTRYPOINT ["openrsvp"]
