FROM docker.io/library/golang:1.27-alpine AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY internal internal
COPY sdk sdk
COPY cmd cmd
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/adapter ./cmd/adapter && CGO_ENABLED=0 go build -trimpath ./internal/...

FROM docker.io/library/node:26-alpine AS front
WORKDIR /web
RUN npm install --global pnpm@12.29.0
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY web ./
RUN pnpm build

FROM backend AS builder
COPY main.go .
COPY --from=front /web/dist web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server .

FROM docker.io/library/alpine:3.23
WORKDIR /app
RUN adduser -D -u 10001 unipush && mkdir data && chown unipush data && test -e /etc/ssl/certs/ca-certificates.crt
COPY --from=builder /out bin/
COPY plugins plugins/
USER 10001
EXPOSE 8080
ENTRYPOINT ["/app/bin/server"]
