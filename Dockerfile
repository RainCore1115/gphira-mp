FROM golang:1.22-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o phira-mp ./cmd/server

FROM alpine:3.19

RUN apk add --no-cache ca-certificates tzdata

ENV TZ=Asia/Shanghai
ENV PHIRA_MP_HOME=/data

WORKDIR /data

COPY --from=builder /app/phira-mp /usr/local/bin/phira-mp
COPY server_config.yml /data/server_config.yml

VOLUME ["/data"]

EXPOSE 12346
EXPOSE 12347

RUN mkdir -p /data/record

ENTRYPOINT ["phira-mp", "-config", "/data/server_config.yml"]