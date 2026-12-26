# The back office: a Vite build served by nginx, which also proxies the admin
# API (/api/admin/) so the refresh cookie stays same-origin, and the live
# dashboard's WebSocket (/ws).
FROM node:24-alpine AS build
WORKDIR /src
COPY package.json package-lock.json ./
# npm's download cache is a BuildKit cache mount, kept between builds: a
# lockfile change downloads only the packages that are new
RUN --mount=type=cache,target=/root/.npm npm ci
COPY . .
RUN npm run build

# nginx's unprivileged image: it runs as user 101 and listens on 8080, so the
# pod passes Pod Security restricted (no root, no capabilities)
FROM nginxinc/nginx-unprivileged:1.29-alpine
COPY --from=build /src/dist /usr/share/nginx/html
# the image fills ${...} in templates from the environment at start; nginx
# variables ($host, ...) are not environment variables and stay as they are.
# 127.0.0.11 is Docker's DNS. On Kubernetes set the cluster's DNS and a full
# name (admin.<namespace>.svc.cluster.local): nginx ignores search domains.
ENV ADMIN_API_URL=http://admin:8080 \
    ADMIN_WS_URL=http://admin:8081/ws \
    NGINX_RESOLVER=127.0.0.11
COPY docker/default.conf.template /etc/nginx/templates/default.conf.template
USER root
RUN chown -R nginx:nginx /usr/share/nginx/html
USER 101
EXPOSE 8080
