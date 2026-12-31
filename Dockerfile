# Published by CI as ghcr.io/fileboss/giga-simple-habit-tracker (amd64, arm64, arm/v7).
# A static Go binary (no CGO: SQLite through modernc.org/sqlite) in distroless/static: no shell, no
# package manager. The health check is a subcommand of the binary. Cross-compiled, no emulation.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY app/go.mod app/go.sum ./
RUN go mod download && go mod verify
COPY app/ ./
ARG TARGETOS TARGETARCH TARGETVARIANT VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} \
    go build -trimpath -ldflags="-s -w -X main.version=$VERSION" -o /out/habits .

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /out/habits /usr/local/bin/habits
USER 1000:1000
EXPOSE 5260
HEALTHCHECK --interval=30s --timeout=5s --retries=3 CMD ["habits", "healthcheck"]
ENTRYPOINT ["habits"]
CMD ["serve"]
