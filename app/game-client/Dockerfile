# Serves a prebuilt Cocos web build. The Cocos CLI build needs a GUI, so it
# runs on a developer machine first: `task client:build` writes build/web-mobile.
# nginx's unprivileged image: it runs as user 101 and listens on 8080, so the
# pod passes Pod Security restricted (no root, no capabilities)
FROM nginxinc/nginx-unprivileged:1.29-alpine

COPY build/web-mobile /usr/share/nginx/html
COPY docker/default.conf.template /etc/nginx/templates/default.conf.template
COPY docker/18-csp.envsh /docker-entrypoint.d/18-csp.envsh
COPY docker/40-generate-config.sh /docker-entrypoint.d/40-generate-config.sh

# the start script writes config.js into the site's files
USER root
RUN chmod +x /docker-entrypoint.d/18-csp.envsh /docker-entrypoint.d/40-generate-config.sh \
    && chown -R nginx:nginx /usr/share/nginx/html
USER 101

EXPOSE 8080
