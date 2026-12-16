CREATE TABLE orders (
    id uuid PRIMARY KEY,
    user_id text NOT NULL,
    amount bigint NOT NULL CHECK (amount BETWEEN 1 AND 1000000000000000),
    description text NOT NULL,
    status text NOT NULL DEFAULT 'NEW' CHECK (status IN ('NEW', 'FINISHED', 'CANCELLED')),
    reason text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (
        (status = 'CANCELLED' AND reason IS NOT NULL AND reason IN ('NO_ACCOUNT', 'INSUFFICIENT_FUNDS')) OR
        (status IN ('NEW', 'FINISHED') AND reason IS NULL)
    )
);

CREATE INDEX orders_user_created ON orders (user_id, created_at DESC, id DESC);

CREATE TABLE outbox (
    id uuid PRIMARY KEY,
    body jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz
);

CREATE INDEX outbox_pending ON outbox (created_at, id) WHERE published_at IS NULL;
