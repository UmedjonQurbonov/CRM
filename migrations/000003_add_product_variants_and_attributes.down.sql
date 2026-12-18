-- Migration: 000003_add_product_variants_and_attributes.down.sql

DROP INDEX IF EXISTS idx_order_items_variant_id;
ALTER TABLE order_items DROP COLUMN IF EXISTS variant_title_snapshot;
ALTER TABLE order_items DROP COLUMN IF EXISTS variant_id;

DROP TABLE IF EXISTS product_variants;

ALTER TABLE products DROP COLUMN IF EXISTS has_variants;
ALTER TABLE products DROP COLUMN IF EXISTS attributes;
