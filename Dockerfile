FROM golang:1.22-alpine3.19 AS build-sources

ENV GOPATH=/go \
	GOBIN=/go/bin \
	APP_NAME=keep-client \
	APP_DIR=/go/src/github.com/keep-network/keep-core \
	TEST_RESULTS_DIR=/mnt/test-results \
	BIN_PATH=/usr/local/bin \
	LD_LIBRARY_PATH=/usr/local/lib/

# TODO: Remove perl once go-ethereum is upgraded to 1.11.
#       See pkg/chain/ethereum/tbtc/gen/Makefile and after_abi_hook for details.
RUN apk add --update --no-cache \
	g++ \
	linux-headers \
	protobuf-dev \
	git \
	make \
	nodejs \
	npm \
	bash \
	perl \
	python3 \
	tar \
	jq && \
	rm -rf /var/cache/apk/ && mkdir /var/cache/apk/ && \
	rm -rf /usr/share/man

RUN go install gotest.tools/gotestsum@v1.11.0

RUN mkdir -p $APP_DIR $TEST_RESULTS_DIR

WORKDIR $APP_DIR

# Get dependencies.
COPY go.mod go.sum $APP_DIR/
COPY ./keep-common /go/src/github.com/keep-network/keep-common
COPY ./btcd /go/src/github.com/keep-network/btcd


RUN go mod edit -replace github.com/keep-network/keep-common=/go/src/github.com/keep-network/keep-common
#RUN go mod edit -replace github.com/ethereum/go-ethereum=/go/src/github.com/keep-network/go-ethereum
RUN go mod edit -replace github.com/btcsuite/btcd=/go/src/github.com/keep-network/btcd

RUN go get github.com/influxdata/influxdb-client-go/v2/api@v2.4.0
RUN go get github.com/influxdata/influxdb1-client@v0.0.0-20220302092344-a9ab5670611c
RUN go get github.com/crate-crypto/go-kzg-4844@v1.1.0
RUN go get github.com/gammazero/deque@v0.2.1
RUN go get github.com/peterh/liner@v1.1.1-0.20190123174540-a2c9a5303de7
RUN go get github.com/graph-gophers/graphql-go@v1.3.0
RUN go get github.com/ferranbt/fastssz@v0.1.2
RUN go get github.com/cockroachdb/pebble@v1.1.0
RUN go get github.com/holiman/billy@v0.0.0-20240216141850-2abb0c79d3c4
RUN go get golang.org/x/tools@v0.1.11
RUN go get github.com/ethereum/go-ethereum/cmd/abigen@v1.13.11
RUN go get github.com/keep-network/keep-common/tools/generators/ethereum@v1.7.1


RUN go mod download

# Install code generators.
RUN go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.32.0

# Copy source code for generation.
COPY ./pkg/beacon/dkg/result/gen $APP_DIR/pkg/beacon/dkg/result/gen
COPY ./pkg/beacon/entry/gen $APP_DIR/pkg/beacon/entry/gen
COPY ./pkg/beacon/gjkr/gen $APP_DIR/pkg/beacon/gjkr/gen
COPY ./pkg/beacon/registry/gen $APP_DIR/pkg/beacon/registry/gen
COPY ./pkg/chain/ethereum/beacon/gen $APP_DIR/pkg/chain/ethereum/beacon/gen
COPY ./pkg/chain/ethereum/common/gen $APP_DIR/pkg/chain/ethereum/common/gen
COPY ./pkg/chain/ethereum/ecdsa/gen $APP_DIR/pkg/chain/ethereum/ecdsa/gen
COPY ./pkg/chain/ethereum/tbtc/gen $APP_DIR/pkg/chain/ethereum/tbtc/gen
COPY ./pkg/chain/ethereum/threshold/gen $APP_DIR/pkg/chain/ethereum/threshold/gen
COPY ./pkg/net/gen $APP_DIR/pkg/net/gen
COPY ./pkg/tbtc/gen $APP_DIR/pkg/tbtc/gen
COPY ./pkg/tecdsa/dkg/gen $APP_DIR/pkg/tecdsa/dkg/gen
COPY ./pkg/tecdsa/signing/gen $APP_DIR/pkg/tecdsa/signing/gen
COPY ./pkg/tecdsa/gen $APP_DIR/pkg/tecdsa/gen
COPY ./pkg/protocol/announcer/gen $APP_DIR/pkg/protocol/announcer/gen
COPY ./pkg/protocol/inactivity/gen $APP_DIR/pkg/protocol/inactivity/gen

# Environment is to download published and tagged NPM packages versions.
ARG ENVIRONMENT

# install rsync and git for copying local deployments and for git commands
RUN apk add --no-cache rsync git openssh-client ca-certificates

COPY ./solidity $APP_DIR/solidity

COPY ./Makefile $APP_DIR/Makefile
RUN make get_artifacts environment=$ENVIRONMENT

# Need this to resolve imports in generated Ethereum commands.
COPY ./config $APP_DIR/config
RUN make generate environment=$ENVIRONMENT

COPY ./ $APP_DIR/

#
# Build Docker Image
#
FROM build-sources AS build-docker

WORKDIR $APP_DIR

# Client Versioning.
ARG VERSION
ARG REVISION


RUN go get github.com/decred/dcrd/dcrec/secp256k1/v4@v4.2.0
RUN go get github.com/keep-network/keep-core/cmd

RUN GOOS=linux make build \
	version=$VERSION \
	revision=$REVISION

FROM alpine:3.19 as runtime-docker

ENV APP_NAME=keep-client \
	APP_DIR=/go/src/github.com/keep-network/keep-core \
	BIN_PATH=/usr/local/bin

COPY --from=build-docker $APP_DIR/$APP_NAME $BIN_PATH

# ENTRYPOINT cant handle ENV variables.
ENTRYPOINT ["keep-client"]

# docker caches more when using CMD [] resulting in a faster build.
CMD []

#
# Build Binaries
#
FROM golang:1.22-bullseye AS build-bins

ENV APP_DIR=/go/src/github.com/keep-network/keep-core

WORKDIR $APP_DIR

COPY --from=build-sources $APP_DIR $APP_DIR

ARG ENVIRONMENT

# Client Versioning.
ARG VERSION
ARG REVISION

COPY ./keep-common /go/src/github.com/keep-network/keep-common

COPY ./btcd /go/src/github.com/keep-network/btcd


RUN go get github.com/crate-crypto/go-kzg-4844@v1.1.0
RUN go get google.golang.org/protobuf/reflect/protoreflect@v1.33.0
RUN go get github.com/golang/protobuf@v1.5.4
RUN go get golang.org/x/net@v0.24.0
RUN go get github.com/keep-network/keep-core/cmd

RUN make release \
	environment=$ENVIRONMENT \
	version=$VERSION \
	revision=$REVISION

FROM scratch as output-bins

ENV APP_DIR=/go/src/github.com/keep-network/keep-core

COPY --from=build-bins $APP_DIR/out/bin .
