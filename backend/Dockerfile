FROM golang:1.27-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal

RUN go build -o /out/api ./cmd/api

FROM alpine:3.20

RUN apk add --no-cache wget

COPY --from=builder /out/api /api

EXPOSE 8080

ENTRYPOINT ["/api"]
