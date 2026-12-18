-- Migration: 000004_sync_default_variants.up.sql
-- Repairs stock/price drift between products and product_variants.
-- Before this fix, editing or restocking a simple product changed only the
-- products row, while the POS sold through the default variant.

-- 0. The old update code flagged every edited simple product as has_variants.
--    A product whose only active variant is the default one without options
--    is really a simple product. Its stock was overwritten from that variant
--    at the same time, so both rows already agree.
UPDATE products p
SET has_variants = FALSE
WHERE p.has_variants = TRUE
  AND EXISTS (
      SELECT 1 FROM product_variants v
      WHERE v.product_id = p.id AND v.is_active = TRUE
        AND v.is_default = TRUE AND v.option_values = '{}'::jsonb
  )
  AND (
      SELECT COUNT(*) FROM product_variants v
      WHERE v.product_id = p.id AND v.is_active = TRUE
  ) = 1;

-- 1. Simple products: the products row is the source of truth (it holds the
--    owner's latest edits), so mirror it into the default variant.
UPDATE product_variants v
SET sku             = p.sku,
    barcode         = p.qr_code,
    cost_price      = p.cost_price,
    selling_price   = p.selling_price,
    stock_quantity  = GREATEST(p.stock_quantity, 0),
    min_stock_alert = p.min_stock_alert,
    is_active       = p.is_active,
    updated_at      = NOW()
FROM products p
WHERE v.product_id = p.id
  AND v.is_default = TRUE
  AND p.has_variants = FALSE;

-- 2. Simple products that somehow have no default variant get one.
INSERT INTO product_variants (
    product_id, sku, barcode, cost_price, selling_price,
    stock_quantity, min_stock_alert, option_values, is_default, is_active
)
SELECT p.id, p.sku, p.qr_code, p.cost_price, p.selling_price,
       GREATEST(p.stock_quantity, 0), p.min_stock_alert, '{}'::jsonb, TRUE, p.is_active
FROM products p
WHERE p.has_variants = FALSE
  AND NOT EXISTS (
      SELECT 1 FROM product_variants v
      WHERE v.product_id = p.id AND v.is_default = TRUE
  );

-- 3. Products with variants: total stock is the sum of active variants.
UPDATE products p
SET stock_quantity = COALESCE((
        SELECT SUM(v.stock_quantity)
        FROM product_variants v
        WHERE v.product_id = p.id AND v.is_active = TRUE
    ), 0),
    updated_at = NOW()
WHERE p.has_variants = TRUE;
