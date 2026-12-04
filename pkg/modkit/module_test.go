package modkit

import (
	"errors"
	"reflect"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

type (
	DB          struct{}
	UserRepo    struct{ db *DB }
	UserService struct{ repo *UserRepo }
	Billing     struct{ users *UserService }
	Config      struct{ DSN string }
	UserCtl     struct{ svc *UserService }
)

func NewDB(Config) (*DB, error)               { return &DB{}, nil }
func NewUserRepo(db *DB) *UserRepo            { return &UserRepo{db: db} }
func NewUserService(r *UserRepo) *UserService { return &UserService{repo: r} }
func NewBilling(u *UserService) *Billing      { return &Billing{users: u} }
func NewUserCtl(s *UserService) *UserCtl      { return &UserCtl{svc: s} }
func badOnlyError() error                     { return nil }
func badSecondResult() (*DB, int)             { return nil, 0 }

func modules() (platform, users, billing ModuleDef) {
	platform = ModuleDef{
		Name:      "platform",
		Providers: []any{Config{DSN: "x"}, NewDB},
		Exports:   []any{NewDB},
	}
	users = ModuleDef{
		Name:        "users",
		Imports:     []Module{platform},
		Providers:   []any{NewUserRepo, NewUserService},
		Controllers: []any{NewUserCtl},
		Exports:     []any{NewUserService},
	}
	billing = ModuleDef{
		Name:      "billing",
		Imports:   []Module{users, platform},
		Providers: []any{NewBilling},
	}
	return
}

func TestResolveOrdersImportsFirst(t *testing.T) {
	platform, users, billing := modules()
	_ = platform
	_ = users
	r := NewRegistry()
	require.NoError(t, r.Register(billing))
	assert.Equal(t, []string{"billing", "users", "platform"}, r.Names())

	got, err := r.Resolve()
	require.NoError(t, err)
	names := make([]string, len(got))
	for i, m := range got {
		names[i] = m.Name
	}
	assert.Equal(t, []string{"platform", "users", "billing"}, names)

	assert.Equal(t, []reflect.Type{reflect.TypeFor[*UserService]()}, got[1].Exports)
	assert.Equal(t, []reflect.Type{reflect.TypeFor[*Billing]()}, got[2].Provides)
	assert.Equal(t, []string{"users", "platform"}, got[2].Imports)
}

func TestResolveDetectsCycleAndNamesIt(t *testing.T) {
	var a, b, c ModuleDef
	// Build a -> b -> c -> a through a Module that resolves lazily.
	a = ModuleDef{Name: "a"}
	b = ModuleDef{Name: "b"}
	c = ModuleDef{Name: "c"}
	lazyA := lazy(func() ModuleDef { return a })
	c.Imports = []Module{lazyA}
	b.Imports = []Module{c}
	a.Imports = []Module{b}

	r := NewRegistry()
	require.NoError(t, r.Register(a))
	err := r.Validate()
	var ce *CycleError
	require.ErrorAs(t, err, &ce)
	assert.Equal(t, []string{"a", "b", "c", "a"}, ce.Path)
	assert.EqualError(t, err, "modkit: import cycle: a -> b -> c -> a")
}

type lazy func() ModuleDef

func (l lazy) Def() ModuleDef { return l() }

func TestExportMustBeProvided(t *testing.T) {
	platform, _, _ := modules()
	bad := ModuleDef{
		Name:      "bad",
		Imports:   []Module{platform},
		Providers: []any{NewUserRepo},
		Exports:   []any{NewUserService}, // not provided here, not exported by platform
	}
	r := NewRegistry()
	require.NoError(t, r.Register(bad))
	err := r.Validate()
	require.ErrorIs(t, err, ErrInvalidExport)
	assert.Contains(t, err.Error(), "*modkit.UserService")
}

func TestReExportOfImportedProviderAndModule(t *testing.T) {
	platform, users, _ := modules()
	facade := ModuleDef{
		Name:    "facade",
		Imports: []Module{users, platform},
		Exports: []any{NewUserService, platform},
	}
	r := NewRegistry()
	require.NoError(t, r.Register(facade))
	got, err := r.Resolve()
	require.NoError(t, err)
	last := got[len(got)-1]
	assert.ElementsMatch(t,
		[]reflect.Type{reflect.TypeFor[*UserService](), reflect.TypeFor[*DB]()},
		last.Exports)
}

func TestReExportOfModuleNotImported(t *testing.T) {
	platform, _, _ := modules()
	m := ModuleDef{Name: "m", Exports: []any{platform}}
	r := NewRegistry()
	require.NoError(t, r.Register(m))
	require.ErrorIs(t, r.Validate(), ErrInvalidExport)
}

func TestDuplicateNameWithDifferentDefinition(t *testing.T) {
	r := NewRegistry()
	require.NoError(t, r.Register(ModuleDef{Name: "x", Providers: []any{NewUserRepo}}))
	require.NoError(t, r.Register(ModuleDef{Name: "x", Providers: []any{NewUserRepo}}), "same definition is idempotent")
	err := r.Register(ModuleDef{Name: "x", Providers: []any{NewBilling}})
	require.ErrorIs(t, err, ErrDuplicateModule)
}

func TestInvalidModulesAndProviders(t *testing.T) {
	r := NewRegistry()
	require.ErrorIs(t, r.Register(ModuleDef{}), ErrInvalidModule)
	require.ErrorIs(t, r.Register(ModuleDef{Name: "p", Imports: []Module{nil}}), ErrInvalidModule)

	for name, p := range map[string]any{
		"only error":    badOnlyError,
		"second result": badSecondResult,
		"nil":           nil,
	} {
		t.Run(name, func(t *testing.T) {
			r := NewRegistry()
			require.NoError(t, r.Register(ModuleDef{Name: "m", Providers: []any{p}}))
			require.ErrorIs(t, r.Validate(), ErrInvalidProvider)
		})
	}

	r = NewRegistry()
	require.NoError(t, r.Register(ModuleDef{Name: "dup", Providers: []any{NewUserRepo, func(*DB) *UserRepo { return nil }}}))
	require.ErrorIs(t, r.Validate(), ErrDuplicateProvide)
}

func TestProvidedType(t *testing.T) {
	typ, err := ProvidedType(NewDB)
	require.NoError(t, err)
	assert.Equal(t, reflect.TypeFor[*DB](), typ)

	typ, err = ProvidedType(Config{})
	require.NoError(t, err)
	assert.Equal(t, reflect.TypeFor[Config](), typ)

	_, err = ProvidedType(func() {})
	assert.True(t, errors.Is(err, ErrInvalidProvider))
}
