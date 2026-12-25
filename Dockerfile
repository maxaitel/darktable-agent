FROM debian:trixie-slim AS engine
RUN apt-get -o Acquire::Retries=3 update && apt-get install -y --no-install-recommends \
    build-essential ca-certificates cmake gettext git intltool ninja-build pkg-config \
    libarchive-dev libavif-dev libcurl4-openssl-dev libexiv2-dev libgtk-3-dev \
    libheif-dev libjpeg-dev libjson-glib-dev libjxl-dev liblcms2-dev liblensfun-dev \
    libopenexr-dev libopenjp2-7-dev libpng-dev libpotrace-dev libpugixml-dev \
    librsvg2-dev libsqlite3-dev libtiff-dev libwebp-dev libxml2-dev xsltproc zlib1g-dev \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /src
COPY scripts/build-engine scripts/lens-data scripts/collect-notices scripts/
RUN ./scripts/build-engine --fetch-only
COPY engine/ engine/
ARG DT_JOBS=6
RUN DT_PORTABLE=1 DT_CODECS=1 ./scripts/build-engine && \
    cmake --install .build/engine --prefix /opt/darktable --strip && \
    cp engine/LICENSE /opt/darktable/ && \
    scripts/collect-notices engine /opt/darktable/licenses

FROM node:22-trixie-slim AS codex
ARG CODEX_VERSION=0.173.0
RUN npm install --prefix /opt/codex --no-audit --no-fund @openai/codex@${CODEX_VERSION} && \
    /opt/codex/node_modules/.bin/codex --version

FROM node:24-trixie-slim AS frontend
WORKDIR /app/ui
RUN npm install -g --no-audit --no-fund pnpm@11.9.0
COPY cmd/dt-web/ui/package.json cmd/dt-web/ui/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY cmd/dt-web/static/client.js /app/static/client.js
COPY UI-NOTICES.md /UI-NOTICES.md
COPY cmd/dt-web/ui/ ./
RUN pnpm build

FROM golang:1.25-trixie AS modules
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY scripts/collect-notices scripts/
COPY THIRD-PARTY.md /notices/THIRD-PARTY.md
COPY internal/portfolio/ internal/portfolio/
FROM modules AS gatebuild
COPY cmd/dt-gate/ cmd/dt-gate/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /bin/dt-gate ./cmd/dt-gate && \
    CGO_ENABLED=0 scripts/collect-notices go /notices ./cmd/dt-gate

FROM debian:trixie-slim AS gateway
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl && rm -rf /var/lib/apt/lists/*
COPY --from=gatebuild /notices/ /usr/share/doc/dt-gate/
COPY --from=gatebuild /bin/dt-gate /usr/local/bin/dt-gate
USER 65534:65534
CMD ["dt-gate"]

FROM modules AS go
COPY *.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /bin/dt .
COPY cmd/dt-web/*.go cmd/dt-web/
COPY cmd/dt-web/static/ cmd/dt-web/static/
COPY --from=frontend /app/static/app/ cmd/dt-web/static/app/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -tags webui -o /bin/dt-web ./cmd/dt-web && \
    CGO_ENABLED=0 scripts/collect-notices go /notices . ./cmd/dt-web

FROM debian:trixie-slim AS base
RUN apt-get -o Acquire::Retries=3 update && apt-get install -y --no-install-recommends \
    bash bubblewrap ca-certificates coreutils curl diffutils ffmpeg file fonts-dejavu-core git \
    libarchive13t64 libavif16 libexiv2-28 libexiv2-data libgomp1 libgtk-3-0t64 \
    libheif1 libheif-plugin-libde265 libjpeg62-turbo libjson-glib-1.0-0 libjxl0.11 \
    liblcms2-2 liblensfun1 liblensfun-data-v1 libopenexr-3-1-30 libopenjp2-7 \
    libpng16-16t64 libpotrace0 libpugixml1v5 librsvg2-2 libsqlite3-0 libtiff6 \
    libwebpmux3 libxml2-utils nodejs python3 python3-pil python3-numpy python3-scipy ripgrep \
    && rm -rf /var/lib/apt/lists/*
ENV PATH="/opt/darktable/bin:/opt/codex/node_modules/.bin:${PATH}" \
    HOME=/home/editor CODEX_HOME=/home/editor/.codex DT_HOME=/catalog
RUN useradd --create-home --uid 1000 editor && \
    install -d -m 0755 /etc/codex && \
    install -d -m 0700 -o editor -g editor "$CODEX_HOME" "$DT_HOME" /work

FROM base AS runtime
ENV DT_WEB_ADDR=:8080
COPY --from=codex /opt/codex/ /opt/codex/
COPY --from=engine /opt/darktable/ /opt/darktable/
COPY --from=go /notices/ /opt/darktable/licenses/
COPY --from=go /bin/dt /opt/darktable/bin/dt
USER editor
WORKDIR /work
RUN export DT_HOME=/tmp/dt-test && dt export_formats >/dev/null && dt stop && rm -rf "$DT_HOME"
COPY --chmod=0644 container/config.toml /etc/codex/config.toml
COPY --from=go /bin/dt-web /usr/local/bin/dt-web
EXPOSE 8080
CMD ["dt-web"]
