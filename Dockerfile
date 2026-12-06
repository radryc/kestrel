# syntax=docker/dockerfile:1

FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY --from=web /src/internal/web/dist ./internal/web/dist
ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_TIME=unknown
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w \
      -X github.com/radryc/kestrel/internal/buildinfo.Version=${VERSION} \
      -X github.com/radryc/kestrel/internal/buildinfo.Commit=${COMMIT} \
      -X github.com/radryc/kestrel/internal/buildinfo.BuildTime=${BUILD_TIME}" \
    -o /out/kestrel ./cmd/kestrel

FROM alpine:3.21
RUN apk add --no-cache ca-certificates && \
    addgroup -S kestrel && adduser -S -G kestrel kestrel && \
    mkdir -p /data && chown kestrel:kestrel /data
COPY --from=build /out/kestrel /usr/local/bin/kestrel
USER kestrel
WORKDIR /data
ENV KESTREL_LISTEN=:8080
ENV KESTREL_DB=/data/kestrel.db
EXPOSE 8080
VOLUME ["/data"]
ENTRYPOINT ["/usr/local/bin/kestrel"]
