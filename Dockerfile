# Pin 1.25.5. The floating tag golang:1 moved to 1.26+ and rejects
# go-libsql's cgo link (disallowed LTO section ".llvmbc").
ARG GO_VERSION=1.25.5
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
