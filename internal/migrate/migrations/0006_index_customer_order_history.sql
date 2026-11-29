-- Order history pages list a customer's orders newest first.
CREATE INDEX orders_customer_email_idx ON orders (customer_email, created_at DESC);
