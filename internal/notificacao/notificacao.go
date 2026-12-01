// Package notificacao transforma eventos de agendamento em mensagens para o
// cliente e o profissional. O envio real (WhatsApp, SMS, e-mail) fica atrás da
// interface Enviador; por enquanto existe só o EnviadorLog, que escreve no log.
package notificacao

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/EdimarNogueira/agenda-autonomos/internal/agenda"
)

// Mensagem é o que será enviado para um telefone.
type Mensagem struct {
	Telefone string
	Texto    string
}

// Enviador é a porta de saída. Trocar por uma integração com a API do WhatsApp Business no futuro.
type Enviador interface {
	Enviar(ctx context.Context, m Mensagem) error
}

// EnviadorLog só registra a mensagem no log (útil em desenvolvimento).
type EnviadorLog struct{ Log *slog.Logger }

func (e EnviadorLog) Enviar(_ context.Context, m Mensagem) error {
	e.Log.Info("mensagem enviada (simulação)", "para", m.Telefone, "texto", m.Texto)
	return nil
}

var diasSemana = [...]string{"domingo", "segunda", "terça", "quarta", "quinta", "sexta", "sábado"}

func quando(t time.Time, loc *time.Location) string {
	t = t.In(loc)
	return fmt.Sprintf("%s, %s às %s", diasSemana[t.Weekday()], t.Format("02/01"), t.Format("15h04"))
}

// MontarMensagens gera as mensagens para cliente e profissional a partir do evento.
func MontarMensagens(e agenda.Evento, loc *time.Location) ([]Mensagem, error) {
	a := e.Agendamento
	primeiroNome := strings.Fields(a.ClienteNome + " ")[0]
	q := quando(a.Inicio, loc)

	switch e.Tipo {
	case agenda.EventoCriado:
		return []Mensagem{
			{a.ClienteTelefone, fmt.Sprintf("Olá, %s! Seu horário de %s com %s está confirmado para %s.", primeiroNome, e.ServicoNome, e.ProfissionalNome, q)},
			{e.ProfissionalTelefone, fmt.Sprintf("Novo agendamento: %s (%s) — %s, %s.", a.ClienteNome, a.ClienteTelefone, e.ServicoNome, q)},
		}, nil
	case agenda.EventoCancelado:
		return []Mensagem{
			{a.ClienteTelefone, fmt.Sprintf("Olá, %s. Seu horário de %s com %s em %s foi cancelado.", primeiroNome, e.ServicoNome, e.ProfissionalNome, q)},
			{e.ProfissionalTelefone, fmt.Sprintf("Cancelado: %s — %s, %s. O horário voltou a ficar livre.", a.ClienteNome, e.ServicoNome, q)},
		}, nil
	default:
		return nil, fmt.Errorf("tipo de evento desconhecido: %q", e.Tipo)
	}
}

// Processador recebe o evento cru (JSON) vindo da fila e dispara as mensagens.
type Processador struct {
	Enviador Enviador
	Local    *time.Location
}

func (p Processador) Processar(ctx context.Context, payload []byte) error {
	var e agenda.Evento
	if err := json.Unmarshal(payload, &e); err != nil {
		return fmt.Errorf("evento inválido: %w", err)
	}
	msgs, err := MontarMensagens(e, p.Local)
	if err != nil {
		return err
	}
	for _, m := range msgs {
		if err := p.Enviador.Enviar(ctx, m); err != nil {
			return err
		}
	}
	return nil
}
