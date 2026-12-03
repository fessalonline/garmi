package users

import (
	"context"
	"errors"
	"strings"

	"github.com/fessalonline/garmi/pkg/uow"
)

// ErrInvalidName is returned when a name is empty.
var ErrInvalidName = errors.New("users: name must not be empty")

// Service is the users application service. Every use case runs in an
// explicit unit of work whose session is passed to the repository.
type Service struct {
	repo Repository
	work uow.UnitOfWork
}

// NewService constructs the Service.
func NewService(repo Repository, work uow.UnitOfWork) *Service {
	return &Service{repo: repo, work: work}
}

// Get returns the user with the given id.
func (s *Service) Get(ctx context.Context, id int64) (User, error) {
	var out User
	err := s.work.Do(ctx, func(ctx context.Context, sess uow.Session) error {
		var err error
		out, err = s.repo.Get(ctx, sess, id)
		return err
	})
	return out, err
}

// Create stores a new user.
func (s *Service) Create(ctx context.Context, name string) (User, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return User{}, ErrInvalidName
	}
	var out User
	err := s.work.Do(ctx, func(ctx context.Context, sess uow.Session) error {
		var err error
		out, err = s.repo.Create(ctx, sess, name)
		return err
	})
	return out, err
}
