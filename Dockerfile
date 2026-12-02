# Pin the latest Go 1.25 patch. golang:1 is Go 1.27, and Go 1.26.11+
# rejects go-libsql (disallowed LTO section ".llvmbc").
# 1.25.14 is the newest 1.25.x published on go.dev/dl, and the image
# tag golang:1.25.14-bookworm exists. Some stdlib advisories have no
# fix on the 1.25 line.
ARG GO_VERSION=1.25.14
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
RUN CGO_ENABLED=1 go build -v -o /run-app .


FROM debian:bookworm
RUN apt-get update && apt-get install -y ca-certificates && update-ca-certificates
RUN apt-get install -y zbar-tools curl
COPY --from=builder /run-app /usr/local/bin/
COPY --from=builder /usr/src/app/static ./static
CMD ["run-app"]
