-- Order history pages list a customer's orders newest first. This
-- replaces the single-column index from 0003.
DROP INDEX IF EXISTS orders_customer_email_idx;
CREATE INDEX orders_customer_email_idx ON orders (customer_email, created_at DESC);
