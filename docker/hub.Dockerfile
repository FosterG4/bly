# syntax=docker/dockerfile:1
# GBackup hub: JSON API, agent endpoint, scheduler and key management.
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/gbackup-hub ./hub && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.agentVersion=1.0.0" -o /out/gbackup-agent ./agent

FROM alpine:3.20
RUN apk add --no-cache ca-certificates curl
COPY --from=build /out/gbackup-hub /usr/local/bin/gbackup-hub
# Served at GET /install/agent for the one-command installer (linux/amd64).
COPY --from=build /out/gbackup-agent /usr/local/bin/gbackup-agent
ENV GBACKUP_HUB_ADDR=0.0.0.0:8443 \
    GBACKUP_CA_CERT_FILE=/certs/hub-ca.crt \
    GBACKUP_AGENT_BINARY=/usr/local/bin/gbackup-agent
EXPOSE 8443
ENTRYPOINT ["/usr/local/bin/gbackup-hub"]
