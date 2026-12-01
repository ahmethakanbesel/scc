# syntax=docker/dockerfile:1
# The Vue app, built with Bun and served by Caddy, which also forwards /api to the api service.

FROM oven/bun:1.4.5-alpine AS build
WORKDIR /web
COPY web/package.json web/bun.lock ./
RUN bun install --frozen-lockfile
COPY web/ ./
RUN bun run build

FROM caddy:2.11.9-alpine
COPY build/Caddyfile /etc/caddy/Caddyfile
COPY --from=build /web/dist /srv
EXPOSE 8080
