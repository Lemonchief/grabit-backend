FROM golang:1.25-alpine AS builder

WORKDIR /workspace

# Сначала копируем файлы модулей для кэширования слоёв
COPY go.work go.work.sum ./
COPY gen/user/go.mod gen/user/go.sum gen/user/
COPY gen/rent/go.mod gen/rent/go.sum gen/rent/
COPY gen/notification/go.mod gen/notification/go.sum gen/notification/
COPY gen/chat/go.mod gen/chat/go.sum gen/chat/
COPY services/user/go.mod services/user/go.sum services/user/
COPY services/bff/go.mod services/bff/go.sum services/bff/
COPY services/rent/go.mod services/rent/go.sum services/rent/
COPY services/notification/go.mod services/notification/go.sum services/notification/
COPY services/chat/go.mod services/chat/go.sum services/chat/

# Скачиваем зависимости (кэшируется если go.mod/go.sum не менялись)
RUN cd services/user && go mod download

# Копируем исходный код
COPY gen/user/ gen/user/
COPY services/user/ services/user/

# Собираем
WORKDIR /workspace/services/user
RUN CGO_ENABLED=0 go build -o /user ./cmd/app/main.go

# ─── Runtime ──────────────────────────────────────────────────────────────────
FROM alpine:3.23

WORKDIR /app

COPY --from=builder /user .
COPY services/user/config/config.yaml ./config/config.yaml

EXPOSE 50051

CMD ["./user", "--config=./config/config.yaml"]
