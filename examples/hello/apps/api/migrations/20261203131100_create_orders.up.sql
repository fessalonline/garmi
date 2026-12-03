-- Migration: create_orders (up)
-- Created: 2026-12-03T13:11:00Z
CREATE TABLE orders (
  id   BIGSERIAL PRIMARY KEY,
  name TEXT NOT NULL
);
