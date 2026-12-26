FROM --platform=$BUILDPLATFORM node:24-alpine AS web
WORKDIR /app/web
RUN npm install -g pnpm@11.25.0
COPY web/package.json web/pnpm-lock.yaml ./
RUN pnpm install --ignore-scripts --frozen-lockfile
COPY web ./
COPY src /app/src
COPY public/images /app/public/images
COPY public/favicon.ico /app/public/favicon.ico
RUN mkdir -p ../static && node build.mjs

FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY *.go sqlite.sql ./
COPY static/index.html ./static/
COPY --from=web /app/static/ ./static/
ARG TARGETOS TARGETARCH
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /umami-lite .

# SQLite spills large GROUP BY sorts to disk.
RUN mkdir -p /runtime/tmp && chmod 0700 /runtime/tmp

FROM scratch
COPY --from=build --chown=65532:65532 /runtime/ /
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /umami-lite /umami-lite
USER 65532:65532
ENV LISTEN_ADDR=:3000
EXPOSE 3000
ENTRYPOINT ["/umami-lite"]
