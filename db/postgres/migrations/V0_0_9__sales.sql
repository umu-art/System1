CREATE SCHEMA sales;

CREATE TABLE sales.connections (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    service_id uuid NOT NULL REFERENCES owners.services(id),
    owner_id uuid NOT NULL REFERENCES owners.owners(id),
    shop_id text NOT NULL,
    test boolean NOT NULL,
    secret bytea NOT NULL,
    return_url text NOT NULL,
    active boolean NOT NULL DEFAULT true,
    UNIQUE (service_id, owner_id, test, shop_id)
);
CREATE UNIQUE INDEX sales_active_shop ON sales.connections(service_id, test) WHERE active;

CREATE TABLE sales.payments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    connection_id uuid NOT NULL REFERENCES sales.connections(id),
    attempt_id uuid NOT NULL,
    service_id uuid NOT NULL REFERENCES owners.services(id),
    run_id uuid NOT NULL,
    client_id uuid,
    order_id text NOT NULL,
    request jsonb NOT NULL,
    provider_request jsonb NOT NULL,
    provider_id text,
    payment_url text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'creating' CHECK (status IN ('creating','pending','succeeded','canceled')),
    event_id uuid NOT NULL DEFAULT gen_random_uuid(),
    delivered boolean NOT NULL DEFAULT false,
    next_check timestamptz NOT NULL DEFAULT now(),
    created timestamptz NOT NULL DEFAULT now(),
    updated timestamptz NOT NULL DEFAULT now(),
    UNIQUE(service_id, attempt_id),
    UNIQUE(connection_id, provider_id)
);
CREATE INDEX sales_history ON sales.payments(service_id, client_id, created DESC);
CREATE INDEX sales_pending ON sales.payments(next_check) WHERE NOT delivered;
CREATE TABLE sales.refunds (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    payment_id uuid NOT NULL UNIQUE REFERENCES sales.payments(id),
    request_key uuid NOT NULL,
    next_check timestamptz NOT NULL DEFAULT now(),
    provider_id text,
    status text NOT NULL DEFAULT 'creating',
    created timestamptz NOT NULL DEFAULT now()
);
