package product

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"flowsync/internal/database/db"
)

var (
	ErrNotFound  = errors.New("product not found")
	ErrSKUExists = errors.New("product SKU already exists")
)

// Product represents a product with its inventory counts.
type Product struct {
	ID           uuid.UUID `json:"id"`
	SKU          string    `json:"sku"`
	Name         string    `json:"name"`
	Description  string    `json:"description"`
	PriceCents   int64     `json:"priceCents"`
	IsActive     bool      `json:"isActive"`
	AvailableQty int32     `json:"availableQty"`
	ReservedQty  int32     `json:"reservedQty"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// CreateInput holds fields for creating a product and its initial inventory.
type CreateInput struct {
	SKU          string `json:"sku"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	PriceCents   int64  `json:"priceCents"`
	InitialStock int32  `json:"initialStock"`
}

// UpdateInput holds fields for updating a product and optionally its available stock.
type UpdateInput struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	PriceCents   int64  `json:"priceCents"`
	IsActive     *bool  `json:"isActive"`
	AvailableQty *int32 `json:"availableQty"`
}

// Service manages product catalogue and inventory operations.
type Service struct {
	pool    *pgxpool.Pool
	queries db.Querier
}

// NewService creates a product Service.
func NewService(pool *pgxpool.Pool, queries db.Querier) *Service {
	return &Service{pool: pool, queries: queries}
}

// List returns active products with pagination.
func (s *Service) List(ctx context.Context, limit, offset int32) ([]Product, error) {
	rows, err := s.queries.ListActiveProducts(ctx, db.ListActiveProductsParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, fmt.Errorf("list products: %w", err)
	}

	out := make([]Product, 0, len(rows))
	for _, r := range rows {
		out = append(out, Product{
			ID:           r.ID,
			SKU:          r.Sku,
			Name:         r.Name,
			Description:  r.Description,
			PriceCents:   r.PriceCents,
			IsActive:     r.IsActive,
			AvailableQty: r.AvailableQty,
			ReservedQty:  r.ReservedQty,
			CreatedAt:    r.CreatedAt,
			UpdatedAt:    r.UpdatedAt,
		})
	}
	return out, nil
}

// Get returns a single product with its inventory by ID.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Product, error) {
	r, err := s.queries.GetProductByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get product: %w", err)
	}

	return &Product{
		ID:           r.ID,
		SKU:          r.Sku,
		Name:         r.Name,
		Description:  r.Description,
		PriceCents:   r.PriceCents,
		IsActive:     r.IsActive,
		AvailableQty: r.AvailableQty,
		ReservedQty:  r.ReservedQty,
		CreatedAt:    r.CreatedAt,
		UpdatedAt:    r.UpdatedAt,
	}, nil
}

// Create inserts a new product and its initial inventory row in one transaction.
func (s *Service) Create(ctx context.Context, in CreateInput) (*Product, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := db.New(tx)
	p, err := qtx.CreateProduct(ctx, db.CreateProductParams{
		Sku:         strings.TrimSpace(in.SKU),
		Name:        strings.TrimSpace(in.Name),
		Description: strings.TrimSpace(in.Description),
		PriceCents:  in.PriceCents,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrSKUExists
		}
		return nil, fmt.Errorf("create product: %w", err)
	}

	inv, err := qtx.CreateInventory(ctx, db.CreateInventoryParams{
		ProductID:    p.ID,
		AvailableQty: in.InitialStock,
	})
	if err != nil {
		return nil, fmt.Errorf("create inventory: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit tx: %w", err)
	}

	return &Product{
		ID:           p.ID,
		SKU:          p.Sku,
		Name:         p.Name,
		Description:  p.Description,
		PriceCents:   p.PriceCents,
		IsActive:     p.IsActive,
		AvailableQty: inv.AvailableQty,
		ReservedQty:  inv.ReservedQty,
		CreatedAt:    p.CreatedAt,
		UpdatedAt:    p.UpdatedAt,
	}, nil
}

// Update modifies a product and optionally its available stock.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in UpdateInput) (*Product, error) {
	existing, err := s.queries.GetProductByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get product: %w", err)
	}

	isActive := existing.IsActive
	if in.IsActive != nil {
		isActive = *in.IsActive
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := db.New(tx)
	updated, err := qtx.UpdateProduct(ctx, db.UpdateProductParams{
		ID:          id,
		Name:        strings.TrimSpace(in.Name),
		Description: strings.TrimSpace(in.Description),
		PriceCents:  in.PriceCents,
		IsActive:    isActive,
	})
	if err != nil {
		return nil, fmt.Errorf("update product: %w", err)
	}

	availQty := existing.AvailableQty
	reservedQty := existing.ReservedQty
	if in.AvailableQty != nil {
		inv, err := qtx.UpdateInventoryAvailableQty(ctx, db.UpdateInventoryAvailableQtyParams{
			ProductID:    id,
			AvailableQty: *in.AvailableQty,
		})
		if err != nil {
			return nil, fmt.Errorf("update inventory: %w", err)
		}
		availQty = inv.AvailableQty
		reservedQty = inv.ReservedQty
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit tx: %w", err)
	}

	return &Product{
		ID:           updated.ID,
		SKU:          updated.Sku,
		Name:         updated.Name,
		Description:  updated.Description,
		PriceCents:   updated.PriceCents,
		IsActive:     updated.IsActive,
		AvailableQty: availQty,
		ReservedQty:  reservedQty,
		CreatedAt:    updated.CreatedAt,
		UpdatedAt:    updated.UpdatedAt,
	}, nil
}

// Deactivate soft-deletes a product by marking it inactive.
func (s *Service) Deactivate(ctx context.Context, id uuid.UUID) error {
	affected, err := s.queries.DeactivateProduct(ctx, id)
	if err != nil {
		return fmt.Errorf("deactivate product: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

