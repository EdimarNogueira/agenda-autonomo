package agenda

import (
	"testing"
	"time"
)

var sp = func() *time.Location {
	l, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		panic(err)
	}
	return l
}()

func h(hora, min int) time.Time {
	// 10/12/2026 é uma quinta-feira
	return time.Date(2026, 12, 10, hora, min, 0, 0, sp)
}

func profissionalTeste() Profissional {
	return Profissional{
		ID: 1, Nome: "Ana", Telefone: "61999990000",
		InicioExpediente: 9 * 60, FimExpediente: 12 * 60,
		DiasAtendimento: []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday},
	}
}

func formatar(ts []time.Time) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.Format("15:04")
	}
	return out
}

func iguais(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestHorariosLivres(t *testing.T) {
	p := profissionalTeste()
	casos := []struct {
		nome     string
		duracao  time.Duration
		dia      time.Time
		ocupados []Intervalo
		agora    time.Time
		esperado []string
	}{
		{
			nome:     "agenda vazia, serviço de 1h",
			duracao:  time.Hour,
			dia:      h(0, 0),
			esperado: []string{"09:00", "09:30", "10:00", "10:30", "11:00"},
		},
		{
			nome:     "um horário ocupado no meio",
			duracao:  time.Hour,
			dia:      h(0, 0),
			ocupados: []Intervalo{{h(10, 0), h(10, 30)}},
			esperado: []string{"09:00", "10:30", "11:00"},
		},
		{
			nome:     "encostar no ocupado é permitido",
			duracao:  30 * time.Minute,
			dia:      h(0, 0),
			ocupados: []Intervalo{{h(9, 30), h(11, 30)}},
			esperado: []string{"09:00", "11:30"},
		},
		{
			nome:     "ocupados fora de ordem",
			duracao:  30 * time.Minute,
			dia:      h(0, 0),
			ocupados: []Intervalo{{h(11, 0), h(12, 0)}, {h(9, 0), h(10, 0)}},
			esperado: []string{"10:00", "10:30"},
		},
		{
			nome:     "não oferece horário que já passou",
			duracao:  time.Hour,
			dia:      h(0, 0),
			agora:    h(10, 15),
			esperado: []string{"10:30", "11:00"},
		},
		{
			nome:     "serviço maior que o expediente",
			duracao:  4 * time.Hour,
			dia:      h(0, 0),
			esperado: []string{},
		},
		{
			nome:     "domingo não atende",
			duracao:  time.Hour,
			dia:      time.Date(2026, 12, 13, 0, 0, 0, 0, sp),
			esperado: []string{},
		},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			got := formatar(HorariosLivres(p, c.duracao, c.dia, c.ocupados, c.agora, 30*time.Minute))
			if !iguais(got, c.esperado) {
				t.Errorf("esperado %v, obtido %v", c.esperado, got)
			}
		})
	}
}

func TestCabeNoExpediente(t *testing.T) {
	p := profissionalTeste()
	casos := []struct {
		nome string
		iv   Intervalo
		ok   bool
	}{
		{"dentro", Intervalo{h(9, 0), h(10, 0)}, true},
		{"termina exatamente no fim", Intervalo{h(11, 0), h(12, 0)}, true},
		{"passa do fim", Intervalo{h(11, 30), h(12, 30)}, false},
		{"começa antes", Intervalo{h(8, 30), h(9, 30)}, false},
		{"sábado", Intervalo{time.Date(2026, 12, 12, 9, 0, 0, 0, sp), time.Date(2026, 12, 12, 10, 0, 0, 0, sp)}, false},
	}
	for _, c := range casos {
		if got := CabeNoExpediente(p, c.iv); got != c.ok {
			t.Errorf("%s: esperado %v, obtido %v", c.nome, c.ok, got)
		}
	}
}

func TestNormalizarTelefone(t *testing.T) {
	casos := map[string]string{
		"(61) 99999-0000":   "61999990000",
		"+55 61 99999-0000": "61999990000",
		"6133334444":        "6133334444",
	}
	for entrada, esperado := range casos {
		got, err := NormalizarTelefone(entrada)
		if err != nil || got != esperado {
			t.Errorf("%q: esperado %q, obtido %q (erro %v)", entrada, esperado, got, err)
		}
	}
	for _, invalido := range []string{"", "123", "abc", "619999900001234"} {
		if _, err := NormalizarTelefone(invalido); err == nil {
			t.Errorf("%q deveria ser inválido", invalido)
		}
	}
}

func TestValidarProfissional(t *testing.T) {
	p := profissionalTeste()
	if err := p.Validar(); err != nil {
		t.Fatalf("profissional válido deu erro: %v", err)
	}
	p.FimExpediente = p.InicioExpediente
	if err := p.Validar(); err == nil {
		t.Error("expediente vazio deveria ser inválido")
	}
}
