# Keep this version the same as in go.mod.
FROM golang:1.27.5-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/feature-flag ./cmd/feature-flag

FROM alpine:3.23
RUN adduser -D -H app && mkdir -p /app/log && chown app /app/log
WORKDIR /app
COPY --from=builder /out/feature-flag bin/feature-flag
COPY conf conf
USER app
EXPOSE 8000
ENTRYPOINT ["/app/bin/feature-flag"]
CMD ["--config_file=conf/docker.json"]
