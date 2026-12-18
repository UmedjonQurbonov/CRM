-- Migration: 000005_non_negative_stock.down.sql
ALTER TABLE product_variants DROP CONSTRAINT IF EXISTS product_variants_stock_quantity_non_negative;
ALTER TABLE products DROP CONSTRAINT IF EXISTS products_stock_quantity_non_negative;
