FROM --platform=$BUILDPLATFORM node:22-alpine AS webui-builder
WORKDIR /webui
RUN corepack enable && corepack prepare pnpm@10.34.7 --activate
COPY webui/package.json webui/pnpm-lock.yaml webui/.npmrc ./
RUN CI=true pnpm install --frozen-lockfile
COPY webui/ ./
RUN pnpm run build

FROM --platform=$BUILDPLATFORM golang:alpine AS builder

RUN apk add --no-cache --no-progress make git

WORKDIR /src

COPY . /src
COPY --from=webui-builder /webui/dist /src/webui/dist

ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    GOOS=$TARGETOS GOARCH=$TARGETARCH make server

FROM alpine:latest
LABEL org.opencontainers.image.licenses=Apache-2.0
ARG SOURCE_URL=https://github.com/metatube-community/metatube-sdk-go
LABEL org.opencontainers.image.source=$SOURCE_URL

RUN apk add --no-cache --no-progress ca-certificates tzdata

COPY --from=builder /src/build/metatube-server /metatube-server

ENV GIN_MODE=release
ENV PORT=8080
# Pass TOKEN at runtime.
# ENV TOKEN=""
ENV DSN=""
ENV FUSION_CONFIG=""
ENV REQUEST_TIMEOUT=""
ENV DB_MAX_IDLE_CONNS=0
ENV DB_MAX_OPEN_CONNS=0
ENV DB_PREPARED_STMT=0
ENV DB_AUTO_MIGRATE=0

EXPOSE 8080

ENTRYPOINT ["/metatube-server"]
