FROM node:24-alpine AS install
ENV CI=1 COREPACK_ENABLE_DOWNLOAD_PROMPT=0
WORKDIR /work
COPY repo/ ./
RUN corepack pnpm install --frozen-lockfile --ignore-scripts --reporter=silent \
 && find /work -path '*/node_modules/.pnpm' -prune -o -type l -print | while read -r link; do \
      target=$(readlink -f "$link"); \
      case "$target" in */node_modules/*) ;; /work/*) ln -sfn "$target" "$link" ;; esac; \
    done \
 && ln -s /tmp node_modules/.vite && ln -s /tmp node_modules/.vite-temp && ln -s /tmp node_modules/.vitest \
 && for dir in node_modules excalidraw-app/node_modules packages/*/node_modules; do \
      mkdir -p "/deps/$(dirname "$dir")" && mv "$dir" "/deps/$dir"; \
    done

FROM node:24-alpine
ENV CI=1 COREPACK_ENABLE_DOWNLOAD_PROMPT=0
COPY --from=install /deps /deps
WORKDIR /work
