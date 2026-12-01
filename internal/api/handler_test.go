package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/EdimarNogueira/agenda-autonomos/internal/agenda"
	"github.com/EdimarNogueira/agenda-autonomos/internal/api"
	"github.com/EdimarNogueira/agenda-autonomos/internal/memoria"
)

func novoServidor(t *testing.T) *httptest.Server {
	t.Helper()
	loc, _ := time.LoadLocation("America/Sao_Paulo")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := agenda.NovoServicoAgenda(memoria.NovoRepositorio(), nil, nil, loc, log)
	svc.Agora = func() time.Time { return time.Date(2026, 12, 7, 8, 0, 0, 0, loc) }
	srv := httptest.NewServer(api.NovoRoteador(svc, log))
	t.Cleanup(srv.Close)
	return srv
}

func chamar(t *testing.T, metodo, url string, corpo any, destino any) int {
	t.Helper()
	var r io.Reader
	if corpo != nil {
		b, _ := json.Marshal(corpo)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(metodo, url, r)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if destino != nil {
		if err := json.NewDecoder(resp.Body).Decode(destino); err != nil {
			t.Fatalf("resposta não é JSON: %v", err)
		}
	}
	return resp.StatusCode
}

func TestFluxoCompleto(t *testing.T) {
	srv := novoServidor(t)

	var prof struct {
		ID               int64  `json:"id"`
		Telefone         string `json:"telefone"`
		InicioExpediente string `json:"inicio_expediente"`
	}
	st := chamar(t, "POST", srv.URL+"/profissionais", map[string]any{
		"nome": "Studio da Carla", "telefone": "(61) 99999-1234",
		"inicio_expediente": "09:00", "fim_expediente": "12:00", "dias_atendimento": []int{1, 2, 3, 4, 5},
	}, &prof)
	if st != http.StatusCreated || prof.ID == 0 || prof.Telefone != "61999991234" || prof.InicioExpediente != "09:00" {
		t.Fatalf("criar profissional: status %d, %+v", st, prof)
	}

	var serv agenda.Servico
	st = chamar(t, "POST", srv.URL+"/profissionais/1/servicos", map[string]any{
		"nome": "Manicure", "duracao_min": 60, "preco_centavos": 3500,
	}, &serv)
	if st != http.StatusCreated || serv.ID == 0 {
		t.Fatalf("criar serviço: status %d", st)
	}

	var horarios struct {
		Horarios []struct {
			Hora string `json:"hora"`
		} `json:"horarios"`
	}
	st = chamar(t, "GET", srv.URL+"/profissionais/1/horarios?servico=2&data=2026-12-10", nil, &horarios)
	if st != http.StatusOK || len(horarios.Horarios) != 5 || horarios.Horarios[0].Hora != "09:00" {
		t.Fatalf("horários: status %d, %+v", st, horarios)
	}

	novo := map[string]any{
		"profissional_id": 1, "servico_id": 2, "cliente_nome": "Maria",
		"cliente_telefone": "61988887777", "inicio": "2026-12-10T09:00:00-03:00",
	}
	var ag agenda.Agendamento
	if st = chamar(t, "POST", srv.URL+"/agendamentos", novo, &ag); st != http.StatusCreated {
		t.Fatalf("agendar: status %d", st)
	}
	if st = chamar(t, "POST", srv.URL+"/agendamentos", novo, nil); st != http.StatusConflict {
		t.Errorf("agendamento duplicado deveria dar 409, deu %d", st)
	}

	var agendaDia []agenda.Agendamento
	if st = chamar(t, "GET", srv.URL+"/profissionais/1/agenda?data=2026-12-10", nil, &agendaDia); st != http.StatusOK || len(agendaDia) != 1 {
		t.Errorf("agenda do dia: status %d, %d itens", st, len(agendaDia))
	}

	if st = chamar(t, "DELETE", srv.URL+"/agendamentos/3", nil, nil); st != http.StatusOK {
		t.Errorf("cancelar: status %d", st)
	}
	if st = chamar(t, "DELETE", srv.URL+"/agendamentos/3", nil, nil); st != http.StatusConflict {
		t.Errorf("cancelar de novo deveria dar 409, deu %d", st)
	}
}

func TestErrosDeEntrada(t *testing.T) {
	srv := novoServidor(t)
	casos := []struct {
		nome   string
		metodo string
		url    string
		corpo  any
		status int
	}{
		{"profissional inexistente", "GET", "/profissionais/99", nil, http.StatusNotFound},
		{"id não numérico", "GET", "/profissionais/abc", nil, http.StatusBadRequest},
		{"JSON com campo desconhecido", "POST", "/profissionais", map[string]any{"xyz": 1}, http.StatusBadRequest},
		{"telefone inválido", "POST", "/profissionais", map[string]any{
			"nome": "X", "telefone": "123", "inicio_expediente": "09:00", "fim_expediente": "18:00", "dias_atendimento": []int{1},
		}, http.StatusBadRequest},
		{"horário sem serviço", "GET", "/profissionais/1/horarios?data=2026-12-10", nil, http.StatusBadRequest},
		{"método não permitido", "PUT", "/agendamentos/1", nil, http.StatusMethodNotAllowed},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if st := chamar(t, c.metodo, srv.URL+c.url, c.corpo, nil); st != c.status {
				t.Errorf("esperado %d, obtido %d", c.status, st)
			}
		})
	}
}

func TestPaginaEListaDeProfissionais(t *testing.T) {
	srv := novoServidor(t)
	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	corpo, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.Contains(corpo, []byte("Agenda para Autônomos")) {
		t.Fatalf("página inicial: status %d", resp.StatusCode)
	}
	if st := chamar(t, "GET", srv.URL+"/rota-inexistente", nil, nil); st != http.StatusNotFound {
		t.Errorf("rota inexistente deveria dar 404, deu %d", st)
	}
	for _, nome := range []string{"Zeca", "Ana"} {
		chamar(t, "POST", srv.URL+"/profissionais", map[string]any{
			"nome": nome, "telefone": "61999990000", "inicio_expediente": "08:00",
			"fim_expediente": "17:00", "dias_atendimento": []int{1},
		}, nil)
	}
	var lista []struct{ Nome string }
	if st := chamar(t, "GET", srv.URL+"/profissionais", nil, &lista); st != http.StatusOK || len(lista) != 2 || lista[0].Nome != "Ana" {
		t.Errorf("lista: status %d, %+v", st, lista)
	}
}
