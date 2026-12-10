# syntax=docker/dockerfile:1
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/game-platform ./cmd/api

FROM alpine:3.21
RUN adduser -D -u 10001 app \
    && mkdir -p /data/games /app/web /app/sdk
WORKDIR /app
COPY --from=build /out/game-platform /app/game-platform
COPY web /app/web
COPY sdk /app/sdk
RUN chown -R app:app /app /data
USER app
ENV PORT=8080 \
    WEB_DIR=/app/web \
    SDK_DIR=/app/sdk/javascript \
    GAME_STORAGE_DIR=/data/games
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s \
  CMD wget -qO- http://127.0.0.1:8080/internal/health >/dev/null || exit 1
ENTRYPOINT ["/app/game-platform"]
