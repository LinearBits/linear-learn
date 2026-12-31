# syntax=docker/dockerfile:1.7
# Standalone Linear Learn backend image (independent scope deployment).
# Build from the parent workspace root containing linear-bits/ and linear-learn/:
#   docker build -f linear-learn/backend/Dockerfile -t linear-learn-backend .

FROM golang:1.26.11-bookworm AS backend-build
ENV GOWORK=off CGO_ENABLED=0
WORKDIR /src

COPY linear-bits/backend/shared/go.* ./linear-bits/backend/shared/
COPY linear-bits/backend/realtime/go.* ./linear-bits/backend/realtime/
COPY linear-learn/backend/go.* ./linear-learn/backend/
COPY linear-learn/extensions/study-journal/backend/go.* ./linear-learn/extensions/study-journal/backend/
COPY linear-bits/backend/shared ./linear-bits/backend/shared
COPY linear-bits/backend/realtime ./linear-bits/backend/realtime
COPY linear-learn/extensions/study-journal/backend ./linear-learn/extensions/study-journal/backend
RUN --mount=type=cache,target=/go/pkg/mod \
    cd /src/linear-learn/backend && go mod download

COPY linear-learn ./linear-learn
WORKDIR /src/linear-learn/backend
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags="-s -w" -o /out/learn-server ./cmd/server && \
    go build -trimpath -ldflags="-s -w" -o /out/learn-migrate ./cmd/migrate

FROM debian:bookworm-slim AS runtime
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates tzdata && \
    rm -rf /var/lib/apt/lists/* && \
    addgroup --system --gid 1001 linearlearn && \
    adduser --system --uid 1001 --gid 1001 linearlearn
WORKDIR /app
COPY --from=backend-build /out/learn-server /usr/local/bin/learn-server
COPY --from=backend-build /out/learn-migrate /usr/local/bin/learn-migrate
ENV PORT=8070
USER linearlearn
EXPOSE 8070
HEALTHCHECK --interval=15s --timeout=5s --retries=5 --start-period=10s \
  CMD ["bash", "-c", "exec 3<>/dev/tcp/127.0.0.1/${PORT:-8070} && printf 'GET /healthz HTTP/1.0\\r\\nHost: localhost\\r\\n\\r\\n' >&3 && head -n1 <&3 | grep -q ' 200 '"]
ENTRYPOINT ["/usr/local/bin/learn-server"]
