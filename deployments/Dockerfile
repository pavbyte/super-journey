# syntax=docker/dockerfile:1.7

FROM node:22.14.0-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.27.3-alpine AS deps
WORKDIR /src
RUN apk add --no-cache git ca-certificates
COPY go.mod go.sum* ./
RUN go mod download

FROM deps AS build-migrate
COPY cmd/migrate ./cmd/migrate
RUN CGO_ENABLED=0 go build -o /out/migrate ./cmd/migrate

FROM deps AS build
COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations
RUN CGO_ENABLED=0 go build -o /out/ ./cmd/server ./cmd/ingest ./cmd/core ./cmd/acceptance ./cmd/vendorconnect

FROM alpine:3.21.3 AS migrate
RUN adduser -D -u 10001 ingestra
WORKDIR /app
COPY --from=build-migrate /out/migrate /app/migrate
COPY migrations /app/migrations
USER ingestra
ENTRYPOINT ["/app/migrate", "up"]

FROM alpine:3.21.3 AS runtime
RUN adduser -D -u 10001 ingestra && apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=build /out/ /app/
COPY --from=web /web/dist /app/web/dist
USER ingestra
EXPOSE 8080 8081
