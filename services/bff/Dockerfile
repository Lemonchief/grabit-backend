FROM golang:1.25-alpine AS builder

WORKDIR /workspace

# Сначала копируем файлы модулей для кэширования слоёв
COPY go.work go.work.sum ./
COPY gen/user/go.mod gen/user/go.sum gen/user/
COPY gen/rent/go.mod gen/rent/go.sum gen/rent/
COPY gen/notification/go.mod gen/notification/go.sum gen/notification/
COPY gen/chat/go.mod gen/chat/go.sum gen/chat/
COPY services/bff/go.mod services/bff/go.sum services/bff/
COPY services/user/go.mod services/user/go.sum services/user/
COPY services/rent/go.mod services/rent/go.sum services/rent/
COPY services/notification/go.mod services/notification/go.sum services/notification/
COPY services/chat/go.mod services/chat/go.sum services/chat/

# Скачиваем зависимости (кэшируется если go.mod/go.sum не менялись)
RUN cd services/bff && go mod download

# Копируем исходный код
COPY gen/user/ gen/user/
COPY gen/rent/ gen/rent/
COPY gen/notification/ gen/notification/
COPY gen/chat/ gen/chat/
COPY services/bff/ services/bff/

# Собираем
WORKDIR /workspace/services/bff
RUN CGO_ENABLED=0 go build -o /bff ./cmd/app/main.go

# ─── Runtime ──────────────────────────────────────────────────────────────────
FROM alpine:3.23

RUN apk add --no-cache wget

WORKDIR /app

COPY --from=builder /bff .
COPY services/bff/config/config.yaml ./config/config.yaml

EXPOSE 8000

CMD ["./bff", "--config=./config/config.yaml"]
