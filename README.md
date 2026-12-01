# Agenda para Autônomos — backend em Go

API de agendamento para profissionais autônomos (manicure, barbeiro, personal, professor particular…) que hoje organizam os horários pelo WhatsApp. O cliente vê os horários livres, reserva, e cliente e profissional recebem a confirmação.

Projeto de portfólio com **dois microsserviços em Go** que se comunicam por eventos.

## Arquitetura

```mermaid
flowchart LR
    C[Cliente / App] -->|HTTP JSON| A[serviço agenda]
    A -->|SQL| M[(MySQL)]
    A -->|cache de horários| R[(Redis)]
    A -->|XADD agendamento.criado / cancelado| S[[Redis Stream]]
    S -->|consumer group| N[serviço notificacoes]
    N -->|mensagem| W[WhatsApp - simulado no log]
```

| Serviço | O que faz |
| --- | --- |
| `cmd/agenda` | API REST: profissionais, serviços, horários livres, agendar, cancelar |
| `cmd/notificacoes` | Consome os eventos do stream e envia as mensagens (hoje, no log) |

### Decisões técnicas

- **Arquitetura hexagonal (portas e adaptadores):** o pacote `internal/agenda` tem as regras de negócio e não conhece MySQL, Redis nem HTTP. Ele define interfaces (`Repositorio`, `CacheHorarios`, `Publicador`) que os adaptadores implementam. Isso deixa as regras testáveis sem infraestrutura.
- **Sem agendamento duplicado, mesmo com acessos simultâneos:** o repositório MySQL trava a linha do profissional com `SELECT … FOR UPDATE` antes de checar conflito e gravar. Há um teste que dispara 20 reservas ao mesmo tempo para o mesmo horário e exige que só uma passe.
- **Cache com invalidação precisa:** os horários livres ficam num hash Redis `horarios:{profissional}:{data}`. Agendar ou cancelar apaga só aquele dia daquele profissional (um `DEL`).
- **Eventos com Redis Streams + consumer group:** cada evento vai para uma única instância de `notificacoes`, e só sai da fila de pendentes após o `ACK`. Dá para escalar com `docker compose up --scale notificacoes=3`.
- **Datas em UTC no banco**, convertidas para o fuso do profissional na borda.
- **Só biblioteca padrão na API:** roteamento do `net/http` (Go 1.22+), `log/slog` para logs estruturados em JSON, desligamento gracioso.

## Como rodar

Pré-requisitos: Go 1.24+ e Docker.

```bash
go mod tidy          # primeira vez: baixa dependências e gera o go.sum
make test            # testes com detector de race condition
make subir           # MySQL + Redis + os dois serviços
make logs            # acompanha as mensagens geradas pelo serviço de notificações
```

Sem Docker, dá para subir só a API com repositório em memória: `make rodar-memoria`.

Exemplos de requisições em [`exemplos.http`](exemplos.http).

## Endpoints

| Método | Rota | Descrição |
| --- | --- | --- |
| GET | `/` | Interface web (agendar e painel do profissional) |
| GET | `/health` | Verificação de saúde |
| GET | `/profissionais` | Lista profissionais |
| POST | `/profissionais` | Cadastra profissional (expediente e dias de atendimento) |
| GET | `/profissionais/{id}` | Dados do profissional |
| POST | `/profissionais/{id}/servicos` | Cadastra serviço (nome, duração, preço) |
| GET | `/profissionais/{id}/servicos` | Lista serviços |
| GET | `/profissionais/{id}/horarios?servico=&data=AAAA-MM-DD` | Horários livres |
| GET | `/profissionais/{id}/agenda?data=AAAA-MM-DD` | Agenda do dia |
| POST | `/agendamentos` | Agenda (409 se o horário já foi ocupado) |
| DELETE | `/agendamentos/{id}` | Cancela |

Erros de negócio viram status HTTP: 400 dados inválidos, 404 não encontrado, 409 conflito, 422 fora do expediente ou no passado.

## Estrutura

```
cmd/agenda          main do serviço de agenda
cmd/notificacoes    main do serviço de notificações
internal/agenda     domínio: entidades, regras, cálculo de horários, serviço de aplicação
internal/api        handlers HTTP e middlewares
internal/memoria    repositório em memória (testes e modo rápido)
internal/mysql      repositório MySQL
internal/redisx     cache, publicador e consumidor de eventos
internal/notificacao montagem e envio das mensagens
migrations          SQL inicial (executado pelo container do MySQL)
```

## Próximos passos

- [ ] Integração real com a API do WhatsApp Business no `Enviador`
- [ ] Padrão Outbox para garantir a publicação do evento junto com a gravação
- [ ] Reprocessar eventos pendentes com `XAUTOCLAIM` e fila de erro
- [ ] Autenticação do profissional (JWT)
- [ ] Testes de integração com MySQL e Redis reais (testcontainers)
- [ ] Busca de profissionais por nome/serviço com Elasticsearch
- [ ] Lembrete automático 24h antes do horário
