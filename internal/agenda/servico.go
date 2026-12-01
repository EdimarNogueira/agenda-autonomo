package agenda

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"
)

// Repositorio é a porta de persistência. Implementações: MySQL (produção) e memória (testes).
type Repositorio interface {
	CriarProfissional(ctx context.Context, p *Profissional) error
	BuscarProfissional(ctx context.Context, id int64) (Profissional, error)
	ListarProfissionais(ctx context.Context) ([]Profissional, error)
	CriarServico(ctx context.Context, s *Servico) error
	BuscarServico(ctx context.Context, id int64) (Servico, error)
	ListarServicos(ctx context.Context, profissionalID int64) ([]Servico, error)
	// CriarAgendamento grava o agendamento só se não houver conflito com outro
	// agendamento confirmado do mesmo profissional; caso haja, devolve ErrConflito.
	// A checagem e a gravação precisam ser atômicas (duas pessoas clicando ao mesmo tempo).
	CriarAgendamento(ctx context.Context, a *Agendamento) error
	BuscarAgendamento(ctx context.Context, id int64) (Agendamento, error)
	// ListarAgendamentos devolve os agendamentos confirmados que cruzam [ini, fim).
	ListarAgendamentos(ctx context.Context, profissionalID int64, ini, fim time.Time) ([]Agendamento, error)
	CancelarAgendamento(ctx context.Context, id int64) error
}

// CacheHorarios guarda o resultado do cálculo de horários livres (Redis em produção).
type CacheHorarios interface {
	Buscar(ctx context.Context, profissionalID int64, data string, servicoID int64) ([]time.Time, bool, error)
	Guardar(ctx context.Context, profissionalID int64, data string, servicoID int64, h []time.Time) error
	Invalidar(ctx context.Context, profissionalID int64, data string) error
}

// Tipos de evento publicados para os outros serviços.
const (
	EventoCriado    = "agendamento.criado"
	EventoCancelado = "agendamento.cancelado"
)

// Evento é o que o serviço de notificações recebe.
type Evento struct {
	Tipo                 string      `json:"tipo"`
	Agendamento          Agendamento `json:"agendamento"`
	ProfissionalNome     string      `json:"profissional_nome"`
	ProfissionalTelefone string      `json:"profissional_telefone"`
	ServicoNome          string      `json:"servico_nome"`
}

// Publicador envia eventos para fora (Redis Streams em produção).
type Publicador interface {
	Publicar(ctx context.Context, e Evento) error
}

// Servico de aplicação: orquestra regras, repositório, cache e eventos.
type ServicoAgenda struct {
	Repo   Repositorio
	Cache  CacheHorarios // opcional
	Pub    Publicador    // opcional
	Local  *time.Location
	Agora  func() time.Time
	Passo  time.Duration
	Logger *slog.Logger
}

// NovoServicoAgenda monta o serviço com valores padrão.
func NovoServicoAgenda(repo Repositorio, cache CacheHorarios, pub Publicador, loc *time.Location, log *slog.Logger) *ServicoAgenda {
	if log == nil {
		log = slog.Default()
	}
	return &ServicoAgenda{Repo: repo, Cache: cache, Pub: pub, Local: loc, Agora: time.Now, Passo: PassoPadrao, Logger: log}
}

const formatoData = "2006-01-02"

func (s *ServicoAgenda) CadastrarProfissional(ctx context.Context, p Profissional) (Profissional, error) {
	if err := p.Validar(); err != nil {
		return Profissional{}, err
	}
	if err := s.Repo.CriarProfissional(ctx, &p); err != nil {
		return Profissional{}, err
	}
	return p, nil
}

func (s *ServicoAgenda) BuscarProfissional(ctx context.Context, id int64) (Profissional, error) {
	return s.Repo.BuscarProfissional(ctx, id)
}

func (s *ServicoAgenda) ListarProfissionais(ctx context.Context) ([]Profissional, error) {
	return s.Repo.ListarProfissionais(ctx)
}

func (s *ServicoAgenda) CadastrarServico(ctx context.Context, sv Servico) (Servico, error) {
	if err := sv.Validar(); err != nil {
		return Servico{}, err
	}
	if _, err := s.Repo.BuscarProfissional(ctx, sv.ProfissionalID); err != nil {
		return Servico{}, err
	}
	if err := s.Repo.CriarServico(ctx, &sv); err != nil {
		return Servico{}, err
	}
	return sv, nil
}

func (s *ServicoAgenda) ListarServicos(ctx context.Context, profissionalID int64) ([]Servico, error) {
	if _, err := s.Repo.BuscarProfissional(ctx, profissionalID); err != nil {
		return nil, err
	}
	return s.Repo.ListarServicos(ctx, profissionalID)
}

// HorariosLivres devolve os horários disponíveis para um serviço numa data (AAAA-MM-DD).
func (s *ServicoAgenda) HorariosLivres(ctx context.Context, profissionalID, servicoID int64, data string) ([]time.Time, error) {
	dia, err := time.ParseInLocation(formatoData, data, s.Local)
	if err != nil {
		return nil, ErrDadosInvalidos
	}
	p, sv, err := s.profissionalEServico(ctx, profissionalID, servicoID)
	if err != nil {
		return nil, err
	}

	if s.Cache != nil {
		if h, ok, err := s.Cache.Buscar(ctx, profissionalID, data, servicoID); err == nil && ok {
			return filtrarPassados(h, s.Agora()), nil
		} else if err != nil {
			s.Logger.Warn("cache indisponível, calculando direto", "erro", err)
		}
	}

	exp := p.Expediente(dia)
	ags, err := s.Repo.ListarAgendamentos(ctx, profissionalID, exp.Inicio, exp.Fim)
	if err != nil {
		return nil, err
	}
	ocupados := make([]Intervalo, 0, len(ags))
	for _, a := range ags {
		ocupados = append(ocupados, Intervalo{Inicio: a.Inicio, Fim: a.Fim})
	}
	// Calcula sem o filtro de "agora" para o cache valer o dia todo; o filtro é aplicado na saída.
	h := HorariosLivres(p, time.Duration(sv.DuracaoMin)*time.Minute, dia, ocupados, time.Time{}, s.Passo)

	if s.Cache != nil {
		if err := s.Cache.Guardar(ctx, profissionalID, data, servicoID, h); err != nil {
			s.Logger.Warn("não foi possível gravar no cache", "erro", err)
		}
	}
	return filtrarPassados(h, s.Agora()), nil
}

// NovoAgendamento é o que o cliente envia para reservar.
type NovoAgendamento struct {
	ProfissionalID  int64     `json:"profissional_id"`
	ServicoID       int64     `json:"servico_id"`
	ClienteNome     string    `json:"cliente_nome"`
	ClienteTelefone string    `json:"cliente_telefone"`
	Inicio          time.Time `json:"inicio"`
}

func (s *ServicoAgenda) Agendar(ctx context.Context, n NovoAgendamento) (Agendamento, error) {
	nome := strings.TrimSpace(n.ClienteNome)
	tel, err := NormalizarTelefone(n.ClienteTelefone)
	if err != nil || nome == "" || n.Inicio.IsZero() {
		return Agendamento{}, ErrDadosInvalidos
	}
	p, sv, err := s.profissionalEServico(ctx, n.ProfissionalID, n.ServicoID)
	if err != nil {
		return Agendamento{}, err
	}

	inicio := n.Inicio.In(s.Local)
	if inicio.Before(s.Agora()) {
		return Agendamento{}, ErrHorarioNoPassado
	}
	iv := Intervalo{Inicio: inicio, Fim: inicio.Add(time.Duration(sv.DuracaoMin) * time.Minute)}
	if !CabeNoExpediente(p, iv) {
		return Agendamento{}, ErrForaDoExpediente
	}

	a := Agendamento{
		ProfissionalID:  p.ID,
		ServicoID:       sv.ID,
		ClienteNome:     nome,
		ClienteTelefone: tel,
		Inicio:          iv.Inicio,
		Fim:             iv.Fim,
		Status:          StatusConfirmado,
	}
	if err := s.Repo.CriarAgendamento(ctx, &a); err != nil {
		return Agendamento{}, err
	}

	s.invalidarCache(ctx, p.ID, a.Inicio)
	s.publicar(ctx, Evento{Tipo: EventoCriado, Agendamento: a, ProfissionalNome: p.Nome, ProfissionalTelefone: p.Telefone, ServicoNome: sv.Nome})
	return a, nil
}

func (s *ServicoAgenda) Cancelar(ctx context.Context, id int64) (Agendamento, error) {
	a, err := s.Repo.BuscarAgendamento(ctx, id)
	if err != nil {
		return Agendamento{}, err
	}
	if a.Status == StatusCancelado {
		return Agendamento{}, ErrJaCancelado
	}
	if err := s.Repo.CancelarAgendamento(ctx, id); err != nil {
		return Agendamento{}, err
	}
	a.Status = StatusCancelado

	s.invalidarCache(ctx, a.ProfissionalID, a.Inicio)
	p, sv, err := s.profissionalEServico(ctx, a.ProfissionalID, a.ServicoID)
	if err == nil {
		s.publicar(ctx, Evento{Tipo: EventoCancelado, Agendamento: a, ProfissionalNome: p.Nome, ProfissionalTelefone: p.Telefone, ServicoNome: sv.Nome})
	}
	return a, nil
}

// AgendaDoDia lista os agendamentos confirmados de um profissional numa data.
func (s *ServicoAgenda) AgendaDoDia(ctx context.Context, profissionalID int64, data string) ([]Agendamento, error) {
	dia, err := time.ParseInLocation(formatoData, data, s.Local)
	if err != nil {
		return nil, ErrDadosInvalidos
	}
	if _, err := s.Repo.BuscarProfissional(ctx, profissionalID); err != nil {
		return nil, err
	}
	return s.Repo.ListarAgendamentos(ctx, profissionalID, dia, dia.AddDate(0, 0, 1))
}

func (s *ServicoAgenda) profissionalEServico(ctx context.Context, profissionalID, servicoID int64) (Profissional, Servico, error) {
	p, err := s.Repo.BuscarProfissional(ctx, profissionalID)
	if err != nil {
		return Profissional{}, Servico{}, err
	}
	sv, err := s.Repo.BuscarServico(ctx, servicoID)
	if err != nil {
		return Profissional{}, Servico{}, err
	}
	if sv.ProfissionalID != p.ID {
		return Profissional{}, Servico{}, ErrNaoEncontrado
	}
	return p, sv, nil
}

func (s *ServicoAgenda) invalidarCache(ctx context.Context, profissionalID int64, dia time.Time) {
	if s.Cache == nil {
		return
	}
	if err := s.Cache.Invalidar(ctx, profissionalID, dia.In(s.Local).Format(formatoData)); err != nil {
		s.Logger.Warn("falha ao invalidar cache", "erro", err)
	}
}

// publicar não derruba a requisição se o broker estiver fora: o agendamento já foi gravado.
// Melhoria futura: padrão Outbox para garantir a entrega.
func (s *ServicoAgenda) publicar(ctx context.Context, e Evento) {
	if s.Pub == nil {
		return
	}
	if err := s.Pub.Publicar(ctx, e); err != nil {
		s.Logger.Error("falha ao publicar evento", "tipo", e.Tipo, "agendamento", e.Agendamento.ID, "erro", err)
	}
}

func filtrarPassados(h []time.Time, agora time.Time) []time.Time {
	out := make([]time.Time, 0, len(h))
	for _, t := range h {
		if !t.Before(agora) {
			out = append(out, t)
		}
	}
	return out
}

// EhErroDeDominio ajuda a camada HTTP a separar erro de negócio de erro interno.
func EhErroDeDominio(err error) bool {
	for _, e := range []error{ErrNaoEncontrado, ErrConflito, ErrForaDoExpediente, ErrHorarioNoPassado, ErrDadosInvalidos, ErrJaCancelado} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}
