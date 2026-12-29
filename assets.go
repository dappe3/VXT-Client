package main

import (
	"embed"
	"encoding/base64"
	"strings"
)

//go:embed web licenses
var resources embed.FS

func embedded(name string) string {
	data, e := resources.ReadFile(name)
	if e != nil {
		panic(e)
	}
	return string(data)
}
func document(key string) string {
	page := strings.NewReplacer("@@CSS@@", embedded("web/app.css"), "@@JS@@", embedded("web/app.js")).Replace(embedded("web/index.html"))
	files, _ := resources.ReadDir("web")
	for _, file := range files {
		name := file.Name()
		if strings.HasSuffix(name, ".webp") || strings.HasSuffix(name, ".woff2") {
			data, _ := resources.ReadFile("web/" + name)
			page = strings.ReplaceAll(page, "@@"+name+"@@", base64.StdEncoding.EncodeToString(data))
		}
	}
	return strings.ReplaceAll(page, "@@KEY@@", key)
}
func notices() []byte {
	var s strings.Builder
	files, _ := resources.ReadDir("licenses")
	for _, file := range files {
		s.WriteString("\n\n--- " + file.Name() + " ---\n\n")
		s.WriteString(embedded("licenses/" + file.Name()))
	}
	return []byte(s.String())
}
