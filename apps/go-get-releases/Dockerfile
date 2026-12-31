# setup project and deps
FROM golang:1.27.5-trixie AS init

SHELL ["/bin/bash", "-o", "pipefail", "-c"]

WORKDIR /workspace/

COPY go.mod* go.sum* ./
RUN go mod download

# Copy only the selected app and shared packages so unrelated apps stay out of the build context
COPY apps/go-get-releases ./apps/go-get-releases
COPY pkg ./pkg

FROM init AS vet
SHELL ["/bin/bash", "-o", "pipefail", "-c"]
RUN go vet ./apps/go-get-releases/... ./pkg/...

# run tests
FROM init AS test
SHELL ["/bin/bash", "-o", "pipefail", "-c"]
RUN go test -coverprofile c.out -v ./apps/go-get-releases/... ./pkg/... && \
    echo "Statements missing coverage" && \
    grep -v -e " 1$" c.out

# build binary
FROM init AS build
SHELL ["/bin/bash", "-o", "pipefail", "-c"]
ARG VERSION=unknown
ARG COMMIT=unknown
ARG BRANCH=unknown
ARG BUILT_AT=unknown
ARG BUILDER=unknown

RUN LDFLAGS="-s -w -X github.com/toozej/monogo/pkg/version.Version=${VERSION} -X github.com/toozej/monogo/pkg/version.Commit=${COMMIT} -X github.com/toozej/monogo/pkg/version.Branch=${BRANCH} -X github.com/toozej/monogo/pkg/version.BuiltAt=${BUILT_AT} -X github.com/toozej/monogo/pkg/version.Builder=${BUILDER}" && \
    CGO_ENABLED=0 go build -trimpath -o /out/go-get-releases -ldflags="${LDFLAGS}" ./apps/go-get-releases
RUN mkdir -p /container-root/releases && \
    chown -R 65532:65532 /container-root

# runtime image
FROM gcr.io/distroless/static-debian13:nonroot
# Copy our executable.
COPY --from=build /out/go-get-releases /go/bin/go-get-releases
# Include the project license in the runtime image.
COPY LICENSE /usr/share/doc/go-get-releases/copyright
COPY --from=build --chown=65532:65532 /container-root/releases /releases
WORKDIR /releases
# Expose port for publishing as web service
# EXPOSE 8081
# Verify that the application binary can start without requiring a shell or
# additional utilities in the minimal runtime image.
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
    CMD ["/go/bin/go-get-releases", "version"]
# Run the binary.
USER 65532:65532
ENTRYPOINT ["/go/bin/go-get-releases"]
