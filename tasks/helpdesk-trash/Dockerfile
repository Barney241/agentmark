FROM golang:1.27-alpine AS modules
ENV GOTOOLCHAIN=local GOFLAGS=-mod=mod CGO_ENABLED=0
WORKDIR /src
COPY repo/ ./
COPY hidden/agentmarkhidden/ ./agentmarkhidden/
RUN go list -deps -test ./agentmarkhidden/... ./apis/... ./core/... ./tests/... > /dev/null \
 && find /go/pkg/mod/cache/download -name '*.zip' -delete

FROM node:24-alpine AS ui
ENV CI=1
WORKDIR /deps/ui
COPY repo/ui/package.json repo/ui/package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund --loglevel=error \
 && ln -s /tmp node_modules/.vite && ln -s /tmp node_modules/.vite-temp && ln -s /tmp node_modules/.vitest

FROM golang:1.27-alpine
ENV CI=1 PB_TESTS_OFFLINE=1 GOTOOLCHAIN=local GOFLAGS=-mod=mod CGO_ENABLED=0
COPY --from=ui /usr/local/bin/node /usr/local/bin/node
COPY --from=ui /usr/local/lib/node_modules/npm /usr/local/lib/node_modules/npm
RUN apk add --no-cache libstdc++ \
 && ln -s ../lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm \
 && ln -s ../lib/node_modules/npm/bin/npx-cli.js /usr/local/bin/npx
COPY --from=modules /go/pkg/mod /go/pkg/mod
COPY --from=ui /deps/ui/node_modules /deps/ui/node_modules
WORKDIR /work
