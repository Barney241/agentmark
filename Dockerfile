FROM --platform=$BUILDPLATFORM golang:1.27 AS build
ARG VERSION=dev
ARG COMMIT=
ARG TARGETOS=linux
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go test -count=1 -run 'TestImageContextHoldsOnlyTheExampleTask' ./test/examples
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" -o /out/agentmarkd ./cmd/agentmarkd

FROM alpine:3.22
RUN apk add --no-cache git ca-certificates tzdata \
 && adduser -D -u 10001 agentmark \
 && mkdir -p /pb_data && chown agentmark:agentmark /pb_data
COPY --from=build /out/agentmarkd /usr/local/bin/agentmarkd
COPY examples/tasks /examples/tasks
USER agentmark
VOLUME /pb_data
EXPOSE 8090
ENTRYPOINT ["agentmarkd", "serve", "--http", "0.0.0.0:8090", "--dir", "/pb_data"]
