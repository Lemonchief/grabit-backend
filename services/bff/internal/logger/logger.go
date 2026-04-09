package logger

import (
	"io"
	"log/slog"
	"os"
)

func New() *slog.Logger {
	logFile, err := os.OpenFile(
		"auth.log",
		os.O_APPEND|os.O_CREATE|os.O_WRONLY,
		0644,
	)
	if err != nil {
		panic(err)
	}

	writer := io.MultiWriter(os.Stdout, logFile)

	handler := slog.NewJSONHandler(
		writer,
		&slog.HandlerOptions{
			Level: slog.LevelInfo,
		},
	)

	return slog.New(handler)
}
