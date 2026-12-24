# The mcs-guard image: mcs-guard, restic and restic's licence, and nothing else. `make image`
# builds it. Compiling runs on the building machine's own architecture, and the
# result is for the host's.
FROM --platform=$BUILDPLATFORM golang:1.27.5@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb AS build
ARG TARGETOS TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY . .
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/usr/local/bin/mcs-guard ./cmd/mcs-guard && \
    mkdir /out/tmp && chmod 1777 /out/tmp

FROM restic/restic:0.20.0@sha256:93999df80d4ac6cb148e82d2ef1fe6a81996f17ff535e772723538211b31555a AS restic

FROM scratch
# The empty /tmp is where restic puts a backup's temporary files.
COPY --from=build /out/ /
COPY --from=restic /usr/bin/restic /usr/local/bin/restic
# restic's licence asks for its text wherever restic is passed on.
COPY image/restic-LICENSE /licenses/restic
# The user itzg's image runs the game as, who owns the world.
USER 1000:1000
ENTRYPOINT ["mcs-guard"]
