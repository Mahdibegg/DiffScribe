FROM golang:1.22 AS builder

WORKDIR /src

# Keep module downloads in their own layer so source edits reuse the cache.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/gmd-bot ./cmd/gmd-bot

FROM gcr.io/distroless/static-debian13:nonroot

COPY --from=builder /out/gmd-bot /gmd-bot

ENTRYPOINT ["/gmd-bot"]
