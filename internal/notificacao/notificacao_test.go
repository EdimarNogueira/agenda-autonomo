package notificacao

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/EdimarNogueira/agenda-autonomos/internal/agenda"
)

type enviadorFake struct{ enviadas []Mensagem }

func (e *enviadorFake) Enviar(_ context.Context, m Mensagem) error {
	e.enviadas = append(e.enviadas, m)
	return nil
}

func evento(tipo string) agenda.Evento {
	loc, _ := time.LoadLocation("America/Sao_Paulo")
	return agenda.Evento{
		Tipo: tipo,
		Agendamento: agenda.Agendamento{
			ID: 7, ClienteNome: "Maria Souza", ClienteTelefone: "61977776666",
			Inicio: time.Date(2026, 12, 10, 14, 30, 0, 0, loc).UTC(), // chega em UTC, como viria do banco
		},
		ProfissionalNome: "Barbearia do João", ProfissionalTelefone: "61988887777", ServicoNome: "Corte",
	}
}

func TestMensagensDeAgendamentoCriado(t *testing.T) {
	loc, _ := time.LoadLocation("America/Sao_Paulo")
	msgs, err := MontarMensagens(evento(agenda.EventoCriado), loc)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 {
		t.Fatalf("esperadas 2 mensagens, obtidas %d", len(msgs))
	}
	cliente := msgs[0]
	esperado := "Olá, Maria! Seu horário de Corte com Barbearia do João está confirmado para quinta, 10/12 às 14h30."
	if cliente.Telefone != "61977776666" || cliente.Texto != esperado {
		t.Errorf("mensagem do cliente:\n  obtida:   %q\n  esperada: %q", cliente.Texto, esperado)
	}
	if msgs[1].Telefone != "61988887777" || !strings.Contains(msgs[1].Texto, "Maria Souza") {
		t.Errorf("mensagem do profissional inesperada: %+v", msgs[1])
	}
}

func TestProcessadorCancelamento(t *testing.T) {
	loc, _ := time.LoadLocation("America/Sao_Paulo")
	env := &enviadorFake{}
	payload, _ := json.Marshal(evento(agenda.EventoCancelado))
	if err := (Processador{Enviador: env, Local: loc}).Processar(context.Background(), payload); err != nil {
		t.Fatal(err)
	}
	if len(env.enviadas) != 2 || !strings.Contains(env.enviadas[0].Texto, "cancelado") {
		t.Errorf("mensagens inesperadas: %+v", env.enviadas)
	}
}

func TestProcessadorRejeitaEventoInvalido(t *testing.T) {
	p := Processador{Enviador: &enviadorFake{}, Local: time.UTC}
	if err := p.Processar(context.Background(), []byte("{")); err == nil {
		t.Error("JSON quebrado deveria dar erro")
	}
	payload, _ := json.Marshal(evento("outro.tipo"))
	if err := p.Processar(context.Background(), payload); err == nil {
		t.Error("tipo desconhecido deveria dar erro")
	}
}
