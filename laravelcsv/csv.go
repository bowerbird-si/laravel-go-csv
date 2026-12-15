package laravelcsv

import (
	"context"
	"fmt"
	"slices"

	laravel "go.laravel.com"
	"go.laravel.com/web"

	"github.com/bowerbird-si/laravel-go-csv"
)

// Package installs the League CSV adapter in a Laravel application. Its zero
// value installs the defaults. See [ExampleNew].
type Package struct {
	configure []func(*Config)
}

var _ laravel.Package = (*Package)(nil)

// New creates a Laravel package for League CSV. Callbacks amend [DefaultConfig]
// in order when the application starts. See [ExampleNew].
func New(configure ...func(*Config)) *Package {
	return &Package{configure: slices.Clone(configure)}
}

type serviceKey struct{}

// Register validates and installs the League CSV service for this application.
func (p *Package) Register(app *laravel.Registrar) error {
	if p == nil {
		return fmt.Errorf("laravelcsv: %w: nil package", csv.ErrInvalidArgument)
	}
	cfg := DefaultConfig()
	for _, change := range p.configure {
		if change != nil {
			change(&cfg)
		}
	}
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("laravelcsv: %w", err)
	}

	svc := Service{config: cfg}
	app.Services(svc)
	app.Middleware(func(m *laravel.Middleware) {
		// The framework's ServicesOf panics when a service is absent. Carry
		// the service in request context so From can support optional registration.
		m.Global.Prepend(web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
			return next(r.WithContext(context.WithValue(r.Context(), serviceKey{}, svc)))
		}))
	})
	return nil
}

// Service applies application defaults to League CSV uploads and streams.
// Obtain one with [From].
type Service struct {
	config Config
}

// From returns a League CSV service for r's application. It uses
// [DefaultConfig] if the app did not register the package or r is nil.
func From(r *web.Request) *Service {
	if r != nil && r.Request != nil {
		if svc, ok := r.Context().Value(serviceKey{}).(Service); ok {
			return &svc
		}
	}
	return &Service{config: DefaultConfig()}
}

// ConfigFrom returns a copy of the League CSV settings used by [From].
func ConfigFrom(r *web.Request) Config {
	return From(r).config
}
