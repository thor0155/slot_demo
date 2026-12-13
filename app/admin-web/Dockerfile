# The back office: a Vite build served by nginx, which also proxies the admin
# API (/api/admin/) so the refresh cookie stays same-origin.
FROM node:24-alpine AS build
WORKDIR /src
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
RUN npm run build

FROM nginx:1.29-alpine
COPY --from=build /src/dist /usr/share/nginx/html
# the image fills ${...} in templates from the environment at start; nginx
# variables ($host, ...) are not environment variables and stay as they are.
# 127.0.0.11 is Docker's DNS. On Kubernetes set the cluster's DNS and a full
# name (admin.<namespace>.svc.cluster.local): nginx ignores search domains.
ENV ADMIN_API_URL=http://admin:8080 \
    NGINX_RESOLVER=127.0.0.11
COPY docker/default.conf.template /etc/nginx/templates/default.conf.template
RUN chown -R nginx:nginx /usr/share/nginx/html
EXPOSE 80
