// Serviço de agenda: API HTTP para profissionais, serviços, horários e agendamentos.
//
// Variáveis de ambiente:
//
//	PORTA       porta HTTP (padrão 8080)
//	MYSQL_DSN   ex.: agenda:agenda@tcp(localhost:3306)/agenda?parseTime=true&loc=UTC
//	            vazio = repositório em memória (bom para testar rápido)
//	REDIS_ADDR  ex.: localhost:6379 — vazio = sem cache e sem eventos
//	FUSO        padrão America/Sao_Paulo
package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // embute a base de fusos (a imagem Docker é mínima)

	_ "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"

	"github.com/EdimarNogueira/agenda-autonomos/internal/agenda"
	"github.com/EdimarNogueira/agenda-autonomos/internal/api"
	"github.com/EdimarNogueira/agenda-autonomos/internal/memoria"
	"github.com/EdimarNogueira/agenda-autonomos/internal/mysql"
	"github.com/EdimarNogueira/agenda-autonomos/internal/redisx"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := rodar(log); err != nil {
		log.Error("serviço encerrado com erro", "erro", err)
		os.Exit(1)
	}
}

func env(chave, padrao string) string {
	if v := os.Getenv(chave); v != "" {
		return v
	}
	return padrao
}

func rodar(log *slog.Logger) error {
	ctx, parar := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer parar()

	loc, err := time.LoadLocation(env("FUSO", "America/Sao_Paulo"))
	if err != nil {
		return err
	}

	var repo agenda.Repositorio = memoria.NovoRepositorio()
	if dsn := os.Getenv("MYSQL_DSN"); dsn != "" {
		db, err := conectarMySQL(ctx, dsn, log)
		if err != nil {
			return err
		}
		defer db.Close()
		repo = mysql.NovoRepositorio(db, loc)
		log.Info("usando MySQL")
	} else {
		log.Warn("MYSQL_DSN vazio: usando repositório em memória")
	}

	var cache agenda.CacheHorarios
	var pub agenda.Publicador
	if addr := os.Getenv("REDIS_ADDR"); addr != "" {
		rdb := redis.NewClient(&redis.Options{Addr: addr})
		defer rdb.Close()
		if err := rdb.Ping(ctx).Err(); err != nil {
			return err
		}
		cache = redisx.NovoCache(rdb, 2*time.Minute)
		pub = redisx.NovoPublicador(rdb)
		log.Info("usando Redis", "addr", addr)
	}

	svc := agenda.NovoServicoAgenda(repo, cache, pub, loc, log)
	srv := &http.Server{
		Addr:              ":" + env("PORTA", "8080"),
		Handler:           api.NovoRoteador(svc, log),
		ReadHeaderTimeout: 5 * time.Second,
	}

	erros := make(chan error, 1)
	go func() {
		log.Info("API da agenda no ar", "addr", srv.Addr)
		erros <- srv.ListenAndServe()
	}()

	select {
	case err := <-erros:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("desligando com calma...")
		desligar, cancelar := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancelar()
		return srv.Shutdown(desligar)
	}
	return nil
}

// conectarMySQL tenta por até 30s: no docker-compose o banco pode demorar a subir.
func conectarMySQL(ctx context.Context, dsn string, log *slog.Logger) (*sql.DB, error) {
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)

	limite := time.Now().Add(30 * time.Second)
	for {
		if err = db.PingContext(ctx); err == nil {
			return db, nil
		}
		if time.Now().After(limite) || ctx.Err() != nil {
			db.Close()
			return nil, err
		}
		log.Info("aguardando MySQL...", "erro", err)
		time.Sleep(2 * time.Second)
	}
}
