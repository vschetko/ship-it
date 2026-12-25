# syntax=docker/dockerfile:1

# 1. Frontend build
FROM node:24-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-fund --no-audit
COPY web/ ./
RUN npm run build

# 2. Server build, with the frontend embedded (server/internal/webui)
FROM golang:1.27.5-alpine AS server
WORKDIR /src
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
COPY --from=web /web/dist ./internal/webui/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

# 3. Runtime: static binary on distroless, as a non-root user
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=server /out/server /server
# The made-up sample levels (spec 0005 item 2). Real levels arrive encrypted on day 9.
COPY levels/samples /levels
ENV LEVELS_DIR=/levels
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/server"]
