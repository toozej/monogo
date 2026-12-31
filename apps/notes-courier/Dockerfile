# setup project and deps
FROM golang:1.27.5-trixie AS init

SHELL ["/bin/bash", "-o", "pipefail", "-c"]

WORKDIR /workspace/

COPY go.mod* go.sum* ./
RUN go mod download

# Copy only the selected app and shared packages so unrelated apps stay out of the build context
COPY apps/notes-courier ./apps/notes-courier
COPY pkg ./pkg

FROM init AS vet
SHELL ["/bin/bash", "-o", "pipefail", "-c"]
RUN go vet ./apps/notes-courier/... ./pkg/...

# run tests
FROM init AS test
SHELL ["/bin/bash", "-o", "pipefail", "-c"]
RUN go test -coverprofile c.out -v ./apps/notes-courier/... ./pkg/... && \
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
    CGO_ENABLED=0 go build -trimpath -o /out/notes-courier -ldflags="${LDFLAGS}" ./apps/notes-courier
RUN mkdir -p /container-root/home/nonroot && \
    chown -R 65532:65532 /container-root

# runtime image
FROM debian:trixie-slim
# Install or update runtime packages from the base distribution repositories.
RUN apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates python3 python3-pip python3-venv libc-bin libc6 libzstd1 && \
    rm -rf /var/lib/apt/lists/*
# Install Python tools in a virtual environment to preserve system packages.
ENV PATH="/opt/venv/bin:${PATH}"
RUN python3 -m venv /opt/venv && \
    /opt/venv/bin/python -m pip install --no-cache-dir sncli==0.4.4
ENV HOME="/home/nonroot"
# Copy our executable.
COPY --from=build /out/notes-courier /go/bin/notes-courier
# Include the project license in the runtime image.
COPY LICENSE /usr/share/doc/notes-courier/copyright
COPY --from=build --chown=65532:65532 /container-root/home/nonroot /home/nonroot
WORKDIR /home/nonroot
# Expose port for publishing as web service
# EXPOSE 8081
# Verify that the application binary can start without requiring a shell or
# additional utilities in the minimal runtime image.
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
    CMD ["/go/bin/notes-courier", "version"]
# Run the binary.
USER 65532:65532
ENTRYPOINT ["/go/bin/notes-courier"]
