FROM golang:1.27-alpine AS modules
ENV GOTOOLCHAIN=local GOFLAGS=-mod=mod CGO_ENABLED=0
WORKDIR /src
COPY repo/ ./
COPY hidden/ ./
RUN go list -deps -test ./agentmarkhidden/... ./pkg/middlewares/... ./pkg/config/... ./pkg/server/middleware/... > /dev/null \
 && find /go/pkg/mod/cache/download -name '*.zip' -delete

FROM golang:1.27-alpine
ENV CI=1 GOTOOLCHAIN=local GOFLAGS=-mod=mod CGO_ENABLED=0
COPY --from=modules /go/pkg/mod /go/pkg/mod
WORKDIR /work
