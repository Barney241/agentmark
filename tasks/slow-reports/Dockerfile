FROM node:24-bookworm AS node

FROM golang:1.27-bookworm
COPY --from=node /usr/local/bin/node /usr/local/bin/node
COPY --from=node /usr/local/lib/node_modules /usr/local/lib/node_modules
RUN ln -s ../lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm \
 && ln -s ../lib/node_modules/npm/bin/npx-cli.js /usr/local/bin/npx

ENV CI=1 GOTOOLCHAIN=local
WORKDIR /deps/web
COPY repo/web/package.json repo/web/package-lock.json ./
RUN npm ci --no-audit --no-fund --loglevel=error \
 && ln -s /tmp node_modules/.vite && ln -s /tmp node_modules/.vite-temp && ln -s /tmp node_modules/.vitest
RUN go build std
WORKDIR /work
