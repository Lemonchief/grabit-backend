FROM golang:1.25-alpine AS builder

WORKDIR /workspace

COPY go.work go.work.sum ./
COPY gen/user/go.mod gen/user/go.sum gen/user/
COPY gen/notification/go.mod gen/notification/go.sum gen/notification/
COPY gen/rent/go.mod gen/rent/go.sum gen/rent/
COPY gen/chat/go.mod gen/chat/go.sum gen/chat/
COPY services/bff/go.mod services/bff/go.sum services/bff/
COPY services/user/go.mod services/user/go.sum services/user/
COPY services/rent/go.mod services/rent/go.sum services/rent/
COPY services/notification/go.mod services/notification/go.sum services/notification/
COPY services/chat/go.mod services/chat/go.sum services/chat/

RUN cd services/chat && go mod download

COPY gen/chat/ gen/chat/
COPY services/chat/ services/chat/

WORKDIR /workspace/services/chat
RUN CGO_ENABLED=0 go build -o /chat ./cmd/app/main.go

FROM alpine:3.23

WORKDIR /app

COPY --from=builder /chat .
COPY services/chat/config/config.yaml ./config/config.yaml

EXPOSE 50054

CMD ["./chat", "--config=./config/config.yaml"]