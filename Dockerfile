# Build: a static Go binary (the SQLite driver is pure Go, so no CGO).
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/stackwatch ./cmd/stackwatch \
 && mkdir -p /out/data

# Run: distroless, non-root, nothing but the binary and CA certificates.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/stackwatch /stackwatch
# The data directory must belong to the nonroot user, or a fresh Docker
# volume (created root-owned) cannot hold the database.
COPY --from=build --chown=65532:65532 /out/data /data
ENV STACKWATCH_ADDR=:8080 \
    STACKWATCH_DB=/data/stackwatch.db
VOLUME ["/data"]
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/stackwatch"]
CMD ["serve"]
