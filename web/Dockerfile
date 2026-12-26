# syntax=docker/dockerfile:1

# ---- Build stage ----
FROM node:22-alpine AS build

WORKDIR /web
COPY package.json package-lock.json ./
RUN npm ci --ignore-scripts
COPY . .
RUN npm run build

# ---- Runtime stage: static files + reverse proxy to the API ----
FROM nginx:1.27-alpine

# The official image renders /etc/nginx/templates/*.template with envsubst at
# start-up, so the upstream is configurable without rebuilding.
ENV AHOY_UPSTREAM=http://ahoy-server:8080
COPY nginx.conf.template /etc/nginx/templates/default.conf.template
COPY --from=build /web/dist /usr/share/nginx/html

EXPOSE 80
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 \
    CMD ["wget", "-qO-", "http://127.0.0.1/healthz"]
