FROM golang:1.26.5-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-trimpath
COPY go.mod ./
COPY api ./api
COPY libs ./libs
COPY services ./services
RUN --mount=type=cache,target=/root/.cache/go-build go test ./... && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /gateway ./services/api-gateway/cmd/gateway

FROM scratch
WORKDIR /
COPY --from=build /gateway /gateway
USER 65532:65532
EXPOSE 8080
ENV LOCHIN_HTTP_ADDR=0.0.0.0:8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 CMD ["/gateway", "-healthcheck", "http://127.0.0.1:8080/health/live"]
ENTRYPOINT ["/gateway"]
