// Package memoria implementa o repositório em memória, usado nos testes
// e para rodar a API sem banco (AGENDA_DB=memoria).
package memoria

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/EdimarNogueira/agenda-autonomos/internal/agenda"
)

type Repositorio struct {
	mu            sync.Mutex
	seq           int64
	profissionais map[int64]agenda.Profissional
	servicos      map[int64]agenda.Servico
	agendamentos  map[int64]agenda.Agendamento
}

func NovoRepositorio() *Repositorio {
	return &Repositorio{
		profissionais: map[int64]agenda.Profissional{},
		servicos:      map[int64]agenda.Servico{},
		agendamentos:  map[int64]agenda.Agendamento{},
	}
}

func (r *Repositorio) proximo() int64 { r.seq++; return r.seq }

func (r *Repositorio) CriarProfissional(_ context.Context, p *agenda.Profissional) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	p.ID = r.proximo()
	r.profissionais[p.ID] = *p
	return nil
}

func (r *Repositorio) BuscarProfissional(_ context.Context, id int64) (agenda.Profissional, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.profissionais[id]
	if !ok {
		return agenda.Profissional{}, agenda.ErrNaoEncontrado
	}
	return p, nil
}

func (r *Repositorio) ListarProfissionais(_ context.Context) ([]agenda.Profissional, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []agenda.Profissional{}
	for _, p := range r.profissionais {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Nome < out[j].Nome })
	return out, nil
}

func (r *Repositorio) CriarServico(_ context.Context, s *agenda.Servico) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	s.ID = r.proximo()
	r.servicos[s.ID] = *s
	return nil
}

func (r *Repositorio) BuscarServico(_ context.Context, id int64) (agenda.Servico, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.servicos[id]
	if !ok {
		return agenda.Servico{}, agenda.ErrNaoEncontrado
	}
	return s, nil
}

func (r *Repositorio) ListarServicos(_ context.Context, profissionalID int64) ([]agenda.Servico, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []agenda.Servico{}
	for _, s := range r.servicos {
		if s.ProfissionalID == profissionalID {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (r *Repositorio) CriarAgendamento(_ context.Context, a *agenda.Agendamento) error {
	r.mu.Lock() // o lock faz o papel do SELECT ... FOR UPDATE do MySQL
	defer r.mu.Unlock()
	novo := agenda.Intervalo{Inicio: a.Inicio, Fim: a.Fim}
	for _, x := range r.agendamentos {
		if x.ProfissionalID == a.ProfissionalID && x.Status == agenda.StatusConfirmado &&
			novo.Sobrepoe(agenda.Intervalo{Inicio: x.Inicio, Fim: x.Fim}) {
			return agenda.ErrConflito
		}
	}
	a.ID = r.proximo()
	r.agendamentos[a.ID] = *a
	return nil
}

func (r *Repositorio) BuscarAgendamento(_ context.Context, id int64) (agenda.Agendamento, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.agendamentos[id]
	if !ok {
		return agenda.Agendamento{}, agenda.ErrNaoEncontrado
	}
	return a, nil
}

func (r *Repositorio) ListarAgendamentos(_ context.Context, profissionalID int64, ini, fim time.Time) ([]agenda.Agendamento, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	janela := agenda.Intervalo{Inicio: ini, Fim: fim}
	out := []agenda.Agendamento{}
	for _, a := range r.agendamentos {
		if a.ProfissionalID == profissionalID && a.Status == agenda.StatusConfirmado &&
			janela.Sobrepoe(agenda.Intervalo{Inicio: a.Inicio, Fim: a.Fim}) {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Inicio.Before(out[j].Inicio) })
	return out, nil
}

func (r *Repositorio) CancelarAgendamento(_ context.Context, id int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.agendamentos[id]
	if !ok {
		return agenda.ErrNaoEncontrado
	}
	a.Status = agenda.StatusCancelado
	r.agendamentos[id] = a
	return nil
}
