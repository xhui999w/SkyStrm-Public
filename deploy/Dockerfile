FROM golang:1.24-alpine AS builder
ARG TARGETARCH=amd64
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /out/skystrm ./cmd/skystrm

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
ENV TZ=Asia/Shanghai \
    SKYSTRM_LISTEN_ADDR=:9527 \
    SKYSTRM_PROXY_ADDR=:8095 \
    SKYSTRM_DATA_DIR=/app/data \
    SKYSTRM_STRM_ROOT=/app/strm
WORKDIR /app
COPY --from=builder /out/skystrm /usr/local/bin/skystrm
EXPOSE 9527 8095
VOLUME ["/app/data", "/app/strm"]
ENTRYPOINT ["/usr/local/bin/skystrm"]
