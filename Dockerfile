# syntax=docker/dockerfile:1.7
# Copyright 2026 doguhanniltextra
# SPDX-License-Identifier: Apache-2.0

FROM node:20-alpine AS ui-build
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --ignore-scripts
COPY web/ ./
RUN npm run build

FROM golang:1.23-alpine AS go-build
RUN apk add --no-cache ca-certificates
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=ui-build /src/internal/ui/dist ./internal/ui/dist
ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_DATE=unknown
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath \
    -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.buildDate=${BUILD_DATE}" \
    -o /out/equilens ./cmd/equilens

FROM scratch
COPY --from=go-build /out/equilens /equilens
COPY --from=go-build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY LICENSE NOTICE THIRD_PARTY_LICENSES /
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/equilens"]
CMD ["--help"]
