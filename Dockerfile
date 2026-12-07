FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/equilens ./cmd/equilens

FROM scratch
COPY --from=build /out/equilens /equilens
USER 65532:65532
ENTRYPOINT ["/equilens"]
CMD ["--help"]
