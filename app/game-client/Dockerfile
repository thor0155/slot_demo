# Serves a prebuilt Cocos web build. The Cocos CLI build needs a GUI, so it
# runs on a developer machine first: `task client:build` writes build/web-mobile.
FROM nginx:1.29-alpine

COPY build/web-mobile /usr/share/nginx/html
COPY docker/nginx.conf /etc/nginx/conf.d/default.conf
COPY docker/40-generate-config.sh /docker-entrypoint.d/40-generate-config.sh

RUN chmod +x /docker-entrypoint.d/40-generate-config.sh \
    && chown -R nginx:nginx /usr/share/nginx/html

EXPOSE 80
