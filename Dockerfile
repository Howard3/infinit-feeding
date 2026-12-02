# Go 1.26.11 is a supported release whose stdlib fixes are not on the 1.25
# line. It rejects go-libsql's prebuilt archive (disallowed LTO section
# ".llvmbc"). scripts/strip_libsql_lto.sh removes that embedded bitcode
# before the link. Image tag: golang:1.26.11-bookworm.
ARG GO_VERSION=1.26.11
FROM golang:${GO_VERSION}-bookworm as builder

# Stay on this image's Go. Do not download a newer toolchain.
ENV GOTOOLCHAIN=local

COPY ./scripts/setup_build_env.sh /tmp/setup_build_env.sh
RUN chmod +x /tmp/setup_build_env.sh && /tmp/setup_build_env.sh

WORKDIR /usr/src/app
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY package*.json ./
RUN npm i
COPY . .
RUN task build:info
RUN task build:dependencies
# task build:dependencies also runs this. Run it again immediately before
# the link so a cache hit on the task layer cannot skip a wiped module cache.
RUN ./scripts/strip_libsql_lto.sh
RUN CGO_ENABLED=1 go build -v -o /run-app .


FROM debian:bookworm
RUN apt-get update && apt-get install -y ca-certificates && update-ca-certificates
RUN apt-get install -y zbar-tools curl
COPY --from=builder /run-app /usr/local/bin/
COPY --from=builder /usr/src/app/static ./static
CMD ["run-app"]
