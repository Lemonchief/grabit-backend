package logger

import (
	"io"
	"log/slog"
	"os"
)

func New(serviceName string) (*slog.Logger, io.Closer) {
	logFile, err := os.OpenFile(
		"notification.log",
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
