package greetings

import "hello/libs/shared"

// Service is the greetings application service.
type Service struct{}

// NewService constructs the Service.
func NewService() *Service { return &Service{} }

// Hello returns a greeting.
func (s *Service) Hello() string { return "hello from greetings (via " + shared.Name() + ")" }
