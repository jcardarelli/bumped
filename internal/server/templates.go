package server

import (
	"embed"
	"html/template"
)

//go:embed templates/*.tmpl
var templateFiles embed.FS

func parseTemplateFS() (*template.Template, error) {
	return template.ParseFS(templateFiles, "templates/*.tmpl")
}
