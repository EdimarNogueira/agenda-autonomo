package api

import (
	"log/slog"
	"net/http"
	"time"
)

type gravadorStatus struct {
	http.ResponseWriter
	status int
}

func (g *gravadorStatus) WriteHeader(s int) {
	g.status = s
	g.ResponseWriter.WriteHeader(s)
}

// registrar loga método, caminho, status e duração de cada requisição.
func registrar(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ini := time.Now()
		g := &gravadorStatus{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(g, r)
		log.Info("http", "metodo", r.Method, "caminho", r.URL.Path, "status", g.status, "duracao_ms", time.Since(ini).Milliseconds())
	})
}

// recuperar evita que um panic derrube o servidor.
func recuperar(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Error("panic", "valor", rec, "caminho", r.URL.Path)
				responder(w, http.StatusInternalServerError, erroDTO{"erro interno"})
			}
		}()
		next.ServeHTTP(w, r)
	})
}
