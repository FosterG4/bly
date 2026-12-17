# syntax=docker/dockerfile:1
# GBackup hub: JSON API, agent endpoint, scheduler and key management.
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/gbackup-hub ./hub

FROM alpine:3.20
RUN apk add --no-cache ca-certificates curl
COPY --from=build /out/gbackup-hub /usr/local/bin/gbackup-hub
ENV GBACKUP_HUB_ADDR=0.0.0.0:8443 \
    GBACKUP_CA_CERT_FILE=/certs/hub-ca.crt
EXPOSE 8443
ENTRYPOINT ["/usr/local/bin/gbackup-hub"]
