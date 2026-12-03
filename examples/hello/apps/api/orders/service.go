package orders

import (
	"context"
	"strings"

	"github.com/fessalonline/garmi/pkg/uow"
)

// Service is the orders application service. Every use case runs in an
// explicit unit of work whose session is passed to the repository.
type Service struct {
	repo Repository
	work uow.UnitOfWork
}

// NewService constructs the Service.
func NewService(repo Repository, work uow.UnitOfWork) *Service {
	return &Service{repo: repo, work: work}
}

// List returns every order, oldest first.
func (s *Service) List(ctx context.Context) ([]Order, error) {
	var out []Order
	err := s.work.Do(ctx, func(ctx context.Context, sess uow.Session) error {
		var err error
		out, err = s.repo.List(ctx, sess)
		return err
	})
	return out, err
}

// Get returns the order with the given id.
func (s *Service) Get(ctx context.Context, id int64) (Order, error) {
	var out Order
	err := s.work.Do(ctx, func(ctx context.Context, sess uow.Session) error {
		var err error
		out, err = s.repo.Get(ctx, sess, id)
		return err
	})
	return out, err
}

// Create stores a new order.
func (s *Service) Create(ctx context.Context, name string) (Order, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Order{}, ErrInvalidName
	}
	var out Order
	err := s.work.Do(ctx, func(ctx context.Context, sess uow.Session) error {
		var err error
		out, err = s.repo.Create(ctx, sess, name)
		return err
	})
	return out, err
}

// Update renames the order with the given id.
func (s *Service) Update(ctx context.Context, id int64, name string) (Order, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Order{}, ErrInvalidName
	}
	var out Order
	err := s.work.Do(ctx, func(ctx context.Context, sess uow.Session) error {
		var err error
		out, err = s.repo.Update(ctx, sess, id, name)
		return err
	})
	return out, err
}

// Delete removes the order with the given id.
func (s *Service) Delete(ctx context.Context, id int64) error {
	return s.work.Do(ctx, func(ctx context.Context, sess uow.Session) error {
		return s.repo.Delete(ctx, sess, id)
	})
}
