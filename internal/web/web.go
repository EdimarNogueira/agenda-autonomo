// Package web serve a interface da agenda (uma página HTML embutida no binário).
package web

import (
	_ "embed"
	"net/http"
)

//go:embed index.html
var index []byte

// Pagina devolve o handler que entrega a interface web.
func Pagina() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(index)
	})
}
