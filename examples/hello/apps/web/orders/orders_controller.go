package orders

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/fessalonline/garmi/pkg/mvc"
	"github.com/fessalonline/garmi/pkg/routing"
)

// OrdersController serves the orders pages: it loads view models
// from the api through the Store port and renders views/orders/*.gox.
// Forms use POST only, as HTML does; success redirects (303), invalid input
// re-renders the form (422).
type OrdersController struct {
	store Store
	views *mvc.Views
}

// NewOrdersController constructs the controller.
func NewOrdersController(store Store, views *mvc.Views) *OrdersController {
	return &OrdersController{store: store, views: views}
}

// Index lists every order.
//
//go:route GET /orders
func (c *OrdersController) Index(w http.ResponseWriter, r *http.Request) {
	rows, err := c.store.List(r.Context())
	if err != nil {
		c.fail(w, r, err)
		return
	}
	_ = c.views.Render(w, r, "orders/index", http.StatusOK, map[string]any{"title": "Orders", "orders": rows})
}

// New shows an empty form.
//
//go:route GET /orders/new
func (c *OrdersController) New(w http.ResponseWriter, r *http.Request) {
	c.form(w, r, http.StatusOK, Form{})
}

// Create stores a new order from the form.
//
//go:route POST /orders
func (c *OrdersController) Create(w http.ResponseWriter, r *http.Request) {
	name := r.PostFormValue("name")
	row, err := c.store.Create(r.Context(), name)
	if errors.Is(err, ErrInvalidName) {
		c.form(w, r, http.StatusUnprocessableEntity, Form{Name: name, Errors: map[string]string{"name": "Name must not be empty."}})
		return
	}
	if err != nil {
		c.fail(w, r, err)
		return
	}
	mvc.Redirect(w, r, "/orders/"+strconv.FormatInt(row.ID, 10))
}

// Show shows one order.
//
//go:route GET /orders/:id
func (c *OrdersController) Show(w http.ResponseWriter, r *http.Request) {
	row, ok := c.load(w, r)
	if !ok {
		return
	}
	_ = c.views.Render(w, r, "orders/show", http.StatusOK, map[string]any{"title": row.Name, "order": row})
}

// Edit shows the form for an existing order.
//
//go:route GET /orders/:id/edit
func (c *OrdersController) Edit(w http.ResponseWriter, r *http.Request) {
	row, ok := c.load(w, r)
	if !ok {
		return
	}
	c.form(w, r, http.StatusOK, Form{ID: row.ID, Name: row.Name})
}

// Update saves the form for an existing order.
//
//go:route POST /orders/:id
func (c *OrdersController) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	name := r.PostFormValue("name")
	_, err := c.store.Update(r.Context(), id, name)
	if errors.Is(err, ErrInvalidName) {
		c.form(w, r, http.StatusUnprocessableEntity, Form{ID: id, Name: name, Errors: map[string]string{"name": "Name must not be empty."}})
		return
	}
	if err != nil {
		c.fail(w, r, err)
		return
	}
	mvc.Redirect(w, r, "/orders/"+strconv.FormatInt(id, 10))
}

// Delete removes a order.
//
//go:route POST /orders/:id/delete
func (c *OrdersController) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := c.store.Delete(r.Context(), id); err != nil {
		c.fail(w, r, err)
		return
	}
	mvc.Redirect(w, r, "/orders")
}

func (c *OrdersController) load(w http.ResponseWriter, r *http.Request) (Order, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return Order{}, false
	}
	row, err := c.store.Get(r.Context(), id)
	if err != nil {
		c.fail(w, r, err)
		return Order{}, false
	}
	return row, true
}

func (c *OrdersController) form(w http.ResponseWriter, r *http.Request, status int, f Form) {
	title := "New order"
	if f.ID != 0 {
		title = "Edit order"
	}
	_ = c.views.Render(w, r, "orders/form", status, map[string]any{"title": title, "form": f})
}

// fail answers 404 for a missing order; anything else is a 500
// whose cause is logged, not shown.
func (c *OrdersController) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	slog.ErrorContext(r.Context(), "orders", "err", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(routing.Param(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return 0, false
	}
	return id, true
}
