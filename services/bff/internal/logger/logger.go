package logger

import (
	"io"
	"log/slog"
	"os"
)

// New создаёт JSON-логгер с выводом в stdout и файл auth.log.
// serviceName добавляется в каждую лог-запись полем "service" — нужно при агрегации логов нескольких сервисов (ELK).
// Второй возвращаемый параметр нужно закрыть (defer closer.Close()) при завершении приложения.
func New(serviceName string) (*slog.Logger, io.Closer) {
	logFile, err := os.OpenFile(
		"auth.log",
		os.O_APPEND|os.O_CREATE|os.O_WRONLY,
		0644,
	)
	if err != nil {
		panic(err)
	}

	writer := io.MultiWriter(os.Stdout, logFile)

	handler := slog.NewJSONHandler(writer, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})

	return slog.New(handler).With("service", serviceName), logFile
}
