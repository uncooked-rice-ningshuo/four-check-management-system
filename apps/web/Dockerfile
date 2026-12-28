FROM node:24-alpine AS build
RUN corepack enable
WORKDIR /app
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY apps/mobile/package.json apps/mobile/package.json
COPY apps/student/package.json apps/student/package.json
COPY apps/web/package.json apps/web/package.json
COPY packages/utils/package.json packages/utils/package.json
COPY packages/contracts/package.json packages/contracts/package.json
COPY packages/http-client/package.json packages/http-client/package.json
COPY packages/design-tokens/package.json packages/design-tokens/package.json
RUN pnpm install --frozen-lockfile
COPY apps/web/ apps/web/
COPY apps/student/ apps/student/
COPY apps/mobile/ apps/mobile/
COPY packages/ packages/
# types.test.ts 会引用服务端检查目录用于前后端定义一致性校验，构建期需保持在同样的相对路径
COPY server/internal/inspection/catalog.json /app/server/internal/inspection/catalog.json
ARG WEB_BUILD_MODE=production
ARG VITE_OBSERVABILITY_ENABLED=false
ARG VITE_OBSERVABILITY_SAMPLE_RATE=0.1
RUN case "$WEB_BUILD_MODE" in production) pnpm build:web && pnpm build:student && pnpm build:mobile ;; webvpn) pnpm build:webvpn && pnpm build:student:webvpn && pnpm build:mobile:webvpn ;; *) exit 2 ;; esac
FROM nginx:1.27-alpine
COPY deploy/nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/apps/web/dist /usr/share/nginx/html
COPY --from=build /app/apps/mobile/dist /usr/share/nginx/html/m
COPY --from=build /app/apps/student/dist /usr/share/nginx/html/student
EXPOSE 80
