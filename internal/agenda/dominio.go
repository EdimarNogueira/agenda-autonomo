// Package agenda contém as regras de negócio do agendamento:
// profissionais, serviços oferecidos, horários livres e agendamentos.
// Não depende de banco, HTTP nem Redis — esses detalhes ficam nos adaptadores.
package agenda

import (
	"errors"
	"regexp"
	"strings"
	"time"
)

// Erros de domínio. A camada HTTP traduz cada um para um status code.
var (
	ErrNaoEncontrado    = errors.New("registro não encontrado")
	ErrConflito         = errors.New("horário já ocupado")
	ErrForaDoExpediente = errors.New("horário fora do expediente do profissional")
	ErrHorarioNoPassado = errors.New("não é possível agendar no passado")
	ErrDadosInvalidos   = errors.New("dados inválidos")
	ErrJaCancelado      = errors.New("agendamento já cancelado")
)

// Profissional é o autônomo (manicure, barbeiro, personal etc.) dono da agenda.
type Profissional struct {
	ID       int64  `json:"id"`
	Nome     string `json:"nome"`
	Telefone string `json:"telefone"`
	// Expediente em minutos desde 00:00. Ex.: 9h = 540, 18h = 1080.
	InicioExpediente int `json:"inicio_expediente"`
	FimExpediente    int `json:"fim_expediente"`
	// Dias da semana em que atende (0 = domingo ... 6 = sábado).
	DiasAtendimento []time.Weekday `json:"dias_atendimento"`
}

// Servico é algo que o profissional oferece, com duração e preço.
type Servico struct {
	ID             int64  `json:"id"`
	ProfissionalID int64  `json:"profissional_id"`
	Nome           string `json:"nome"`
	DuracaoMin     int    `json:"duracao_min"`
	PrecoCentavos  int64  `json:"preco_centavos"`
}

// Status do agendamento.
type Status string

const (
	StatusConfirmado Status = "confirmado"
	StatusCancelado  Status = "cancelado"
)

// Agendamento é um horário reservado por um cliente.
type Agendamento struct {
	ID              int64     `json:"id"`
	ProfissionalID  int64     `json:"profissional_id"`
	ServicoID       int64     `json:"servico_id"`
	ClienteNome     string    `json:"cliente_nome"`
	ClienteTelefone string    `json:"cliente_telefone"`
	Inicio          time.Time `json:"inicio"`
	Fim             time.Time `json:"fim"`
	Status          Status    `json:"status"`
}

// Intervalo é um período [Inicio, Fim).
type Intervalo struct {
	Inicio time.Time
	Fim    time.Time
}

// Sobrepoe diz se dois intervalos se cruzam. Encostar (fim de um = início do outro) não conta.
func (i Intervalo) Sobrepoe(o Intervalo) bool {
	return i.Inicio.Before(o.Fim) && o.Inicio.Before(i.Fim)
}

var soDigitos = regexp.MustCompile(`\D`)

// NormalizarTelefone deixa só os dígitos e exige DDD + número (10 ou 11 dígitos),
// aceitando opcionalmente o 55 do Brasil na frente.
func NormalizarTelefone(tel string) (string, error) {
	d := soDigitos.ReplaceAllString(tel, "")
	if len(d) == 12 || len(d) == 13 {
		d = strings.TrimPrefix(d, "55")
	}
	if len(d) != 10 && len(d) != 11 {
		return "", ErrDadosInvalidos
	}
	return d, nil
}

// Validar confere os dados do profissional antes de salvar.
func (p *Profissional) Validar() error {
	p.Nome = strings.TrimSpace(p.Nome)
	if p.Nome == "" {
		return ErrDadosInvalidos
	}
	tel, err := NormalizarTelefone(p.Telefone)
	if err != nil {
		return err
	}
	p.Telefone = tel
	if p.InicioExpediente < 0 || p.FimExpediente > 24*60 || p.InicioExpediente >= p.FimExpediente {
		return ErrDadosInvalidos
	}
	if len(p.DiasAtendimento) == 0 {
		return ErrDadosInvalidos
	}
	for _, d := range p.DiasAtendimento {
		if d < time.Sunday || d > time.Saturday {
			return ErrDadosInvalidos
		}
	}
	return nil
}

// Validar confere os dados do serviço antes de salvar.
func (s *Servico) Validar() error {
	s.Nome = strings.TrimSpace(s.Nome)
	if s.Nome == "" || s.DuracaoMin <= 0 || s.DuracaoMin > 12*60 || s.PrecoCentavos < 0 {
		return ErrDadosInvalidos
	}
	return nil
}

// AtendeNoDia diz se o profissional trabalha naquele dia da semana.
func (p Profissional) AtendeNoDia(d time.Weekday) bool {
	for _, x := range p.DiasAtendimento {
		if x == d {
			return true
		}
	}
	return false
}

// Expediente devolve o intervalo de trabalho do profissional na data informada.
func (p Profissional) Expediente(dia time.Time) Intervalo {
	base := time.Date(dia.Year(), dia.Month(), dia.Day(), 0, 0, 0, 0, dia.Location())
	return Intervalo{
		Inicio: base.Add(time.Duration(p.InicioExpediente) * time.Minute),
		Fim:    base.Add(time.Duration(p.FimExpediente) * time.Minute),
	}
}
