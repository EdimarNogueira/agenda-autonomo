package agenda_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/EdimarNogueira/agenda-autonomos/internal/agenda"
	"github.com/EdimarNogueira/agenda-autonomos/internal/memoria"
)

// pubFake guarda os eventos publicados para o teste conferir.
type pubFake struct {
	mu      sync.Mutex
	eventos []agenda.Evento
}

func (p *pubFake) Publicar(_ context.Context, e agenda.Evento) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.eventos = append(p.eventos, e)
	return nil
}

// cacheFake conta quantas vezes o cache foi invalidado.
type cacheFake struct {
	dados       map[string][]time.Time
	invalidados int
}

func (c *cacheFake) chave(p int64, d string, s int64) string {
	return fmt.Sprintf("%d|%s|%d", p, d, s)
}
func (c *cacheFake) Buscar(_ context.Context, p int64, d string, s int64) ([]time.Time, bool, error) {
	h, ok := c.dados[c.chave(p, d, s)]
	return h, ok, nil
}
func (c *cacheFake) Guardar(_ context.Context, p int64, d string, s int64, h []time.Time) error {
	c.dados[c.chave(p, d, s)] = h
	return nil
}
func (c *cacheFake) Invalidar(_ context.Context, _ int64, _ string) error {
	c.invalidados++
	c.dados = map[string][]time.Time{}
	return nil
}

type cenario struct {
	svc   *agenda.ServicoAgenda
	pub   *pubFake
	cache *cacheFake
	prof  agenda.Profissional
	corte agenda.Servico
	loc   *time.Location
}

func novoCenario(t *testing.T) cenario {
	t.Helper()
	loc, _ := time.LoadLocation("America/Sao_Paulo")
	pub := &pubFake{}
	cache := &cacheFake{dados: map[string][]time.Time{}}
	svc := agenda.NovoServicoAgenda(memoria.NovoRepositorio(), cache, pub, loc, nil)
	// "agora" fixo: segunda, 07/12/2026 08:00
	svc.Agora = func() time.Time { return time.Date(2026, 12, 7, 8, 0, 0, 0, loc) }

	ctx := context.Background()
	prof, err := svc.CadastrarProfissional(ctx, agenda.Profissional{
		Nome: "Barbearia do João", Telefone: "(61) 98888-7777",
		InicioExpediente: 9 * 60, FimExpediente: 18 * 60,
		DiasAtendimento: []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday},
	})
	if err != nil {
		t.Fatal(err)
	}
	corte, err := svc.CadastrarServico(ctx, agenda.Servico{ProfissionalID: prof.ID, Nome: "Corte", DuracaoMin: 45, PrecoCentavos: 4000})
	if err != nil {
		t.Fatal(err)
	}
	return cenario{svc, pub, cache, prof, corte, loc}
}

func (c cenario) em(hora, min int) time.Time {
	return time.Date(2026, 12, 10, hora, min, 0, 0, c.loc)
}

func (c cenario) agendar(t *testing.T, ini time.Time) (agenda.Agendamento, error) {
	t.Helper()
	return c.svc.Agendar(context.Background(), agenda.NovoAgendamento{
		ProfissionalID: c.prof.ID, ServicoID: c.corte.ID,
		ClienteNome: "Maria", ClienteTelefone: "61 97777-6666", Inicio: ini,
	})
}

func TestAgendarComSucessoPublicaEventoEInvalidaCache(t *testing.T) {
	c := novoCenario(t)
	a, err := c.agendar(t, c.em(10, 0))
	if err != nil {
		t.Fatal(err)
	}
	if a.Fim != c.em(10, 45) || a.Status != agenda.StatusConfirmado || a.ClienteTelefone != "61977776666" {
		t.Errorf("agendamento inesperado: %+v", a)
	}
	if len(c.pub.eventos) != 1 || c.pub.eventos[0].Tipo != agenda.EventoCriado || c.pub.eventos[0].ServicoNome != "Corte" {
		t.Errorf("eventos inesperados: %+v", c.pub.eventos)
	}
	if c.cache.invalidados != 1 {
		t.Errorf("cache deveria ser invalidado 1 vez, foi %d", c.cache.invalidados)
	}
}

func TestAgendarRegrasDeNegocio(t *testing.T) {
	c := novoCenario(t)
	if _, err := c.agendar(t, c.em(10, 0)); err != nil {
		t.Fatal(err)
	}
	casos := []struct {
		nome string
		ini  time.Time
		erro error
	}{
		{"conflito com horário existente", c.em(10, 30), agenda.ErrConflito},
		{"fora do expediente", c.em(17, 30), agenda.ErrForaDoExpediente},
		{"no passado", time.Date(2026, 12, 7, 7, 0, 0, 0, c.loc), agenda.ErrHorarioNoPassado},
		{"domingo", time.Date(2026, 12, 13, 10, 0, 0, 0, c.loc), agenda.ErrForaDoExpediente},
	}
	for _, caso := range casos {
		t.Run(caso.nome, func(t *testing.T) {
			if _, err := c.agendar(t, caso.ini); !errors.Is(err, caso.erro) {
				t.Errorf("esperado %v, obtido %v", caso.erro, err)
			}
		})
	}
}

func TestAgendamentosSimultaneosSoUmGanha(t *testing.T) {
	c := novoCenario(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	sucessos := 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.agendar(t, c.em(14, 0)); err == nil {
				mu.Lock()
				sucessos++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if sucessos != 1 {
		t.Errorf("esperado 1 agendamento, obtidos %d", sucessos)
	}
}

func TestHorariosLivresUsaCacheEReflete(t *testing.T) {
	c := novoCenario(t)
	ctx := context.Background()
	antes, err := c.svc.HorariosLivres(ctx, c.prof.ID, c.corte.ID, "2026-12-10")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.cache.dados) != 1 {
		t.Fatal("resultado deveria ter ido para o cache")
	}
	if _, err := c.agendar(t, c.em(9, 0)); err != nil {
		t.Fatal(err)
	}
	depois, _ := c.svc.HorariosLivres(ctx, c.prof.ID, c.corte.ID, "2026-12-10")
	if len(depois) >= len(antes) || depois[0].Equal(c.em(9, 0)) {
		t.Errorf("9h deveria sair da lista após o agendamento: antes=%d depois=%d", len(antes), len(depois))
	}
}

func TestCancelarLiberaHorario(t *testing.T) {
	c := novoCenario(t)
	a, _ := c.agendar(t, c.em(15, 0))
	if _, err := c.svc.Cancelar(context.Background(), a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.svc.Cancelar(context.Background(), a.ID); !errors.Is(err, agenda.ErrJaCancelado) {
		t.Errorf("segundo cancelamento deveria falhar, obtido %v", err)
	}
	if _, err := c.agendar(t, c.em(15, 0)); err != nil {
		t.Errorf("horário deveria estar livre após cancelamento: %v", err)
	}
	if ultimo := c.pub.eventos[1]; ultimo.Tipo != agenda.EventoCancelado {
		t.Errorf("esperado evento de cancelamento, obtido %s", ultimo.Tipo)
	}
}

func TestServicoDeOutroProfissional(t *testing.T) {
	c := novoCenario(t)
	ctx := context.Background()
	outro, _ := c.svc.CadastrarProfissional(ctx, agenda.Profissional{
		Nome: "Outra", Telefone: "61911112222", InicioExpediente: 540, FimExpediente: 1080,
		DiasAtendimento: []time.Weekday{time.Thursday},
	})
	_, err := c.svc.Agendar(ctx, agenda.NovoAgendamento{
		ProfissionalID: outro.ID, ServicoID: c.corte.ID, ClienteNome: "Zé", ClienteTelefone: "61933334444", Inicio: c.em(10, 0),
	})
	if !errors.Is(err, agenda.ErrNaoEncontrado) {
		t.Errorf("esperado ErrNaoEncontrado, obtido %v", err)
	}
}
