# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183
# Local source-only lab build, linux/amd64 only qualified.
FROM golang:1.27.5@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a AS build
ENV CGO_ENABLED=0 GOTOOLCHAIN=local GOFLAGS=-mod=readonly GOOS=linux GOARCH=amd64 GOPROXY=https://proxy.golang.org GOSUMDB=sum.golang.org
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY cmd ./cmd
COPY internal ./internal
RUN --network=none go build -buildvcs=false -trimpath -tags 'noasm purego' -ldflags '-s -w -buildid= -X alchidocs/internal/cli.Version=0.3.0' -o /build/alchidocs ./cmd/alchidocs && \
    go build -buildvcs=false -trimpath -tags 'noasm purego' -ldflags '-s -w -buildid=' -o /build/alchidocs-batch ./cmd/alchidocs-batch && \
    go vet -tags 'noasm purego' ./cmd/alchidocs-batch
FROM scratch AS core-batch
COPY --from=build /build/alchidocs /alchidocs
COPY --from=build /build/alchidocs-batch /alchidocs-batch
COPY LICENSE LICENCES-TIERCES.md /
USER 10001:10001
ENV HOME=/work TMPDIR=/tmp TZ=UTC
WORKDIR /work
ENTRYPOINT ["/alchidocs-batch"]
