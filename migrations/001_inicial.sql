-- Estrutura inicial do banco da agenda. Executada automaticamente pelo MySQL
-- do docker-compose (pasta montada em /docker-entrypoint-initdb.d).

CREATE TABLE IF NOT EXISTS profissionais (
    id                BIGINT AUTO_INCREMENT PRIMARY KEY,
    nome              VARCHAR(120) NOT NULL,
    telefone          VARCHAR(11)  NOT NULL,
    inicio_expediente SMALLINT     NOT NULL COMMENT 'minutos desde 00:00',
    fim_expediente    SMALLINT     NOT NULL COMMENT 'minutos desde 00:00',
    dias_atendimento  VARCHAR(13)  NOT NULL COMMENT 'ex.: 1,2,3,4,5 (0=domingo)',
    criado_em         TIMESTAMP    NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT ck_expediente CHECK (inicio_expediente < fim_expediente)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS servicos (
    id              BIGINT AUTO_INCREMENT PRIMARY KEY,
    profissional_id BIGINT       NOT NULL,
    nome            VARCHAR(120) NOT NULL,
    duracao_min     SMALLINT     NOT NULL,
    preco_centavos  INT          NOT NULL DEFAULT 0,
    CONSTRAINT fk_servico_profissional FOREIGN KEY (profissional_id) REFERENCES profissionais (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS agendamentos (
    id               BIGINT AUTO_INCREMENT PRIMARY KEY,
    profissional_id  BIGINT       NOT NULL,
    servico_id       BIGINT       NOT NULL,
    cliente_nome     VARCHAR(120) NOT NULL,
    cliente_telefone VARCHAR(11)  NOT NULL,
    inicio           DATETIME     NOT NULL COMMENT 'UTC',
    fim              DATETIME     NOT NULL COMMENT 'UTC',
    status           ENUM('confirmado', 'cancelado') NOT NULL DEFAULT 'confirmado',
    criado_em        TIMESTAMP    NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT fk_ag_profissional FOREIGN KEY (profissional_id) REFERENCES profissionais (id),
    CONSTRAINT fk_ag_servico      FOREIGN KEY (servico_id)      REFERENCES servicos (id),
    -- índice que atende a busca de conflito e a agenda do dia
    INDEX ix_agenda (profissional_id, status, inicio)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
