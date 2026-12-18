package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/UmedjonQurbonov/CRM/internal/modules/product/domain"
	"github.com/UmedjonQurbonov/CRM/internal/modules/product/usecase"
	"github.com/google/uuid"
	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

type PostgresProductRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresProductRepository(pool *pgxpool.Pool) *PostgresProductRepository {
	return &PostgresProductRepository{pool: pool}
}

func (r *PostgresProductRepository) fetchVariantsForProducts(ctx context.Context, productIDs []uuid.UUID) (map[uuid.UUID][]domain.ProductVariant, error) {
	result := make(map[uuid.UUID][]domain.ProductVariant)
	if len(productIDs) == 0 {
		return result, nil
	}

	query := `
		SELECT id, product_id, sku, barcode, cost_price, selling_price,
		       stock_quantity, min_stock_alert, COALESCE(option_values, '{}'::jsonb),
		       is_default, is_active, created_at, updated_at
		FROM product_variants
		WHERE product_id = ANY($1) AND is_active = TRUE
		ORDER BY is_default DESC, created_at ASC
	`

	rows, err := r.pool.Query(ctx, query, productIDs)
	if err != nil {
		return nil, fmt.Errorf("failed to query product variants: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var v domain.ProductVariant
		var optsJSON []byte
		if err := rows.Scan(
			&v.ID,
			&v.ProductID,
			&v.SKU,
			&v.Barcode,
			&v.CostPrice,
			&v.SellingPrice,
			&v.StockQuantity,
			&v.MinStockAlert,
			&optsJSON,
			&v.IsDefault,
			&v.IsActive,
			&v.CreatedAt,
			&v.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("failed to scan variant: %w", err)
		}
		if len(optsJSON) > 0 {
			_ = json.Unmarshal(optsJSON, &v.OptionValues)
		}
		if v.OptionValues == nil {
			v.OptionValues = make(map[string]string)
		}
		result[v.ProductID] = append(result[v.ProductID], v)
	}

	return result, nil
}

func (r *PostgresProductRepository) Create(ctx context.Context, p *domain.Product) (*domain.Product, error) {
	if p.ID == uuid.Nil {
		p.ID = uuid.New()
	}
	now := time.Now().UTC()
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	if p.UpdatedAt.IsZero() {
		p.UpdatedAt = now
	}
	p.IsActive = true

	if p.Attributes == nil {
		p.Attributes = make(map[string]string)
	}
	attrJSON, err := json.Marshal(p.Attributes)
	if err != nil {
		attrJSON = []byte("{}")
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin product creation tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	// If explicit variants are passed, calculate aggregate stock
	if len(p.Variants) > 0 {
		p.HasVariants = true
		totalStock := 0
		for _, v := range p.Variants {
			totalStock += v.StockQuantity
		}
		p.StockQuantity = totalStock
	}

	query := `
		INSERT INTO products (
			id, name, sku, qr_code, category, image_url, cost_price, selling_price,
			stock_quantity, min_stock_alert, is_active, attributes, has_variants, created_at, updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		RETURNING id, created_at, updated_at
	`

	err = tx.QueryRow(ctx, query,
		p.ID,
		p.Name,
		p.SKU,
		p.QRCode,
		p.Category,
		p.ImageURL,
		p.CostPrice,
		p.SellingPrice,
		p.StockQuantity,
		p.MinStockAlert,
		p.IsActive,
		attrJSON,
		p.HasVariants,
		p.CreatedAt,
		p.UpdatedAt,
	).Scan(&p.ID, &p.CreatedAt, &p.UpdatedAt)

	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgerrcode.UniqueViolation {
			if strings.Contains(pgErr.ConstraintName, "sku") {
				return nil, domain.ErrDuplicateSKU
			}
			if strings.Contains(pgErr.ConstraintName, "qr_code") {
				return nil, domain.ErrDuplicateQRCode
			}
		}
		return nil, fmt.Errorf("failed to create product: %w", err)
	}

	// Insert variants into product_variants table
	variantInsertQuery := `
		INSERT INTO product_variants (
			id, product_id, sku, barcode, cost_price, selling_price,
			stock_quantity, min_stock_alert, option_values, is_default, is_active, created_at, updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
	`

	if len(p.Variants) > 0 {
		for i := range p.Variants {
			v := &p.Variants[i]
			if v.ID == uuid.Nil {
				v.ID = uuid.New()
			}
			v.ProductID = p.ID
			v.CreatedAt = now
			v.UpdatedAt = now
			v.IsActive = true
			if v.Barcode == "" {
				v.Barcode = v.SKU
			}
			optsJSON, _ := json.Marshal(v.OptionValues)
			if optsJSON == nil {
				optsJSON = []byte("{}")
			}

			_, err := tx.Exec(ctx, variantInsertQuery,
				v.ID,
				v.ProductID,
				v.SKU,
				v.Barcode,
				v.CostPrice,
				v.SellingPrice,
				v.StockQuantity,
				v.MinStockAlert,
				optsJSON,
				v.IsDefault,
				v.IsActive,
				v.CreatedAt,
				v.UpdatedAt,
			)
			if err != nil {
				return nil, fmt.Errorf("failed to insert variant %s: %w", v.SKU, err)
			}
		}
	} else {
		// Single default variant for backward compatibility
		defaultVarID := uuid.New()
		_, err := tx.Exec(ctx, variantInsertQuery,
			defaultVarID,
			p.ID,
			p.SKU,
			p.QRCode,
			p.CostPrice,
			p.SellingPrice,
			p.StockQuantity,
			p.MinStockAlert,
			[]byte("{}"),
			true,
			true,
			now,
			now,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to insert default variant: %w", err)
		}
		p.Variants = []domain.ProductVariant{
			{
				ID:            defaultVarID,
				ProductID:     p.ID,
				SKU:           p.SKU,
				Barcode:       p.QRCode,
				CostPrice:     p.CostPrice,
				SellingPrice:  p.SellingPrice,
				StockQuantity: p.StockQuantity,
				MinStockAlert: p.MinStockAlert,
				OptionValues:  make(map[string]string),
				IsDefault:     true,
				IsActive:      true,
				CreatedAt:     now,
				UpdatedAt:     now,
			},
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("failed to commit product creation tx: %w", err)
	}

	return p, nil
}

func (r *PostgresProductRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Product, error) {
	query := `
		SELECT id, name, sku, qr_code, COALESCE(category, ''), COALESCE(image_url, ''), cost_price, selling_price,
		       stock_quantity, min_stock_alert, is_active, COALESCE(attributes, '{}'::jsonb), COALESCE(has_variants, FALSE),
		       created_at, updated_at
		FROM products
		WHERE id = $1 AND is_active = TRUE
	`

	var p domain.Product
	var attrJSON []byte
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&p.ID,
		&p.Name,
		&p.SKU,
		&p.QRCode,
		&p.Category,
		&p.ImageURL,
		&p.CostPrice,
		&p.SellingPrice,
		&p.StockQuantity,
		&p.MinStockAlert,
		&p.IsActive,
		&attrJSON,
		&p.HasVariants,
		&p.CreatedAt,
		&p.UpdatedAt,
	)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrProductNotFound
		}
		return nil, fmt.Errorf("failed to get product by id: %w", err)
	}

	if len(attrJSON) > 0 {
		_ = json.Unmarshal(attrJSON, &p.Attributes)
	}
	if p.Attributes == nil {
		p.Attributes = make(map[string]string)
	}

	varsMap, err := r.fetchVariantsForProducts(ctx, []uuid.UUID{p.ID})
	if err == nil {
		p.Variants = varsMap[p.ID]
	}

	return &p, nil
}

func (r *PostgresProductRepository) GetByQRCode(ctx context.Context, qrCode string) (*domain.Product, error) {
	query := `
		SELECT id, name, sku, qr_code, COALESCE(category, ''), COALESCE(image_url, ''), cost_price, selling_price,
		       stock_quantity, min_stock_alert, is_active, COALESCE(attributes, '{}'::jsonb), COALESCE(has_variants, FALSE),
		       created_at, updated_at
		FROM products
		WHERE qr_code = $1 AND is_active = TRUE
	`

	var p domain.Product
	var attrJSON []byte
	err := r.pool.QueryRow(ctx, query, qrCode).Scan(
		&p.ID,
		&p.Name,
		&p.SKU,
		&p.QRCode,
		&p.Category,
		&p.ImageURL,
		&p.CostPrice,
		&p.SellingPrice,
		&p.StockQuantity,
		&p.MinStockAlert,
		&p.IsActive,
		&attrJSON,
		&p.HasVariants,
		&p.CreatedAt,
		&p.UpdatedAt,
	)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrProductNotFound
		}
		return nil, fmt.Errorf("failed to get product by qr code: %w", err)
	}

	if len(attrJSON) > 0 {
		_ = json.Unmarshal(attrJSON, &p.Attributes)
	}
	if p.Attributes == nil {
		p.Attributes = make(map[string]string)
	}

	varsMap, err := r.fetchVariantsForProducts(ctx, []uuid.UUID{p.ID})
	if err == nil {
		p.Variants = varsMap[p.ID]
	}

	return &p, nil
}

func (r *PostgresProductRepository) GetVariantByBarcode(ctx context.Context, barcode string) (*domain.Product, *domain.ProductVariant, error) {
	clean := strings.TrimSpace(barcode)
	if clean == "" {
		return nil, nil, domain.ErrValidation
	}

	// 1. Look in product_variants first
	queryVar := `
		SELECT id, product_id, sku, barcode, cost_price, selling_price,
		       stock_quantity, min_stock_alert, COALESCE(option_values, '{}'::jsonb),
		       is_default, is_active, created_at, updated_at
		FROM product_variants
		WHERE (barcode = $1 OR sku = $1) AND is_active = TRUE
		LIMIT 1
	`
	var v domain.ProductVariant
	var optsJSON []byte
	err := r.pool.QueryRow(ctx, queryVar, clean).Scan(
		&v.ID,
		&v.ProductID,
		&v.SKU,
		&v.Barcode,
		&v.CostPrice,
		&v.SellingPrice,
		&v.StockQuantity,
		&v.MinStockAlert,
		&optsJSON,
		&v.IsDefault,
		&v.IsActive,
		&v.CreatedAt,
		&v.UpdatedAt,
	)
	if err == nil {
		if len(optsJSON) > 0 {
			_ = json.Unmarshal(optsJSON, &v.OptionValues)
		}
		if v.OptionValues == nil {
			v.OptionValues = make(map[string]string)
		}
		prod, err := r.GetByID(ctx, v.ProductID)
		if err != nil {
			return nil, nil, err
		}
		return prod, &v, nil
	}

	// 2. Fallback to product level (e.g. legacy products)
	prod, err := r.GetByQRCode(ctx, clean)
	if err != nil {
		return nil, nil, err
	}
	var matchedVariant *domain.ProductVariant
	if len(prod.Variants) > 0 {
		matchedVariant = &prod.Variants[0]
	}
	return prod, matchedVariant, nil
}

func (r *PostgresProductRepository) List(ctx context.Context, filter usecase.ProductFilter) ([]*domain.Product, int, error) {
	var whereClauses []string
	var args []interface{}
	argIdx := 1

	whereClauses = append(whereClauses, "is_active = TRUE")

	if filter.Search != "" {
		searchTerm := "%" + strings.TrimSpace(filter.Search) + "%"
		whereClauses = append(whereClauses, fmt.Sprintf("(name ILIKE $%d OR sku ILIKE $%d)", argIdx, argIdx))
		args = append(args, searchTerm)
		argIdx++
	}

	if filter.Category != "" {
		whereClauses = append(whereClauses, fmt.Sprintf("category = $%d", argIdx))
		args = append(args, strings.TrimSpace(filter.Category))
		argIdx++
	}

	if filter.LowStock {
		whereClauses = append(whereClauses, "stock_quantity <= min_stock_alert")
	}

	if filter.InStock != nil {
		if *filter.InStock {
			whereClauses = append(whereClauses, "stock_quantity > 0")
		} else {
			whereClauses = append(whereClauses, "stock_quantity = 0")
		}
	}

	whereSQL := strings.Join(whereClauses, " AND ")

	// 1. Total count query
	countQuery := fmt.Sprintf("SELECT COUNT(*) FROM products WHERE %s", whereSQL)
	var totalCount int
	if err := r.pool.QueryRow(ctx, countQuery, args...).Scan(&totalCount); err != nil {
		return nil, 0, fmt.Errorf("failed to count products: %w", err)
	}

	// 2. Data query with pagination
	limit := filter.Limit
	if limit <= 0 {
		limit = 20
	} else if limit > 100 {
		limit = 100
	}

	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}

	dataQuery := fmt.Sprintf(`
		SELECT id, name, sku, qr_code, COALESCE(category, ''), COALESCE(image_url, ''), cost_price, selling_price,
		       stock_quantity, min_stock_alert, is_active, COALESCE(attributes, '{}'::jsonb), COALESCE(has_variants, FALSE),
		       created_at, updated_at
		FROM products
		WHERE %s
		ORDER BY created_at DESC
		LIMIT $%d OFFSET $%d
	`, whereSQL, argIdx, argIdx+1)

	args = append(args, limit, offset)

	rows, err := r.pool.Query(ctx, dataQuery, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to list products: %w", err)
	}
	defer rows.Close()

	var products []*domain.Product
	var productIDs []uuid.UUID

	for rows.Next() {
		var p domain.Product
		var attrJSON []byte
		if err := rows.Scan(
			&p.ID,
			&p.Name,
			&p.SKU,
			&p.QRCode,
			&p.Category,
			&p.ImageURL,
			&p.CostPrice,
			&p.SellingPrice,
			&p.StockQuantity,
			&p.MinStockAlert,
			&p.IsActive,
			&attrJSON,
			&p.HasVariants,
			&p.CreatedAt,
			&p.UpdatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("failed to scan product row: %w", err)
		}
		if len(attrJSON) > 0 {
			_ = json.Unmarshal(attrJSON, &p.Attributes)
		}
		if p.Attributes == nil {
			p.Attributes = make(map[string]string)
		}
		products = append(products, &p)
		productIDs = append(productIDs, p.ID)
	}

	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("error during products scan iteration: %w", err)
	}

	// Batch fetch all variants for returned products
	varsMap, err := r.fetchVariantsForProducts(ctx, productIDs)
	if err == nil {
		for _, p := range products {
			p.Variants = varsMap[p.ID]
		}
	}

	return products, totalCount, nil
}

func (r *PostgresProductRepository) Update(ctx context.Context, p *domain.Product) (*domain.Product, error) {
	if p.Attributes == nil {
		p.Attributes = make(map[string]string)
	}
	attrJSON, _ := json.Marshal(p.Attributes)
	if attrJSON == nil {
		attrJSON = []byte("{}")
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin update tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	// For products with variants the total stock is the sum of its variants.
	// Simple products keep their own stock, mirrored into the default variant.
	if p.HasVariants && len(p.Variants) > 0 {
		totalStock := 0
		for _, v := range p.Variants {
			totalStock += v.StockQuantity
		}
		p.StockQuantity = totalStock
	}

	query := `
		UPDATE products
		SET name = $1, sku = $2, qr_code = $3, category = $4, image_url = $5,
		    cost_price = $6, selling_price = $7, stock_quantity = $8,
		    min_stock_alert = $9, attributes = $10, has_variants = $11, updated_at = CURRENT_TIMESTAMP
		WHERE id = $12 AND is_active = TRUE
		RETURNING updated_at
	`

	err = tx.QueryRow(ctx, query,
		p.Name,
		p.SKU,
		p.QRCode,
		p.Category,
		p.ImageURL,
		p.CostPrice,
		p.SellingPrice,
		p.StockQuantity,
		p.MinStockAlert,
		attrJSON,
		p.HasVariants,
		p.ID,
	).Scan(&p.UpdatedAt)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrProductNotFound
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgerrcode.UniqueViolation {
			if strings.Contains(pgErr.ConstraintName, "sku") {
				return nil, domain.ErrDuplicateSKU
			}
			if strings.Contains(pgErr.ConstraintName, "qr_code") {
				return nil, domain.ErrDuplicateQRCode
			}
		}
		return nil, fmt.Errorf("failed to update product: %w", err)
	}

	if len(p.Variants) > 0 {
		// Only IDs that already belong to this product may be reused; anything else
		// becomes a new variant, so a request cannot overwrite another product's variant.
		ownedIDs := make(map[uuid.UUID]bool)
		idRows, err := tx.Query(ctx, "SELECT id FROM product_variants WHERE product_id = $1", p.ID)
		if err != nil {
			return nil, fmt.Errorf("failed to load existing variants: %w", err)
		}
		for idRows.Next() {
			var id uuid.UUID
			if err := idRows.Scan(&id); err != nil {
				idRows.Close()
				return nil, fmt.Errorf("failed to scan existing variant id: %w", err)
			}
			ownedIDs[id] = true
		}
		idRows.Close()
		if err := idRows.Err(); err != nil {
			return nil, fmt.Errorf("failed to read existing variants: %w", err)
		}
		for i := range p.Variants {
			if !ownedIDs[p.Variants[i].ID] {
				p.Variants[i].ID = uuid.Nil
			}
		}

		_, err = tx.Exec(ctx, "UPDATE product_variants SET is_active = FALSE WHERE product_id = $1", p.ID)
		if err != nil {
			return nil, fmt.Errorf("failed to deactivate old variants: %w", err)
		}

		variantInsertQuery := `
			INSERT INTO product_variants (
				id, product_id, sku, barcode, cost_price, selling_price,
				stock_quantity, min_stock_alert, option_values, is_default, is_active, created_at, updated_at
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, NOW(), NOW())
			ON CONFLICT (id) DO UPDATE SET
				sku = EXCLUDED.sku,
				barcode = EXCLUDED.barcode,
				cost_price = EXCLUDED.cost_price,
				selling_price = EXCLUDED.selling_price,
				stock_quantity = EXCLUDED.stock_quantity,
				min_stock_alert = EXCLUDED.min_stock_alert,
				option_values = EXCLUDED.option_values,
				is_default = EXCLUDED.is_default,
				is_active = TRUE,
				updated_at = NOW()
		`

		for i := range p.Variants {
			v := &p.Variants[i]
			if v.ID == uuid.Nil {
				v.ID = uuid.New()
			}
			v.ProductID = p.ID
			v.IsActive = true
			if v.Barcode == "" {
				v.Barcode = v.SKU
			}
			optsJSON, _ := json.Marshal(v.OptionValues)
			if optsJSON == nil {
				optsJSON = []byte("{}")
			}

			_, err = tx.Exec(ctx, variantInsertQuery,
				v.ID,
				v.ProductID,
				v.SKU,
				v.Barcode,
				v.CostPrice,
				v.SellingPrice,
				v.StockQuantity,
				v.MinStockAlert,
				optsJSON,
				v.IsDefault,
				v.IsActive,
			)
			if err != nil {
				return nil, fmt.Errorf("failed to upsert variant: %w", err)
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("failed to commit update product tx: %w", err)
	}

	varsMap, err := r.fetchVariantsForProducts(ctx, []uuid.UUID{p.ID})
	if err == nil {
		p.Variants = varsMap[p.ID]
	}

	return p, nil
}

func (r *PostgresProductRepository) Deactivate(ctx context.Context, id uuid.UUID) error {
	query := `
		UPDATE products
		SET is_active = FALSE, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1 AND is_active = TRUE
	`

	cmdTag, err := r.pool.Exec(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to deactivate product: %w", err)
	}

	if cmdTag.RowsAffected() == 0 {
		return domain.ErrProductNotFound
	}

	return nil
}

// Restock increments stock quantity of product directly.
func (r *PostgresProductRepository) Restock(ctx context.Context, id uuid.UUID, addedQty int, newCostPrice *decimal.Decimal) (*domain.Product, error) {
	var query string
	var args []any

	if newCostPrice != nil && newCostPrice.IsPositive() {
		query = `
			UPDATE products
			SET stock_quantity = stock_quantity + $1,
			    cost_price = $2,
			    updated_at = CURRENT_TIMESTAMP
			WHERE id = $3 AND is_active = TRUE
			RETURNING id, name, sku, qr_code, COALESCE(category, ''), COALESCE(image_url, ''), cost_price, selling_price,
			          stock_quantity, min_stock_alert, is_active, COALESCE(attributes, '{}'::jsonb), COALESCE(has_variants, FALSE),
			          created_at, updated_at
		`
		args = []any{addedQty, *newCostPrice, id}
	} else {
		query = `
			UPDATE products
			SET stock_quantity = stock_quantity + $1,
			    updated_at = CURRENT_TIMESTAMP
			WHERE id = $2 AND is_active = TRUE
			RETURNING id, name, sku, qr_code, COALESCE(category, ''), COALESCE(image_url, ''), cost_price, selling_price,
			          stock_quantity, min_stock_alert, is_active, COALESCE(attributes, '{}'::jsonb), COALESCE(has_variants, FALSE),
			          created_at, updated_at
		`
		args = []any{addedQty, id}
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin restock tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var p domain.Product
	var attrJSON []byte
	err = tx.QueryRow(ctx, query, args...).Scan(
		&p.ID,
		&p.Name,
		&p.SKU,
		&p.QRCode,
		&p.Category,
		&p.ImageURL,
		&p.CostPrice,
		&p.SellingPrice,
		&p.StockQuantity,
		&p.MinStockAlert,
		&p.IsActive,
		&attrJSON,
		&p.HasVariants,
		&p.CreatedAt,
		&p.UpdatedAt,
	)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrProductNotFound
		}
		return nil, fmt.Errorf("failed to restock product: %w", err)
	}

	// The POS sells through variants, so the added stock must land in one.
	// A simple product goes to its default variant; a product with several
	// variants needs an explicit variant (see RestockVariant).
	var activeVariants int
	if err := tx.QueryRow(ctx,
		"SELECT COUNT(*) FROM product_variants WHERE product_id = $1 AND is_active = TRUE",
		p.ID,
	).Scan(&activeVariants); err != nil {
		return nil, fmt.Errorf("failed to count product variants: %w", err)
	}
	if p.HasVariants && activeVariants > 1 {
		return nil, domain.ErrVariantRequired
	}

	variantCostSQL := ""
	variantArgs := []any{addedQty, p.ID}
	if newCostPrice != nil && newCostPrice.IsPositive() {
		variantCostSQL = ", cost_price = $3"
		variantArgs = append(variantArgs, *newCostPrice)
	}
	_, err = tx.Exec(ctx, `
		UPDATE product_variants
		SET stock_quantity = stock_quantity + $1`+variantCostSQL+`, updated_at = CURRENT_TIMESTAMP
		WHERE id = (
			SELECT id FROM product_variants
			WHERE product_id = $2 AND is_active = TRUE
			ORDER BY is_default DESC, created_at ASC
			LIMIT 1
		)
	`, variantArgs...)
	if err != nil {
		return nil, fmt.Errorf("failed to restock product variant: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("failed to commit restock tx: %w", err)
	}

	if len(attrJSON) > 0 {
		_ = json.Unmarshal(attrJSON, &p.Attributes)
	}
	if p.Attributes == nil {
		p.Attributes = make(map[string]string)
	}

	// Fetch variants
	varsMap, err := r.fetchVariantsForProducts(ctx, []uuid.UUID{p.ID})
	if err == nil {
		p.Variants = varsMap[p.ID]
	}

	return &p, nil
}

// RestockVariant increments stock quantity of a specific variant and updates parent product total stock.
func (r *PostgresProductRepository) RestockVariant(ctx context.Context, variantID uuid.UUID, addedQty int, newCostPrice *decimal.Decimal) (*domain.ProductVariant, error) {
	if addedQty <= 0 {
		return nil, domain.ErrInvalidQuantity
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin variant restock tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var query string
	var args []any
	if newCostPrice != nil && newCostPrice.IsPositive() {
		query = `
			UPDATE product_variants
			SET stock_quantity = stock_quantity + $1,
			    cost_price = $2,
			    updated_at = CURRENT_TIMESTAMP
			WHERE id = $3 AND is_active = TRUE
			RETURNING id, product_id, sku, barcode, cost_price, selling_price,
			          stock_quantity, min_stock_alert, COALESCE(option_values, '{}'::jsonb),
			          is_default, is_active, created_at, updated_at
		`
		args = []any{addedQty, *newCostPrice, variantID}
	} else {
		query = `
			UPDATE product_variants
			SET stock_quantity = stock_quantity + $1,
			    updated_at = CURRENT_TIMESTAMP
			WHERE id = $2 AND is_active = TRUE
			RETURNING id, product_id, sku, barcode, cost_price, selling_price,
			          stock_quantity, min_stock_alert, COALESCE(option_values, '{}'::jsonb),
			          is_default, is_active, created_at, updated_at
		`
		args = []any{addedQty, variantID}
	}

	var v domain.ProductVariant
	var optsJSON []byte
	err = tx.QueryRow(ctx, query, args...).Scan(
		&v.ID,
		&v.ProductID,
		&v.SKU,
		&v.Barcode,
		&v.CostPrice,
		&v.SellingPrice,
		&v.StockQuantity,
		&v.MinStockAlert,
		&optsJSON,
		&v.IsDefault,
		&v.IsActive,
		&v.CreatedAt,
		&v.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrProductNotFound
		}
		return nil, fmt.Errorf("failed to restock variant: %w", err)
	}
	if len(optsJSON) > 0 {
		_ = json.Unmarshal(optsJSON, &v.OptionValues)
	}
	if v.OptionValues == nil {
		v.OptionValues = make(map[string]string)
	}

	// Also increment parent product total stock. A simple product mirrors its
	// default variant, so it takes the new cost price too.
	_, err = tx.Exec(ctx, `
		UPDATE products
		SET stock_quantity = stock_quantity + $1,
		    cost_price = CASE WHEN has_variants THEN cost_price ELSE $3 END,
		    updated_at = CURRENT_TIMESTAMP
		WHERE id = $2
	`, addedQty, v.ProductID, v.CostPrice)
	if err != nil {
		return nil, fmt.Errorf("failed to update parent product stock: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("failed to commit variant restock tx: %w", err)
	}

	return &v, nil
}

// UpdateImage updates the image URL of an existing product.
func (r *PostgresProductRepository) UpdateImage(ctx context.Context, id uuid.UUID, imageURL string) error {
	query := `
		UPDATE products
		SET image_url = $1, updated_at = CURRENT_TIMESTAMP
		WHERE id = $2 AND is_active = TRUE
	`
	cmdTag, err := r.pool.Exec(ctx, query, imageURL, id)
	if err != nil {
		return fmt.Errorf("failed to update product image: %w", err)
	}
	if cmdTag.RowsAffected() == 0 {
		return domain.ErrProductNotFound
	}
	return nil
}

// GetTotalStockProfit calculates SUM(stock_quantity * (selling_price - cost_price)) for all active products.
func (r *PostgresProductRepository) GetTotalStockProfit(ctx context.Context) (decimal.Decimal, error) {
	query := `
		SELECT COALESCE(SUM(
			CASE 
				WHEN (selling_price - cost_price) > 0 AND stock_quantity > 0 
				THEN stock_quantity * (selling_price - cost_price) 
				ELSE 0 
			END
		), 0)
		FROM products
		WHERE is_active = TRUE
	`
	var total decimal.Decimal
	err := r.pool.QueryRow(ctx, query).Scan(&total)
	if err != nil {
		return decimal.Zero, fmt.Errorf("failed to calculate total stock profit: %w", err)
	}
	return total, nil
}
