FROM golang:1.26.2-alpine AS builder

WORKDIR /workspace

# Сначала копируем файлы модулей для кэширования слоёв
COPY go.work go.work.sum ./
COPY gen/user/go.mod gen/user/go.sum gen/user/
COPY services/user/go.mod services/user/go.sum services/user/
# go.work ссылается на services/bff — нужен go.mod чтобы workspace разрезолвился
COPY services/bff/go.mod services/bff/go.sum services/bff/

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
