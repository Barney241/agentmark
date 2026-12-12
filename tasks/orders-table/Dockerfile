FROM node:24-bookworm-slim

WORKDIR /deps
COPY repo/package.json repo/package-lock.json ./
RUN npm ci --no-audit --no-fund --loglevel=error \
 && ln -s /tmp node_modules/.vite && ln -s /tmp node_modules/.vite-temp && ln -s /tmp node_modules/.vitest

ENV CI=1
WORKDIR /work
