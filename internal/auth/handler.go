package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

// ClaimsExtractor retrieves the authenticated user's ID from the request.
type ClaimsExtractor func(r *http.Request) (uuid.UUID, bool)

// Handler exposes HTTP endpoints for authentication.
type Handler struct {
	svc        *Service
	extractUID ClaimsExtractor
}

// NewHandler creates an auth HTTP Handler.
func NewHandler(svc *Service, extractUID ClaimsExtractor) *Handler {
	return &Handler{svc: svc, extractUID: extractUID}
}

type registerRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	FullName string `json:"fullName"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type refreshRequest struct {
	RefreshToken string `json:"refreshToken"`
}

// Register handles POST /api/v1/auth/register.
func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid request body", nil)
		return
	}
	if !strings.Contains(req.Email, "@") || len(req.Password) < 8 || strings.TrimSpace(req.FullName) == "" {
		writeJSON(w, http.StatusBadRequest, false, "valid email, fullName, and password (min 8 chars) are required", nil)
		return
	}

	pair, err := h.svc.Register(r.Context(), req.Email, req.Password, req.FullName)
	if err != nil {
		if errors.Is(err, ErrEmailExists) {
			writeJSON(w, http.StatusConflict, false, "email already registered", nil)
			return
		}
		writeJSON(w, http.StatusInternalServerError, false, "failed to register user", nil)
		return
	}

	writeJSON(w, http.StatusCreated, true, "registered successfully", pair)
}

// Login handles POST /api/v1/auth/login.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid request body", nil)
		return
	}
	if strings.TrimSpace(req.Email) == "" || req.Password == "" {
		writeJSON(w, http.StatusBadRequest, false, "email and password are required", nil)
		return
	}

	pair, err := h.svc.Login(r.Context(), req.Email, req.Password)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidCredential):
			writeJSON(w, http.StatusUnauthorized, false, "invalid email or password", nil)
		case errors.Is(err, ErrUserInactive):
			writeJSON(w, http.StatusForbidden, false, "user account is inactive", nil)
		default:
			writeJSON(w, http.StatusInternalServerError, false, "failed to login", nil)
		}
		return
	}

	writeJSON(w, http.StatusOK, true, "login successful", pair)
}

// Refresh handles POST /api/v1/auth/refresh.
func (h *Handler) Refresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.RefreshToken) == "" {
		writeJSON(w, http.StatusBadRequest, false, "refreshToken is required", nil)
		return
	}

	pair, err := h.svc.Refresh(r.Context(), req.RefreshToken)
	if err != nil {
		if errors.Is(err, ErrInvalidToken) || errors.Is(err, ErrUserInactive) {
			writeJSON(w, http.StatusUnauthorized, false, "invalid or expired refresh token", nil)
			return
		}
		writeJSON(w, http.StatusInternalServerError, false, "failed to refresh token", nil)
		return
	}

	writeJSON(w, http.StatusOK, true, "token refreshed", pair)
}

// Logout handles POST /api/v1/auth/logout.
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.extractUID(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, false, "authentication required", nil)
		return
	}

	var req refreshRequest
	_ = json.NewDecoder(r.Body).Decode(&req) // optional body

	if err := h.svc.Logout(r.Context(), userID, req.RefreshToken); err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "failed to logout", nil)
		return
	}

	writeJSON(w, http.StatusOK, true, "logged out", nil)
}

// Me handles GET /api/v1/auth/me.
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.extractUID(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, false, "authentication required", nil)
		return
	}

	user, err := h.svc.GetMe(r.Context(), userID)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, false, "user not found", nil)
		return
	}

	writeJSON(w, http.StatusOK, true, "current user", user)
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

