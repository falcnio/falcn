FROM golang:1.26.12-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-trimpath
COPY go.mod go.sum ./
COPY api ./api
COPY libs ./libs
COPY services ./services
COPY tests/fakes ./tests/fakes
COPY tests/fixtures ./tests/fixtures
COPY tests/recorded ./tests/recorded
RUN --mount=type=cache,target=/root/.cache/go-build go test ./... && go build -ldflags="-s -w" -o /gateway ./services/api-gateway/cmd/gateway && go build -ldflags="-s -w" -o /source-fixture ./tests/fakes/cmd/source-fixture

FROM scratch AS source-fixture
WORKDIR /
COPY --from=build /source-fixture /source-fixture
USER 65532:65532
EXPOSE 8090
HEALTHCHECK --interval=5s --timeout=3s --start-period=3s --retries=10 CMD ["/source-fixture", "-healthcheck", "http://127.0.0.1:8090/health/live"]
ENTRYPOINT ["/source-fixture"]

FROM scratch AS gateway
WORKDIR /
COPY --from=build /gateway /gateway
USER 65532:65532
EXPOSE 8080
ENV LOCHIN_HTTP_ADDR=0.0.0.0:8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 CMD ["/gateway", "-healthcheck", "http://127.0.0.1:8080/health/live"]
ENTRYPOINT ["/gateway"]
