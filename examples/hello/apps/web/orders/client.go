package orders

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/fessalonline/garmi/pkg/config"
)

// APIBase is the base URL of the api app, e.g. http://localhost:8081.
type APIBase string

// NewAPIBase reads the api app's URL from API_URL (default
// http://localhost:8081) in the app's Env external.
func NewAPIBase(src config.Source) (APIBase, error) {
	r := config.NewReader(src, "")
	u := r.URL("API_URL", "http://localhost:8081")
	if err := r.Err(); err != nil {
		return "", err
	}
	return APIBase(strings.TrimRight(u.String(), "/")), nil
}

// Client implements Store over the api app's JSON API (/orders).
type Client struct {
	base APIBase
	http *http.Client
}

// NewClient returns the HTTP adapter for Store.
func NewClient(base APIBase) Store {
	return &Client{base: base, http: &http.Client{Timeout: 10 * time.Second}}
}

// List implements Store.
func (c *Client) List(ctx context.Context) ([]Order, error) {
	var out []Order
	return out, c.do(ctx, http.MethodGet, "", nil, &out)
}

// Get implements Store.
func (c *Client) Get(ctx context.Context, id int64) (Order, error) {
	var out Order
	return out, c.do(ctx, http.MethodGet, "/"+strconv.FormatInt(id, 10), nil, &out)
}

// Create implements Store.
func (c *Client) Create(ctx context.Context, name string) (Order, error) {
	var out Order
	return out, c.do(ctx, http.MethodPost, "", map[string]string{"name": name}, &out)
}

// Update implements Store.
func (c *Client) Update(ctx context.Context, id int64, name string) (Order, error) {
	var out Order
	return out, c.do(ctx, http.MethodPut, "/"+strconv.FormatInt(id, 10), map[string]string{"name": name}, &out)
}

// Delete implements Store.
func (c *Client) Delete(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, "/"+strconv.FormatInt(id, 10), nil, nil)
}

// do sends one request and decodes the JSON response into out. 404 and 422
// map to ErrNotFound and ErrInvalidName.
func (c *Client) do(ctx context.Context, method, suffix string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, string(c.base)+"/orders"+suffix, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("orders api: %w", err)
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case res.StatusCode == http.StatusUnprocessableEntity:
		return ErrInvalidName
	case res.StatusCode >= 300:
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return fmt.Errorf("orders api: %s %s: %s: %s", method, req.URL.Path, res.Status, bytes.TrimSpace(msg))
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}
