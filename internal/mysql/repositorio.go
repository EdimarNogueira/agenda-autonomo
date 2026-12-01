// Package mysql implementa agenda.Repositorio com database/sql.
// O driver (github.com/go-sql-driver/mysql) é importado no main.
// DSN esperado: usuario:senha@tcp(host:3306)/agenda?parseTime=true&loc=UTC
package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/EdimarNogueira/agenda-autonomos/internal/agenda"
)

type Repositorio struct {
	db  *sql.DB
	loc *time.Location // fuso usado para devolver as datas (no banco tudo fica em UTC)
}

func NovoRepositorio(db *sql.DB, loc *time.Location) *Repositorio {
	return &Repositorio{db: db, loc: loc}
}

func diasParaTexto(d []time.Weekday) string {
	partes := make([]string, len(d))
	for i, x := range d {
		partes[i] = strconv.Itoa(int(x))
	}
	return strings.Join(partes, ",")
}

func textoParaDias(s string) ([]time.Weekday, error) {
	var out []time.Weekday
	for _, p := range strings.Split(s, ",") {
		if p == "" {
			continue
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil, fmt.Errorf("dias_atendimento inválido %q: %w", s, err)
		}
		out = append(out, time.Weekday(n))
	}
	return out, nil
}

func naoEncontrado(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return agenda.ErrNaoEncontrado
	}
	return err
}

func (r *Repositorio) CriarProfissional(ctx context.Context, p *agenda.Profissional) error {
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO profissionais (nome, telefone, inicio_expediente, fim_expediente, dias_atendimento)
		 VALUES (?, ?, ?, ?, ?)`,
		p.Nome, p.Telefone, p.InicioExpediente, p.FimExpediente, diasParaTexto(p.DiasAtendimento))
	if err != nil {
		return err
	}
	p.ID, err = res.LastInsertId()
	return err
}

func (r *Repositorio) BuscarProfissional(ctx context.Context, id int64) (agenda.Profissional, error) {
	var p agenda.Profissional
	var dias string
	err := r.db.QueryRowContext(ctx,
		`SELECT id, nome, telefone, inicio_expediente, fim_expediente, dias_atendimento
		 FROM profissionais WHERE id = ?`, id).
		Scan(&p.ID, &p.Nome, &p.Telefone, &p.InicioExpediente, &p.FimExpediente, &dias)
	if err != nil {
		return agenda.Profissional{}, naoEncontrado(err)
	}
	p.DiasAtendimento, err = textoParaDias(dias)
	return p, err
}

func (r *Repositorio) ListarProfissionais(ctx context.Context) ([]agenda.Profissional, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, nome, telefone, inicio_expediente, fim_expediente, dias_atendimento
		 FROM profissionais ORDER BY nome`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []agenda.Profissional{}
	for rows.Next() {
		var p agenda.Profissional
		var dias string
		if err := rows.Scan(&p.ID, &p.Nome, &p.Telefone, &p.InicioExpediente, &p.FimExpediente, &dias); err != nil {
			return nil, err
		}
		if p.DiasAtendimento, err = textoParaDias(dias); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *Repositorio) CriarServico(ctx context.Context, s *agenda.Servico) error {
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO servicos (profissional_id, nome, duracao_min, preco_centavos) VALUES (?, ?, ?, ?)`,
		s.ProfissionalID, s.Nome, s.DuracaoMin, s.PrecoCentavos)
	if err != nil {
		return err
	}
	s.ID, err = res.LastInsertId()
	return err
}

func (r *Repositorio) BuscarServico(ctx context.Context, id int64) (agenda.Servico, error) {
	var s agenda.Servico
	err := r.db.QueryRowContext(ctx,
		`SELECT id, profissional_id, nome, duracao_min, preco_centavos FROM servicos WHERE id = ?`, id).
		Scan(&s.ID, &s.ProfissionalID, &s.Nome, &s.DuracaoMin, &s.PrecoCentavos)
	return s, naoEncontrado(err)
}

func (r *Repositorio) ListarServicos(ctx context.Context, profissionalID int64) ([]agenda.Servico, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, profissional_id, nome, duracao_min, preco_centavos
		 FROM servicos WHERE profissional_id = ? ORDER BY id`, profissionalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []agenda.Servico{}
	for rows.Next() {
		var s agenda.Servico
		if err := rows.Scan(&s.ID, &s.ProfissionalID, &s.Nome, &s.DuracaoMin, &s.PrecoCentavos); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// CriarAgendamento trava a linha do profissional (SELECT ... FOR UPDATE) para que dois
// clientes não reservem o mesmo horário ao mesmo tempo; depois confere conflito e grava.
func (r *Repositorio) CriarAgendamento(ctx context.Context, a *agenda.Agendamento) (err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	var trava int64
	if err = tx.QueryRowContext(ctx, `SELECT id FROM profissionais WHERE id = ? FOR UPDATE`, a.ProfissionalID).Scan(&trava); err != nil {
		return naoEncontrado(err)
	}

	var conflitos int
	err = tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM agendamentos
		 WHERE profissional_id = ? AND status = 'confirmado' AND inicio < ? AND fim > ?`,
		a.ProfissionalID, a.Fim.UTC(), a.Inicio.UTC()).Scan(&conflitos)
	if err != nil {
		return err
	}
	if conflitos > 0 {
		return agenda.ErrConflito
	}

	res, err := tx.ExecContext(ctx,
		`INSERT INTO agendamentos (profissional_id, servico_id, cliente_nome, cliente_telefone, inicio, fim, status)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		a.ProfissionalID, a.ServicoID, a.ClienteNome, a.ClienteTelefone, a.Inicio.UTC(), a.Fim.UTC(), string(a.Status))
	if err != nil {
		return err
	}
	if a.ID, err = res.LastInsertId(); err != nil {
		return err
	}
	return tx.Commit()
}

const colunasAgendamento = `id, profissional_id, servico_id, cliente_nome, cliente_telefone, inicio, fim, status`

func (r *Repositorio) scanAgendamento(sc interface{ Scan(...any) error }) (agenda.Agendamento, error) {
	var a agenda.Agendamento
	var status string
	if err := sc.Scan(&a.ID, &a.ProfissionalID, &a.ServicoID, &a.ClienteNome, &a.ClienteTelefone, &a.Inicio, &a.Fim, &status); err != nil {
		return agenda.Agendamento{}, err
	}
	a.Inicio, a.Fim, a.Status = a.Inicio.In(r.loc), a.Fim.In(r.loc), agenda.Status(status)
	return a, nil
}

func (r *Repositorio) BuscarAgendamento(ctx context.Context, id int64) (agenda.Agendamento, error) {
	a, err := r.scanAgendamento(r.db.QueryRowContext(ctx,
		`SELECT `+colunasAgendamento+` FROM agendamentos WHERE id = ?`, id))
	return a, naoEncontrado(err)
}

func (r *Repositorio) ListarAgendamentos(ctx context.Context, profissionalID int64, ini, fim time.Time) ([]agenda.Agendamento, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+colunasAgendamento+` FROM agendamentos
		 WHERE profissional_id = ? AND status = 'confirmado' AND inicio < ? AND fim > ?
		 ORDER BY inicio`, profissionalID, fim.UTC(), ini.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []agenda.Agendamento{}
	for rows.Next() {
		a, err := r.scanAgendamento(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r *Repositorio) CancelarAgendamento(ctx context.Context, id int64) error {
	res, err := r.db.ExecContext(ctx, `UPDATE agendamentos SET status = 'cancelado' WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return agenda.ErrNaoEncontrado
	}
	return nil
}
