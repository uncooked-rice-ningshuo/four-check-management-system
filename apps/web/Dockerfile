FROM node:24-alpine AS build
RUN corepack enable
WORKDIR /app
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY apps/web/package.json apps/web/package.json
RUN pnpm install --frozen-lockfile
COPY apps/web/ apps/web/
# types.test.ts 会引用服务端检查目录用于前后端定义一致性校验，构建期需保持在同样的相对路径
COPY server/internal/inspection/catalog.json /app/server/internal/inspection/catalog.json
ARG WEB_BUILD_MODE=production
RUN case "$WEB_BUILD_MODE" in production) pnpm build:web ;; webvpn) pnpm build:webvpn ;; *) exit 2 ;; esac
FROM nginx:1.27-alpine
COPY deploy/nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/apps/web/dist /usr/share/nginx/html
EXPOSE 80
