# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS builder
ARG TARGETOS=linux
ARG TARGETARCH=amd64

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/extrasdb-indexer ./cmd/extrasdb-indexer

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app

COPY --from=builder /out/extrasdb-indexer /usr/local/bin/extrasdb-indexer
COPY example.config.yaml /app/example.config.yaml
COPY shows.example.yaml /app/shows.example.yaml

VOLUME ["/data"]
ENV EXTRASDB_INDEXER_DB_PATH=/data/indexer.db

ENTRYPOINT ["/usr/local/bin/extrasdb-indexer"]
CMD ["--config", "/app/example.config.yaml", "serve"]
