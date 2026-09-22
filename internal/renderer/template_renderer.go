package renderer

import (
	"html/template"
	"log"
	"net/http"
	"os"
	"path/filepath"
)

type TemplateRenderer struct {
	templates *template.Template
}

func NewTemplateRenderer() *TemplateRenderer {
	cwd, _ := os.Getwd()

	tmpl := template.New("")

	patterns := []string{
		filepath.Join(cwd, "web/templates/pages/*.html"),
		filepath.Join(cwd, "web/templates/partials/*.html"),
	}

	var templates *template.Template
	for _, pattern := range patterns {
		var err error
		if templates == nil {
			templates, err = tmpl.ParseGlob(pattern)
		} else {
			templates, err = templates.ParseGlob(pattern)
		}
		if err != nil {
			log.Printf("[template] error parsing %s: %v", pattern, err)
		}
	}

	return &TemplateRenderer{templates: templates}
}

func (t *TemplateRenderer) RenderHTML(w http.ResponseWriter, statusCode int, templateName string, data map[string]any) error {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(statusCode)
	if err := t.templates.ExecuteTemplate(w, templateName+".html", data); err != nil {
		log.Printf("[template] error executing %s: %v", templateName, err)
		return err
	}
	return nil
}