FROM golang:1.25-alpine AS builder

WORKDIR /workspace

# Сначала копируем файлы модулей для кэширования слоёв
COPY go.work go.work.sum ./
COPY gen/user/go.mod gen/user/go.sum gen/user/
COPY gen/rent/go.mod gen/rent/go.sum gen/rent/
COPY services/bff/go.mod services/bff/go.sum services/bff/
# go.work ссылается на services/user и services/rent — нужны go.mod чтобы workspace разрезолвился
COPY services/user/go.mod services/user/go.sum services/user/
COPY services/rent/go.mod services/rent/go.sum services/rent/

# Скачиваем зависимости (кэшируется если go.mod/go.sum не менялись)
RUN cd services/bff && go mod download

# Копируем исходный код
COPY gen/user/ gen/user/
COPY gen/rent/ gen/rent/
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
