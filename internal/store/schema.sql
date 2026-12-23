CREATE EXTENSION IF NOT EXISTS btree_gist;

CREATE TABLE IF NOT EXISTS services (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name         text NOT NULL,
    description  text NOT NULL,
    duration_min int  NOT NULL CHECK (duration_min BETWEEN 5 AND 480),
    price_cents  int  NOT NULL CHECK (price_cents >= 0)
);

CREATE TABLE IF NOT EXISTS professionals (
    id   bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL,
    role text NOT NULL
);

CREATE TABLE IF NOT EXISTS professional_services (
    professional_id bigint NOT NULL REFERENCES professionals,
    service_id      bigint NOT NULL REFERENCES services,
    PRIMARY KEY (professional_id, service_id)
);

-- weekday segue o time.Weekday do Go: 0 é domingo.
CREATE TABLE IF NOT EXISTS working_hours (
    professional_id bigint NOT NULL REFERENCES professionals,
    weekday         int NOT NULL CHECK (weekday BETWEEN 0 AND 6),
    start_min       int NOT NULL CHECK (start_min >= 0),
    end_min         int NOT NULL CHECK (end_min <= 1440),
    PRIMARY KEY (professional_id, weekday, start_min),
    CHECK (start_min < end_min)
);

-- Reservas e bloqueios moram na mesma tabela para que a mesma restrição
-- impeça qualquer sobreposição entre eles.
CREATE TABLE IF NOT EXISTS bookings (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    professional_id bigint NOT NULL REFERENCES professionals,
    service_id      bigint REFERENCES services, -- nulo quando é bloqueio
    customer_name   text NOT NULL DEFAULT '',
    phone           text NOT NULL DEFAULT '',
    note            text NOT NULL DEFAULT '',
    during          tstzrange NOT NULL CHECK (NOT isempty(during)),
    created_at      timestamptz NOT NULL DEFAULT now(),
    cancelled_at    timestamptz,
    CONSTRAINT bookings_sem_sobreposicao
        EXCLUDE USING gist (professional_id WITH =, during WITH &&)
        WHERE (cancelled_at IS NULL)
);

CREATE TABLE IF NOT EXISTS sessions (
    token_hash bytea PRIMARY KEY,
    expires_at timestamptz NOT NULL
);

ALTER TABLE sessions ADD COLUMN IF NOT EXISTS read_only boolean NOT NULL DEFAULT false;

-- Existe somente em bancos criados como demonstração. É o que autoriza a
-- limpeza diária: um banco de estúdio real nunca tem esta linha.
CREATE TABLE IF NOT EXISTS demo (
    only_row   boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    last_reset date
);

-- Teste público das reservas simultâneas. Repete a restrição de bookings em
-- tabelas próprias, para não ocupar horários da agenda.
CREATE TABLE IF NOT EXISTS races (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS race_bookings (
    race_id bigint NOT NULL REFERENCES races ON DELETE CASCADE,
    during  tstzrange NOT NULL,
    CONSTRAINT race_bookings_sem_sobreposicao
        EXCLUDE USING gist (race_id WITH =, during WITH &&)
);
