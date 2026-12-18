# syntax=docker/dockerfile:1
# GBackup dashboard (Next.js). Talks to the hub over the compose network and
# verifies it with the hub CA exported to the shared /certs volume.
FROM node:24-alpine AS build
WORKDIR /app
RUN npm install -g pnpm
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
ARG GBACKUP_HUB_URL=https://hub:8443
ENV GBACKUP_HUB_URL=${GBACKUP_HUB_URL}
# Build stamp shown in the dashboard footer so stale browsers are obvious.
ARG GBUILD_SHA=dev
ENV NEXT_PUBLIC_BUILD_SHA=${GBUILD_SHA}
RUN pnpm build

FROM node:24-alpine
WORKDIR /app
ENV NODE_ENV=production \
    GBACKUP_HUB_URL=https://hub:8443 \
    NODE_EXTRA_CA_CERTS=/certs/hub-ca.crt
COPY --from=build /app ./
COPY docker/web-entrypoint.sh /usr/local/bin/web-entrypoint.sh
RUN chmod +x /usr/local/bin/web-entrypoint.sh
EXPOSE 3000
ENTRYPOINT ["/usr/local/bin/web-entrypoint.sh"]
