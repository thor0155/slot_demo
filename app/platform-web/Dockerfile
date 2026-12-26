# The platform site: a Vite build served by nginx. The API addresses are
# written to config.js when the container starts (docker/40-generate-config.sh),
# so one image runs in every environment.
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
COPY docker/default.conf.template /etc/nginx/templates/default.conf.template
COPY docker/18-csp.envsh /docker-entrypoint.d/18-csp.envsh
COPY docker/40-generate-config.sh /docker-entrypoint.d/40-generate-config.sh
# the start script writes config.js into the site's files
USER root
RUN chmod +x /docker-entrypoint.d/18-csp.envsh /docker-entrypoint.d/40-generate-config.sh \
    && chown -R nginx:nginx /usr/share/nginx/html
USER 101
EXPOSE 8080
