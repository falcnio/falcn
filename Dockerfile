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
RUN --mount=type=cache,target=/root/.cache/go-build go test ./... && go build -ldflags="-s -w" -o /gateway ./services/api-gateway/cmd/gateway && go build -ldflags="-s -w" -o /source-fixture ./tests/fakes/cmd/source-fixture && go build -ldflags="-s -w" -o /projector ./services/projector/cmd/projector && go build -ldflags="-s -w" -o /scheduler ./services/scheduler/cmd/scheduler && go build -ldflags="-s -w" -o /migrate ./services/migrate/cmd/migrate && go build -ldflags="-s -w" -o /custody-broker ./services/custody/cmd/broker && go build -ldflags="-s -w" -o /fx-ingest ./services/fx-ingest/cmd/fx-ingest && mkdir -p /custody-store && chmod 700 /custody-store && touch /custody-store/.keep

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
# Outbound HTTPS (the public username search) needs the certificate roots.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
USER 65532:65532
EXPOSE 8080
ENV LOCHIN_HTTP_ADDR=0.0.0.0:8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 CMD ["/gateway", "-healthcheck", "http://127.0.0.1:8080/health/live"]
ENTRYPOINT ["/gateway"]

FROM scratch AS projector-runner
WORKDIR /
COPY --from=build /projector /projector
USER 65532:65532
ENTRYPOINT ["/projector"]

FROM scratch AS scheduler
WORKDIR /
COPY --from=build /scheduler /scheduler
# Synthetic recorded fixture for the offline-safe default pass in
# compose.yaml: replay source only, never a live source.
COPY --from=build /src/services/scheduler/testdata/telegram-listings.json /fixtures/telegram-listings.json
USER 65532:65532
ENTRYPOINT ["/scheduler"]

FROM scratch AS migrate
WORKDIR /
COPY --from=build /migrate /migrate
# Migration SQL is bind-mounted read-only by compose.yaml: the
# .dockerignore allow-list excludes ops/ from the build context.
USER 65532:65532
ENTRYPOINT ["/migrate"]

FROM scratch AS custody-broker
WORKDIR /
COPY --from=build /custody-broker /custody-broker
COPY --from=build --chown=65532:65532 /custody-store /var/lib/lochin/custody
USER 65532:65532
EXPOSE 8091
ENV LOCHIN_HTTP_ADDR=127.0.0.1:8091
ENTRYPOINT ["/custody-broker"]

FROM scratch AS fx-ingest
WORKDIR /
COPY --from=build /fx-ingest /fx-ingest
COPY --from=build /migrate /migrate
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
USER 65532:65532
ENTRYPOINT ["/fx-ingest"]
