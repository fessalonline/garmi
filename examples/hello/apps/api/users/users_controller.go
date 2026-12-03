package users

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/fessalonline/garmi/pkg/routing"
)

// UsersController serves the users HTTP API. Routes are declared
// with //go:route and registered by the generated RegisterUsersControllerRoutes.
type UsersController struct {
	svc *Service
}

// NewUsersController constructs the controller.
func NewUsersController(svc *Service) *UsersController {
	return &UsersController{svc: svc}
}

// Show returns one user.
//
//go:route GET /users/:id
func (c *UsersController) Show(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(routing.Param(r, "id"), 10, 64)
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	row, err := c.svc.Get(r.Context(), id)
	if errors.Is(err, ErrNotFound) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, row)
}

// Create stores a new user.
//
//go:route POST /users
func (c *UsersController) Create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}
	row, err := c.svc.Create(r.Context(), in.Name)
	if errors.Is(err, ErrInvalidName) {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, row)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
