// Package api expõe o serviço de agenda via HTTP/JSON usando só a biblioteca padrão
// (roteamento por método e caminho do Go 1.22+).
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/EdimarNogueira/agenda-autonomos/internal/agenda"
	"github.com/EdimarNogueira/agenda-autonomos/internal/web"
)

type Handler struct {
	svc *agenda.ServicoAgenda
	log *slog.Logger
}

// NovoRoteador devolve o http.Handler com todas as rotas e middlewares.
func NovoRoteador(svc *agenda.ServicoAgenda, log *slog.Logger) http.Handler {
	h := &Handler{svc: svc, log: log}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		responder(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.Handle("GET /{$}", web.Pagina())
	mux.HandleFunc("GET /profissionais", h.listarProfissionais)
	mux.HandleFunc("POST /profissionais", h.criarProfissional)
	mux.HandleFunc("GET /profissionais/{id}", h.buscarProfissional)
	mux.HandleFunc("POST /profissionais/{id}/servicos", h.criarServico)
	mux.HandleFunc("GET /profissionais/{id}/servicos", h.listarServicos)
	mux.HandleFunc("GET /profissionais/{id}/horarios", h.horariosLivres)
	mux.HandleFunc("GET /profissionais/{id}/agenda", h.agendaDoDia)
	mux.HandleFunc("POST /agendamentos", h.agendar)
	mux.HandleFunc("DELETE /agendamentos/{id}", h.cancelar)

	return recuperar(log, registrar(log, mux))
}

// ---------- DTOs: o formato da API é separado do domínio ----------

type profissionalDTO struct {
	ID               int64  `json:"id,omitempty"`
	Nome             string `json:"nome"`
	Telefone         string `json:"telefone"`
	InicioExpediente string `json:"inicio_expediente"` // "09:00"
	FimExpediente    string `json:"fim_expediente"`    // "18:00"
	DiasAtendimento  []int  `json:"dias_atendimento"`  // 0=dom ... 6=sáb
}

func paraDTO(p agenda.Profissional) profissionalDTO {
	dias := make([]int, len(p.DiasAtendimento))
	for i, d := range p.DiasAtendimento {
		dias[i] = int(d)
	}
	return profissionalDTO{
		ID: p.ID, Nome: p.Nome, Telefone: p.Telefone,
		InicioExpediente: minutosParaHora(p.InicioExpediente),
		FimExpediente:    minutosParaHora(p.FimExpediente),
		DiasAtendimento:  dias,
	}
}

func (d profissionalDTO) paraDominio() (agenda.Profissional, error) {
	ini, err1 := horaParaMinutos(d.InicioExpediente)
	fim, err2 := horaParaMinutos(d.FimExpediente)
	if err1 != nil || err2 != nil {
		return agenda.Profissional{}, agenda.ErrDadosInvalidos
	}
	dias := make([]time.Weekday, len(d.DiasAtendimento))
	for i, x := range d.DiasAtendimento {
		dias[i] = time.Weekday(x)
	}
	return agenda.Profissional{Nome: d.Nome, Telefone: d.Telefone, InicioExpediente: ini, FimExpediente: fim, DiasAtendimento: dias}, nil
}

func horaParaMinutos(s string) (int, error) {
	if s == "24:00" {
		return 24 * 60, nil
	}
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, err
	}
	return t.Hour()*60 + t.Minute(), nil
}

func minutosParaHora(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

// ---------- handlers ----------

func (h *Handler) criarProfissional(w http.ResponseWriter, r *http.Request) {
	var in profissionalDTO
	if !h.lerJSON(w, r, &in) {
		return
	}
	p, err := in.paraDominio()
	if err == nil {
		p, err = h.svc.CadastrarProfissional(r.Context(), p)
	}
	if err != nil {
		h.erro(w, err)
		return
	}
	responder(w, http.StatusCreated, paraDTO(p))
}

func (h *Handler) listarProfissionais(w http.ResponseWriter, r *http.Request) {
	lista, err := h.svc.ListarProfissionais(r.Context())
	if err != nil {
		h.erro(w, err)
		return
	}
	out := make([]profissionalDTO, len(lista))
	for i, p := range lista {
		out[i] = paraDTO(p)
	}
	responder(w, http.StatusOK, out)
}

func (h *Handler) buscarProfissional(w http.ResponseWriter, r *http.Request) {
	id, ok := h.idDoCaminho(w, r)
	if !ok {
		return
	}
	p, err := h.svc.BuscarProfissional(r.Context(), id)
	if err != nil {
		h.erro(w, err)
		return
	}
	responder(w, http.StatusOK, paraDTO(p))
}

func (h *Handler) criarServico(w http.ResponseWriter, r *http.Request) {
	id, ok := h.idDoCaminho(w, r)
	if !ok {
		return
	}
	var in agenda.Servico
	if !h.lerJSON(w, r, &in) {
		return
	}
	in.ProfissionalID = id
	s, err := h.svc.CadastrarServico(r.Context(), in)
	if err != nil {
		h.erro(w, err)
		return
	}
	responder(w, http.StatusCreated, s)
}

func (h *Handler) listarServicos(w http.ResponseWriter, r *http.Request) {
	id, ok := h.idDoCaminho(w, r)
	if !ok {
		return
	}
	lista, err := h.svc.ListarServicos(r.Context(), id)
	if err != nil {
		h.erro(w, err)
		return
	}
	responder(w, http.StatusOK, lista)
}

type horarioDTO struct {
	Hora   string    `json:"hora"`
	Inicio time.Time `json:"inicio"`
}

func (h *Handler) horariosLivres(w http.ResponseWriter, r *http.Request) {
	id, ok := h.idDoCaminho(w, r)
	if !ok {
		return
	}
	servicoID, err := strconv.ParseInt(r.URL.Query().Get("servico"), 10, 64)
	if err != nil {
		h.erro(w, agenda.ErrDadosInvalidos)
		return
	}
	data := r.URL.Query().Get("data")
	livres, err := h.svc.HorariosLivres(r.Context(), id, servicoID, data)
	if err != nil {
		h.erro(w, err)
		return
	}
	out := make([]horarioDTO, len(livres))
	for i, t := range livres {
		out[i] = horarioDTO{Hora: t.Format("15:04"), Inicio: t}
	}
	responder(w, http.StatusOK, map[string]any{"data": data, "horarios": out})
}

func (h *Handler) agendaDoDia(w http.ResponseWriter, r *http.Request) {
	id, ok := h.idDoCaminho(w, r)
	if !ok {
		return
	}
	lista, err := h.svc.AgendaDoDia(r.Context(), id, r.URL.Query().Get("data"))
	if err != nil {
		h.erro(w, err)
		return
	}
	responder(w, http.StatusOK, lista)
}

func (h *Handler) agendar(w http.ResponseWriter, r *http.Request) {
	var in agenda.NovoAgendamento
	if !h.lerJSON(w, r, &in) {
		return
	}
	a, err := h.svc.Agendar(r.Context(), in)
	if err != nil {
		h.erro(w, err)
		return
	}
	responder(w, http.StatusCreated, a)
}

func (h *Handler) cancelar(w http.ResponseWriter, r *http.Request) {
	id, ok := h.idDoCaminho(w, r)
	if !ok {
		return
	}
	a, err := h.svc.Cancelar(r.Context(), id)
	if err != nil {
		h.erro(w, err)
		return
	}
	responder(w, http.StatusOK, a)
}

// ---------- utilitários ----------

func (h *Handler) idDoCaminho(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		responder(w, http.StatusBadRequest, erroDTO{"id inválido"})
		return 0, false
	}
	return id, true
}

func (h *Handler) lerJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		responder(w, http.StatusBadRequest, erroDTO{"JSON inválido: " + err.Error()})
		return false
	}
	return true
}

type erroDTO struct {
	Erro string `json:"erro"`
}

func (h *Handler) erro(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, agenda.ErrNaoEncontrado):
		status = http.StatusNotFound
	case errors.Is(err, agenda.ErrConflito), errors.Is(err, agenda.ErrJaCancelado):
		status = http.StatusConflict
	case errors.Is(err, agenda.ErrDadosInvalidos):
		status = http.StatusBadRequest
	case errors.Is(err, agenda.ErrForaDoExpediente), errors.Is(err, agenda.ErrHorarioNoPassado):
		status = http.StatusUnprocessableEntity
	}
	if status == http.StatusInternalServerError {
		h.log.Error("erro interno", "erro", err)
		responder(w, status, erroDTO{"erro interno"})
		return
	}
	responder(w, status, erroDTO{err.Error()})
}

func responder(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
