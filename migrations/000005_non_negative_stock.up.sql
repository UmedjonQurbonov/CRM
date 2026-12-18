-- Migration: 000005_non_negative_stock.up.sql
-- Stock can no longer go below zero. Existing negative values (left by the old
-- checkout code) are physically impossible, so they are reset to zero first.

UPDATE product_variants SET stock_quantity = 0, updated_at = NOW() WHERE stock_quantity < 0;
UPDATE products SET stock_quantity = 0, updated_at = NOW() WHERE stock_quantity < 0;

-- Keep products with variants equal to the sum of their active variants.
UPDATE products p
SET stock_quantity = COALESCE((
        SELECT SUM(v.stock_quantity)
        FROM product_variants v
        WHERE v.product_id = p.id AND v.is_active = TRUE
    ), 0),
    updated_at = NOW()
WHERE p.has_variants = TRUE;

ALTER TABLE products
    ADD CONSTRAINT products_stock_quantity_non_negative CHECK (stock_quantity >= 0);
ALTER TABLE product_variants
    ADD CONSTRAINT product_variants_stock_quantity_non_negative CHECK (stock_quantity >= 0);
