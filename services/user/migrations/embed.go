package migrations

import "embed"

// FS содержит все SQL-файлы миграций, встроенные в бинарник.
// Используется в app.go при старте сервиса.
//
//go:embed *.sql
var FS embed.FS
