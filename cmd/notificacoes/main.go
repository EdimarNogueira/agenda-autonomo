// Serviço de notificações: consome os eventos de agendamento do Redis Stream
// e envia as mensagens para cliente e profissional (por enquanto, simuladas no log).
//
// Variáveis de ambiente:
//
//	REDIS_ADDR  ex.: localhost:6379 (obrigatória)
//	CONSUMIDOR  nome desta instância no consumer group (padrão: hostname)
//	FUSO        padrão America/Sao_Paulo
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/redis/go-redis/v9"

	"github.com/EdimarNogueira/agenda-autonomos/internal/notificacao"
	"github.com/EdimarNogueira/agenda-autonomos/internal/redisx"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := rodar(log); err != nil {
		log.Error("serviço encerrado com erro", "erro", err)
		os.Exit(1)
	}
}

func rodar(log *slog.Logger) error {
	ctx, parar := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer parar()

	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		return errors.New("REDIS_ADDR é obrigatória")
	}
	fuso := os.Getenv("FUSO")
	if fuso == "" {
		fuso = "America/Sao_Paulo"
	}
	loc, err := time.LoadLocation(fuso)
	if err != nil {
		return err
	}
	nome := os.Getenv("CONSUMIDOR")
	if nome == "" {
		nome, _ = os.Hostname()
	}

	rdb := redis.NewClient(&redis.Options{Addr: addr})
	defer rdb.Close()
	if err := rdb.Ping(ctx).Err(); err != nil {
		return err
	}

	proc := notificacao.Processador{Enviador: notificacao.EnviadorLog{Log: log}, Local: loc}
	c := &redisx.Consumidor{RDB: rdb, Grupo: "notificacoes", Nome: nome, Log: log, Tratar: proc.Processar}

	log.Info("serviço de notificações ouvindo eventos", "stream", redisx.Stream, "consumidor", nome)
	return c.Rodar(ctx)
}
