# syntax=docker/dockerfile:1
ARG NODE_VERSION=24.11.1
ARG NGINX_VERSION=1.31.10
# nginx.org publishes only PGP signatures; this digest pins the 1.31.10 tarball.
ARG NGINX_TARBALL_SHA256=a9b690957fca84abdae8a9b52d66b1bb459282d7f01fe4b94b498ed8e977bdb3
# google/ngx_brotli master as of 2026-10-22; only the static module is built (see docs/performance/frontend-optimizations.md).
ARG NGX_BROTLI_COMMIT=53e0fb55f250f48fe80c0ddbf6c0f7103cdbaae1

FROM node:${NODE_VERSION}-alpine AS build
WORKDIR /src
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
RUN npm run build && node scripts/precompress.mjs dist

# Builds ngx_http_brotli_static_module against the exact nginx version of the runtime image.
FROM nginx:${NGINX_VERSION}-alpine AS brotli
ARG NGX_BROTLI_COMMIT
ARG NGINX_TARBALL_SHA256
RUN apk add --no-cache build-base git pcre2-dev zlib-dev openssl-dev
WORKDIR /build
RUN wget -q "https://nginx.org/download/nginx-${NGINX_VERSION}.tar.gz" && echo "${NGINX_TARBALL_SHA256}  nginx-${NGINX_VERSION}.tar.gz" | sha256sum -c - && tar -xzf "nginx-${NGINX_VERSION}.tar.gz" && \
    git init -q ngx_brotli && git -C ngx_brotli fetch -q --depth 1 https://github.com/google/ngx_brotli "${NGX_BROTLI_COMMIT}" && \
    git -C ngx_brotli checkout -q FETCH_HEAD
WORKDIR /build/nginx-${NGINX_VERSION}
RUN ./configure --with-compat --add-dynamic-module=/build/ngx_brotli/static && make modules

FROM nginx:${NGINX_VERSION}-alpine AS web
RUN apk upgrade --no-cache
COPY --from=brotli /build/nginx-*/objs/ngx_http_brotli_static_module.so /usr/lib/nginx/modules/
COPY nginx.conf /etc/nginx/nginx.conf
COPY security-headers.conf /etc/nginx/security-headers.conf
COPY --chmod=0755 docker-entrypoint.sh /usr/local/bin/clearml-web-entrypoint
COPY --from=build --chown=65532:65532 /src/dist /usr/share/nginx/html
RUN mkdir -p /tmp/client_temp /tmp/proxy_temp /tmp/fastcgi_temp /tmp/uwsgi_temp /tmp/scgi_temp && \
    chown -R 65532:65532 /tmp/client_temp /tmp/proxy_temp /tmp/fastcgi_temp /tmp/uwsgi_temp /tmp/scgi_temp
USER 65532:65532
EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=5s --retries=5 CMD ["wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8080/healthz"]
ENTRYPOINT ["/usr/local/bin/clearml-web-entrypoint"]
