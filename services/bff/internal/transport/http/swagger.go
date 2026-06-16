package http

import (
	"html/template"
	"net/http"
	"strings"

	swaggerFiles "github.com/swaggo/files"
)

// swaggerUITmpl повторяет страницу http-swagger, но без общего глобального
// состояния. {{.URL}} — путь к doc.json конкретного клиента.
var swaggerUITmpl = template.Must(template.New("swaggerui").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8">
  <title>Swagger UI</title>
  <link rel="stylesheet" type="text/css" href="./swagger-ui.css">
  <link rel="icon" type="image/png" href="./favicon-32x32.png" sizes="32x32"/>
  <link rel="icon" type="image/png" href="./favicon-16x16.png" sizes="16x16"/>
  <style>html{box-sizing:border-box;overflow:-moz-scrollbars-vertical;overflow-y:scroll}*,*:before,*:after{box-sizing:inherit}body{margin:0;background:#fafafa}</style>
</head>
<body>
<div id="swagger-ui"></div>
<script src="./swagger-ui-bundle.js"></script>
<script src="./swagger-ui-standalone-preset.js"></script>
<script>
window.onload = function() {
  window.ui = SwaggerUIBundle({
    url: "{{.URL}}",
    deepLinking: true,
    docExpansion: "list",
    dom_id: "#swagger-ui",
    validatorUrl: null,
    presets: [SwaggerUIBundle.presets.apis, SwaggerUIStandalonePreset],
    plugins: [SwaggerUIBundle.plugins.DownloadUrl],
    layout: "StandaloneLayout"
  })
}
</script>
</body>
</html>`))

// swaggerUI отдаёт Swagger UI на заданном префиксе. В отличие от
// httpSwagger.Handler не использует общий мутируемый webdav-Handler с
// единственным префиксом на весь процесс, поэтому несколько UI на разных
// путях (web/mobile/admin) работают одновременно. index.html — собственный
// шаблон с правильным doc.json, остальные файлы — встроенные ассеты
// swaggerFiles.HTTP (read-only, без общего состояния).
func swaggerUI(prefix, docURL string) http.HandlerFunc {
	assets := http.StripPrefix(prefix, http.FileServer(swaggerFiles.HTTP))
	return func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, prefix)
		if name == "" || name == "index.html" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_ = swaggerUITmpl.Execute(w, struct{ URL string }{URL: docURL})
			return
		}
		assets.ServeHTTP(w, r)
	}
}
