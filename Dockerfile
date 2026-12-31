# Published by CI as ghcr.io/fileboss/giga-simple-habit-tracker (amd64, arm64, arm/v7).
# A static Go binary (no CGO: SQLite through modernc.org/sqlite) in distroless/static: no shell, no
# package manager. The health check is a subcommand of the binary. Cross-compiled, no emulation.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS build
WORKDIR /src
COPY app/go.mod app/go.sum ./
RUN go mod download && go mod verify
COPY app/ ./
ARG TARGETOS TARGETARCH TARGETVARIANT VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} \
    go build -trimpath -ldflags="-s -w -X main.version=$VERSION" -o /out/habits .

FROM gcr.io/distroless/static-debian13:nonroot@sha256:aafe993665bf6200db38a02c11a9351e782a84b6a45e7f33b6695638c88e3931
COPY --from=build /out/habits /usr/local/bin/habits
USER 1000:1000
EXPOSE 5260
HEALTHCHECK --interval=30s --timeout=5s --retries=3 CMD ["habits", "healthcheck"]
ENTRYPOINT ["habits"]
CMD ["serve"]
