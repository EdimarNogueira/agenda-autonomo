// Package redisx reúne os usos do Redis no projeto:
//   - Cache dos horários livres (hash por profissional+dia, com TTL)
//   - Publicação de eventos em um Redis Stream
//   - Consumo do stream com consumer group (usado pelo serviço de notificações)
package redisx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/EdimarNogueira/agenda-autonomos/internal/agenda"
	"github.com/redis/go-redis/v9"
)

// Stream onde os eventos de agendamento são publicados.
const Stream = "agendamentos"

// ---------- Cache ----------

// Cache implementa agenda.CacheHorarios.
// Chave: horarios:{profissional}:{data} → hash { servicoID: JSON com os horários }.
// Assim, invalidar o dia inteiro de um profissional é um único DEL.
type Cache struct {
	rdb *redis.Client
	ttl time.Duration
}

func NovoCache(rdb *redis.Client, ttl time.Duration) *Cache { return &Cache{rdb: rdb, ttl: ttl} }

func chaveHorarios(profissionalID int64, data string) string {
	return fmt.Sprintf("horarios:%d:%s", profissionalID, data)
}

func (c *Cache) Buscar(ctx context.Context, profissionalID int64, data string, servicoID int64) ([]time.Time, bool, error) {
	v, err := c.rdb.HGet(ctx, chaveHorarios(profissionalID, data), fmt.Sprint(servicoID)).Result()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var h []time.Time
	if err := json.Unmarshal([]byte(v), &h); err != nil {
		return nil, false, err
	}
	return h, true, nil
}

func (c *Cache) Guardar(ctx context.Context, profissionalID int64, data string, servicoID int64, h []time.Time) error {
	b, err := json.Marshal(h)
	if err != nil {
		return err
	}
	chave := chaveHorarios(profissionalID, data)
	pipe := c.rdb.TxPipeline()
	pipe.HSet(ctx, chave, fmt.Sprint(servicoID), string(b))
	pipe.Expire(ctx, chave, c.ttl)
	_, err = pipe.Exec(ctx)
	return err
}

func (c *Cache) Invalidar(ctx context.Context, profissionalID int64, data string) error {
	return c.rdb.Del(ctx, chaveHorarios(profissionalID, data)).Err()
}

// ---------- Publicador ----------

// Publicador implementa agenda.Publicador gravando no Redis Stream.
type Publicador struct{ rdb *redis.Client }

func NovoPublicador(rdb *redis.Client) *Publicador { return &Publicador{rdb: rdb} }

func (p *Publicador) Publicar(ctx context.Context, e agenda.Evento) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return p.rdb.XAdd(ctx, &redis.XAddArgs{
		Stream: Stream,
		MaxLen: 10000, // mantém o stream com tamanho limitado
		Approx: true,
		Values: map[string]any{"tipo": e.Tipo, "payload": string(b)},
	}).Err()
}

// ---------- Consumidor ----------

// Consumidor lê o stream dentro de um consumer group: cada evento é entregue a
// uma única instância do serviço, e só sai da lista de pendentes após o ACK.
type Consumidor struct {
	RDB      *redis.Client
	Grupo    string
	Nome     string
	Log      *slog.Logger
	Tratar   func(ctx context.Context, payload []byte) error
	Bloqueio time.Duration
}

// Rodar fica em loop até o contexto ser cancelado (Ctrl+C / docker stop).
func (c *Consumidor) Rodar(ctx context.Context) error {
	err := c.RDB.XGroupCreateMkStream(ctx, Stream, c.Grupo, "0").Err()
	if err != nil && !strings.Contains(err.Error(), "BUSYGROUP") {
		return fmt.Errorf("criando consumer group: %w", err)
	}
	if c.Bloqueio == 0 {
		c.Bloqueio = 5 * time.Second
	}

	for ctx.Err() == nil {
		res, err := c.RDB.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group:    c.Grupo,
			Consumer: c.Nome,
			Streams:  []string{Stream, ">"},
			Count:    10,
			Block:    c.Bloqueio,
		}).Result()
		if errors.Is(err, redis.Nil) || ctx.Err() != nil {
			continue // nada novo no período de bloqueio, ou desligando
		}
		if err != nil {
			c.Log.Error("erro lendo stream, tentando de novo em 2s", "erro", err)
			select {
			case <-time.After(2 * time.Second):
			case <-ctx.Done():
			}
			continue
		}
		for _, s := range res {
			for _, msg := range s.Messages {
				c.processar(ctx, msg)
			}
		}
	}
	return nil
}

func (c *Consumidor) processar(ctx context.Context, msg redis.XMessage) {
	payload, _ := msg.Values["payload"].(string)
	if err := c.Tratar(ctx, []byte(payload)); err != nil {
		// Sem ACK: a mensagem fica pendente para nova tentativa (melhoria: XAUTOCLAIM + fila de erro).
		c.Log.Error("falha ao processar evento", "id", msg.ID, "erro", err)
		return
	}
	if err := c.RDB.XAck(ctx, Stream, c.Grupo, msg.ID).Err(); err != nil {
		c.Log.Error("falha no ACK", "id", msg.ID, "erro", err)
	}
}
