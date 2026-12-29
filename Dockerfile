FROM golang:1.27-alpine AS builder
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
ARG GIT_COMMIT=unknown
ARG BUILD_TIME=unknown
# Pure Go throughout, so the same file builds on a PC and on a Raspberry Pi.
RUN CGO_ENABLED=0 go build \
      -ldflags="-s -w \
        -X github.com/Missions21-Ecosystems/joseph/internal/build.Version=${VERSION} \
        -X github.com/Missions21-Ecosystems/joseph/internal/build.GitCommit=${GIT_COMMIT} \
        -X github.com/Missions21-Ecosystems/joseph/internal/build.BuildTime=${BUILD_TIME}" \
      -o /josephd ./cmd/josephd

FROM alpine:3.23
RUN addgroup -S joseph && adduser -S joseph -G joseph && mkdir /data && chown joseph:joseph /data
WORKDIR /app
COPY --from=builder /josephd /app/josephd
USER joseph
EXPOSE 10031
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://localhost:10031/health || exit 1
ENTRYPOINT ["/app/josephd"]
