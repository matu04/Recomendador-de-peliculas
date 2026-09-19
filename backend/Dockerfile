FROM golang:1.27-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal

RUN go build -o /out/api ./cmd/api
RUN go build -o /out/worker ./cmd/worker
RUN go build -o /out/fakeproviders ./cmd/fakeproviders

FROM alpine:3.20 AS api

RUN apk add --no-cache wget

COPY --from=builder /out/api /api

EXPOSE 8080

ENTRYPOINT ["/api"]

FROM alpine:3.20 AS worker

COPY --from=builder /out/worker /worker

ENTRYPOINT ["/worker"]

# Solo para pruebas: imita a Groq y a TMDB (ver docker-compose.fake.yml).
FROM alpine:3.20 AS fakeproviders

COPY --from=builder /out/fakeproviders /fakeproviders

EXPOSE 9090

ENTRYPOINT ["/fakeproviders"]
