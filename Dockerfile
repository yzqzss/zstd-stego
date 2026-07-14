FROM golang:1.26-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY *.go ./
RUN CGO_ENABLED=0 go build -o /zstd-stego .

FROM alpine:3.21
COPY --from=builder /zstd-stego /usr/local/bin/zstd-stego
ENTRYPOINT ["zstd-stego"]
CMD ["server", ":8080"]
