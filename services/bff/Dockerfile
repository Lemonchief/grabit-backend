FROM golang:1.26.2-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 go build -o /bff ./cmd/app/main.go

FROM alpine:3.23

RUN apk add --no-cache wget

WORKDIR /app

COPY --from=builder /bff .
COPY ./config/config.yaml ./config/config.yaml

EXPOSE 8000

CMD ["./bff", "--config=./config/config.yaml"]