package product

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// Handler exposes HTTP endpoints for product management.
type Handler struct {
	svc *Service
}

// NewHandler creates a product HTTP Handler.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// List handles GET /api/v1/products.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	limit, offset := parsePagination(r)
	items, err := h.svc.List(r.Context(), limit, offset)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "failed to list products", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "products retrieved", items)
}

// Get handles GET /api/v1/products/{id}.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid product id", nil)
		return
	}

	p, err := h.svc.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeJSON(w, http.StatusNotFound, false, "product not found", nil)
			return
		}
		writeJSON(w, http.StatusInternalServerError, false, "failed to get product", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "product retrieved", p)
}

// Create handles POST /api/v1/products.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var in CreateInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid request body", nil)
		return
	}
	if strings.TrimSpace(in.SKU) == "" || strings.TrimSpace(in.Name) == "" || in.PriceCents < 0 || in.InitialStock < 0 {
		writeJSON(w, http.StatusBadRequest, false, "sku, name, non-negative priceCents, and non-negative initialStock are required", nil)
		return
	}

	p, err := h.svc.Create(r.Context(), in)
	if err != nil {
		if errors.Is(err, ErrSKUExists) {
			writeJSON(w, http.StatusConflict, false, "product SKU already exists", nil)
			return
		}
		writeJSON(w, http.StatusInternalServerError, false, "failed to create product", nil)
		return
	}
	writeJSON(w, http.StatusCreated, true, "product created", p)
}

// Update handles PUT /api/v1/products/{id}.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid product id", nil)
		return
	}

	var in UpdateInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid request body", nil)
		return
	}
	if strings.TrimSpace(in.Name) == "" || in.PriceCents < 0 || (in.AvailableQty != nil && *in.AvailableQty < 0) {
		writeJSON(w, http.StatusBadRequest, false, "valid name, non-negative priceCents, and non-negative availableQty are required", nil)
		return
	}

	p, err := h.svc.Update(r.Context(), id, in)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeJSON(w, http.StatusNotFound, false, "product not found", nil)
			return
		}
		writeJSON(w, http.StatusInternalServerError, false, "failed to update product", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "product updated", p)
}

// Deactivate handles DELETE /api/v1/products/{id}.
func (h *Handler) Deactivate(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid product id", nil)
		return
	}

	if err := h.svc.Deactivate(r.Context(), id); err != nil {
		if errors.Is(err, ErrNotFound) {
			writeJSON(w, http.StatusNotFound, false, "product not found", nil)
			return
		}
		writeJSON(w, http.StatusInternalServerError, false, "failed to deactivate product", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "product deactivated", nil)
}

func parsePagination(r *http.Request) (limit, offset int32) {
	limit = 20
	offset = 0
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= 100 {
		limit = int32(v)
	}
	if v, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && v >= 0 {
		offset = int32(v)
	}
	return limit, offset
}

func writeJSON(w http.ResponseWriter, status int, success bool, message string, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"success": success,
		"message": message,
		"data":    data,
	})
}

