package domain

import (
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// Product represents the inventory entity in the catalog.
type Product struct {
	ID            uuid.UUID
	Name          string
	SKU           string
	QRCode        string
	Category      string
	ImageURL      string
	CostPrice     decimal.Decimal
	SellingPrice  decimal.Decimal
	StockQuantity int
	MinStockAlert int
	IsActive      bool
	Attributes    map[string]string
	HasVariants   bool
	Variants      []ProductVariant
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// ProductVariant represents a distinct, sellable SKU variation (e.g. Size, Color, Volume).
type ProductVariant struct {
	ID            uuid.UUID
	ProductID     uuid.UUID
	SKU           string
	Barcode       string
	CostPrice     decimal.Decimal
	SellingPrice  decimal.Decimal
	StockQuantity int
	MinStockAlert int
	OptionValues  map[string]string // e.g. {"Размер": "XL", "Цвет": "Черный"}
	IsDefault     bool
	IsActive      bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// FormatOptionValues returns a human-readable summary of variant options (e.g. "XL, Черный").
func (v *ProductVariant) FormatOptionValues() string {
	if len(v.OptionValues) == 0 {
		return ""
	}
	var parts []string
	for k, val := range v.OptionValues {
		parts = append(parts, k+": "+val)
	}
	return strings.Join(parts, ", ")
}

// IsLowStock returns true if variant stock is at or below alert threshold.
func (v *ProductVariant) IsLowStock() bool {
	return v.StockQuantity <= v.MinStockAlert
}

// UnitProfit returns the potential profit per variant unit.
func (v *ProductVariant) UnitProfit() decimal.Decimal {
	return v.SellingPrice.Sub(v.CostPrice)
}

// Validate checks domain invariants for Product.
func (p *Product) Validate() error {
	if strings.TrimSpace(p.Name) == "" {
		return ErrValidation
	}
	if strings.TrimSpace(p.SKU) == "" {
		return ErrValidation
	}
	if strings.TrimSpace(p.QRCode) == "" {
		return ErrValidation
	}
	if p.CostPrice.IsNegative() || p.SellingPrice.IsNegative() {
		return ErrInvalidPrice
	}
	if p.StockQuantity < 0 || p.MinStockAlert < 0 {
		return ErrInvalidQuantity
	}
	for _, v := range p.Variants {
		if v.CostPrice.IsNegative() || v.SellingPrice.IsNegative() {
			return ErrInvalidPrice
		}
		if v.StockQuantity < 0 || v.MinStockAlert < 0 {
			return ErrInvalidQuantity
		}
	}
	return nil
}

// IsLowStock returns true if current stock is at or below the minimum alert threshold.
func (p *Product) IsLowStock() bool {
	return p.StockQuantity <= p.MinStockAlert
}

// UnitProfit returns the potential profit per unit (selling_price - cost_price).
func (p *Product) UnitProfit() decimal.Decimal {
	return p.SellingPrice.Sub(p.CostPrice)
}

// TotalPotentialProfit returns the potential profit for all available stock of this product.
func (p *Product) TotalPotentialProfit() decimal.Decimal {
	if p.StockQuantity <= 0 {
		return decimal.Zero
	}
	unitProfit := p.UnitProfit()
	if unitProfit.IsNegative() {
		return decimal.Zero
	}
	return unitProfit.Mul(decimal.NewFromInt(int64(p.StockQuantity)))
}
