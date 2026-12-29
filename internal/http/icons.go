package httphandler

import (
	"html/template"
	"path"
	"strings"
)

// The Agents view's icons, drawn on a 16 by 16 grid.
var icons = map[string]string{
	"plus":     `<path d="M8 3v10M3 8h10"/>`,
	"folder":   `<path d="M1.5 4v8.5a1 1 0 0 0 1 1h11a1 1 0 0 0 1-1v-7a1 1 0 0 0-1-1H8L6.5 3h-4a1 1 0 0 0-1 1z"/>`,
	"search":   `<circle cx="7" cy="7" r="4.2"/><path d="m10.2 10.2 3.6 3.6"/>`,
	"done":     `<path d="M2 2.5h12v3H2zM3 5.5v8h10v-8M6.5 8.5h3"/>`,
	"computer": `<path d="M2 3h12v8H2zM8 11v2.5M5 13.5h6"/>`,
	"shield":   `<path d="M8 1.8 13 3.5v4c0 3.2-2 5.4-5 6.7-3-1.3-5-3.5-5-6.7v-4z"/><path d="M8 6v2.5M8 10.3v.2"/>`,
	"up":       `<path d="M8 13V3.5M4 7.3l4-4 4 4"/>`,
	"spark":    `<path d="M8 2v12M2 8h12M3.8 3.8l8.4 8.4M12.2 3.8l-8.4 8.4"/>`,
	"changes":  `<path d="M4.5 1.5h5l3 3v8h-8zM8.5 5v4M6.5 7h4M6.5 10.8h4M2.5 4v10.5h8"/>`,
	"files":    `<path d="M5.5 1.5h4.8l3.2 3.2v6.8h-8zM10 1.7V5h3.3M2.5 5v9.5h7.5"/>`,
	"usage":    `<path d="M2.5 13.5v-5M6.2 13.5v-9M9.9 13.5v-6.5M13.5 13.5v-11"/>`,
	"left":     `<path d="M1.5 2.5h13v11h-13zM6 2.5v11"/>`,
	"chevron":  `<path d="m6 3.5 4.5 4.5L6 12.5"/>`,
	"close":    `<path d="m4 4 8 8M12 4l-8 8"/>`,
	"chat":     `<path d="M2 2.5h12v8.5H7l-3 2.8V11H2z"/>`,
	"stop":     `<path d="M4 4h8v8H4z" fill="currentColor"/>`,
	"text":     `<path d="M3 4h10M3 7h7M3 10h10M3 13h6"/>`,
	"code":     `<path d="M5.5 4.5 2 8l3.5 3.5M10.5 4.5 14 8l-3.5 3.5"/>`,
	"image":    `<path d="M2 3h12v10H2zM2.5 11.5 6 8l3 3 2-2 2.5 2.5"/><circle cx="10.5" cy="6" r="1"/>`,
	"gear":     `<circle cx="8" cy="8" r="2"/><path d="M8 1.8v2.4M8 11.8v2.4M1.8 8h2.4M11.8 8h2.4M3.6 3.6l1.7 1.7M10.7 10.7l1.7 1.7M12.4 3.6l-1.7 1.7M5.3 10.7l-1.7 1.7"/>`,
}

func icon(name string) template.HTML {
	return template.HTML(`<svg class="icon i-` + name + `" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">` + icons[name] + `</svg>`)
}

// fileIcon chooses by the name's ending.
func fileIcon(name string) template.HTML {
	base := strings.ToLower(path.Base(name))
	switch path.Ext(base) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".ico", ".avif":
		return icon("image")
	case ".html", ".htm", ".xml", ".go", ".js", ".mjs", ".ts", ".tsx", ".jsx", ".css", ".php", ".py", ".sh", ".sql", ".java", ".rs", ".c", ".rb":
		return icon("code")
	case ".json", ".yaml", ".yml", ".toml", ".mod", ".sum", ".conf", ".ini", ".lock", ".service":
		return icon("gear")
	}
	if strings.HasPrefix(base, ".") || base == "makefile" || strings.HasPrefix(base, "dockerfile") {
		return icon("gear")
	}
	return icon("text")
}
