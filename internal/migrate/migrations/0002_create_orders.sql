CREATE TABLE orders (
    id              bigserial PRIMARY KEY,
    customer_email  text NOT NULL,
    total_cents     bigint NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE order_lines (
    order_id     bigint NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    line_no      integer NOT NULL,
    sku          text NOT NULL REFERENCES products (sku),
    quantity     integer NOT NULL CHECK (quantity > 0),
    price_cents  bigint NOT NULL,
    PRIMARY KEY (order_id, line_no)
);
