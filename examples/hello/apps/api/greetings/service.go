package greetings

import "hello/libs/shared"

// Service is the greetings application service. The package has no
// module.go: `garmi g wire` infers its module into module_gen.go and
// generates NewService into new_gen.go (ADR 0007).
//
//go:expose
type Service struct{}

// Hello returns a greeting.
func (s *Service) Hello() string { return "hello from greetings (via " + shared.Name() + ")" }
