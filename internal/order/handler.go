package order

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// IdentityExtractor retrieves the authenticated user's ID and role from the request.
type IdentityExtractor func(r *http.Request) (userID uuid.UUID, role string, ok bool)

// Handler exposes HTTP endpoints for order management.
type Handler struct {
	svc      *Service
	identity IdentityExtractor
}

// NewHandler creates an order HTTP Handler.
func NewHandler(svc *Service, identity IdentityExtractor) *Handler {
	return &Handler{svc: svc, identity: identity}
}

// PlaceOrder handles POST /api/v1/orders and returns 202 Accepted.
func (h *Handler) PlaceOrder(w http.ResponseWriter, r *http.Request) {
	userID, _, ok := h.identity(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, false, "authentication required", nil)
		return
	}

	var in PlaceOrderInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid request body", nil)
		return
	}
	if len(in.Items) == 0 {
		writeJSON(w, http.StatusBadRequest, false, "order must contain at least one item", nil)
		return
	}
	for _, it := range in.Items {
		if it.ProductID == uuid.Nil || it.Quantity <= 0 {
			writeJSON(w, http.StatusBadRequest, false, "each item requires a valid productId and positive quantity", nil)
			return
		}
	}

	res, err := h.svc.PlaceOrder(r.Context(), userID, in)
	if err != nil {
		if errors.Is(err, ErrProductNotFound) {
			writeJSON(w, http.StatusBadRequest, false, "one or more products are invalid or inactive", nil)
			return
		}
		writeJSON(w, http.StatusInternalServerError, false, "failed to place order", nil)
		return
	}

	writeJSON(w, http.StatusAccepted, true, "Order accepted for processing", res)
}

// ListOrders handles GET /api/v1/orders (ADMIN, MANAGER).
func (h *Handler) ListOrders(w http.ResponseWriter, r *http.Request) {
	limit, offset := parsePagination(r)
	statusFilter := r.URL.Query().Get("status")
	orders, err := h.svc.ListAll(r.Context(), statusFilter, limit, offset)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "failed to list orders", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "orders retrieved", orders)
}

// ListMyOrders handles GET /api/v1/orders/my-orders (CUSTOMER).
func (h *Handler) ListMyOrders(w http.ResponseWriter, r *http.Request) {
	userID, _, ok := h.identity(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, false, "authentication required", nil)
		return
	}
	limit, offset := parsePagination(r)
	orders, err := h.svc.ListByUser(r.Context(), userID, limit, offset)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "failed to list orders", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "orders retrieved", orders)
}

// GetOrder handles GET /api/v1/orders/{id}.
func (h *Handler) GetOrder(w http.ResponseWriter, r *http.Request) {
	userID, role, ok := h.identity(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, false, "authentication required", nil)
		return
	}
	orderID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid order id", nil)
		return
	}

	detail, err := h.svc.GetDetail(r.Context(), orderID, userID, role)
	if err != nil {
		handleOrderErr(w, err, "failed to get order")
		return
	}
	writeJSON(w, http.StatusOK, true, "order retrieved", detail)
}

// CancelOrder handles POST /api/v1/orders/{id}/cancel.
func (h *Handler) CancelOrder(w http.ResponseWriter, r *http.Request) {
	userID, role, ok := h.identity(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, false, "authentication required", nil)
		return
	}
	orderID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid order id", nil)
		return
	}

	summary, err := h.svc.Cancel(r.Context(), orderID, userID, role)
	if err != nil {
		handleOrderErr(w, err, "failed to cancel order")
		return
	}
	writeJSON(w, http.StatusOK, true, "order cancelled", summary)
}

// GetOrderEvents handles GET /api/v1/orders/{id}/events.
func (h *Handler) GetOrderEvents(w http.ResponseWriter, r *http.Request) {
	userID, role, ok := h.identity(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, false, "authentication required", nil)
		return
	}
	orderID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid order id", nil)
		return
	}

	events, err := h.svc.GetEvents(r.Context(), orderID, userID, role)
	if err != nil {
		handleOrderErr(w, err, "failed to get order events")
		return
	}
	writeJSON(w, http.StatusOK, true, "order events retrieved", events)
}

func handleOrderErr(w http.ResponseWriter, err error, fallback string) {
	switch {
	case errors.Is(err, ErrNotFound):
		writeJSON(w, http.StatusNotFound, false, "order not found", nil)
	case errors.Is(err, ErrForbidden):
		writeJSON(w, http.StatusForbidden, false, "insufficient permissions", nil)
	case errors.Is(err, ErrOrderNotCancellable):
		writeJSON(w, http.StatusConflict, false, "order cannot be cancelled in its current status", nil)
	default:
		writeJSON(w, http.StatusInternalServerError, false, fallback, nil)
	}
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

