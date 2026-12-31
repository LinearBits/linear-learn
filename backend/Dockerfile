# syntax=docker/dockerfile:1.7

FROM golang:1.26-bookworm AS backend-build
WORKDIR /src
COPY linear-bits/backend/shared ./linear-bits/backend/shared
COPY linear-bits/backend/realtime ./linear-bits/backend/realtime
COPY linear-learn ./linear-learn
WORKDIR /src/linear-learn/backend
RUN GOWORK=off go build -trimpath -ldflags="-s -w" -o /out/learn-server ./cmd/server && \
    GOWORK=off go build -trimpath -ldflags="-s -w" -o /out/learn-migrate ./cmd/migrate

FROM debian:bookworm-slim AS runtime
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates tzdata && \
    rm -rf /var/lib/apt/lists/* && \
    addgroup --system --gid 1001 linearlearn && \
    adduser --system --uid 1001 --gid 1001 linearlearn
WORKDIR /app
COPY --from=backend-build /out/learn-server /usr/local/bin/learn-server
COPY --from=backend-build /out/learn-migrate /usr/local/bin/learn-migrate
USER linearlearn
EXPOSE 8070
ENTRYPOINT ["/usr/local/bin/learn-server"]
