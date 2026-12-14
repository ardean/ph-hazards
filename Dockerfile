FROM golang:1.26-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /out/ph-hazards .

FROM alpine:3.21

RUN addgroup -S phhazards && adduser -S phhazards -G phhazards && \
    apk add --no-cache ca-certificates && \
    mkdir -p /data

WORKDIR /app

COPY --from=builder /out/ph-hazards ./ph-hazards

RUN chown -R phhazards:phhazards /app /data

USER phhazards

ENV STATE_FILE=/data/seen_events.json

EXPOSE 8080

VOLUME /data

CMD ["./ph-hazards"]
