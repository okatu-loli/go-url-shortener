// Package service holds the business logic for the URL shortener, depending
// only on the LinkRepository and Cache interfaces so it can be unit-tested
// against mocks.
package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/okatu-loli/go-url-shortener/internal/domain"
)

//go:generate go run go.uber.org/mock/mockgen -source=service.go -destination=mocks/mocks.go -package=mocks

// LinkRepository is the persistence port for links.
type LinkRepository interface {
	Create(ctx context.Context, code, longURL string) (*domain.Link, error)
	GetByCode(ctx context.Context, code string) (*domain.Link, error)
	Delete(ctx context.Context, code string) error
	IncrementClicks(ctx context.Context, code string, delta int64) error
}

// Cache is the caching/counter port backed by Redis in production.
type Cache interface {
	GetURL(ctx context.Context, code string) (string, bool, error)
	SetURL(ctx context.Context, code, longURL string) error
	DeleteURL(ctx context.Context, code string) error
	IncrClick(ctx context.Context, code string) error
	PendingClicks(ctx context.Context, code string) (int64, error)
}

// ErrAliasAlreadyExists is returned by Create when the unique constraint fires.
// Repositories must translate driver-specific unique-violation errors into this
// so the service can react (retry random codes, or 409 for custom aliases).
var ErrAliasAlreadyExists = errors.New("code already exists")

var aliasRe = regexp.MustCompile(`^[A-Za-z0-9_-]{3,32}$`)

var reservedWords = map[string]bool{
	"api":          true,
	"swagger":      true,
	"openapi.yaml": true,
	"healthz":      true,
}

// ValidationError signals invalid user input (mapped to HTTP 400 by the handler).
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// Service implements the URL shortener business logic.
type Service struct {
	repo       LinkRepository
	cache      Cache
	codeLen    int
	maxRetries int
}

// New builds a Service.
func New(repo LinkRepository, cache Cache, codeLen int) *Service {
	return &Service{repo: repo, cache: cache, codeLen: codeLen, maxRetries: 5}
}

// Create stores a new link, optionally with a custom alias.
func (s *Service) Create(ctx context.Context, rawURL, customAlias string) (*domain.Link, error) {
	if err := validateURL(rawURL); err != nil {
		return nil, err
	}

	if customAlias != "" {
		if !aliasRe.MatchString(customAlias) {
			return nil, &ValidationError{Msg: "custom_alias must match ^[A-Za-z0-9_-]{3,32}$"}
		}
		if reservedWords[strings.ToLower(customAlias)] {
			return nil, &ValidationError{Msg: "custom_alias is reserved"}
		}
		link, err := s.repo.Create(ctx, customAlias, rawURL)
		if errors.Is(err, ErrAliasAlreadyExists) {
			return nil, domain.ErrAliasTaken
		}
		if err != nil {
			return nil, err
		}
		_ = s.cache.SetURL(ctx, link.Code, link.LongURL)
		return link, nil
	}

	for i := 0; i < s.maxRetries; i++ {
		code, err := generateCode(s.codeLen)
		if err != nil {
			return nil, err
		}
		link, err := s.repo.Create(ctx, code, rawURL)
		if errors.Is(err, ErrAliasAlreadyExists) {
			continue
		}
		if err != nil {
			return nil, err
		}
		_ = s.cache.SetURL(ctx, link.Code, link.LongURL)
		return link, nil
	}
	return nil, fmt.Errorf("failed to generate unique code after %d attempts", s.maxRetries)
}

// Resolve returns the long URL for a code (cache-first) and records a click.
func (s *Service) Resolve(ctx context.Context, code string) (string, error) {
	if longURL, ok, err := s.cache.GetURL(ctx, code); err == nil && ok {
		_ = s.cache.IncrClick(ctx, code)
		return longURL, nil
	}

	link, err := s.repo.GetByCode(ctx, code)
	if err != nil {
		return "", err
	}
	_ = s.cache.SetURL(ctx, link.Code, link.LongURL)
	_ = s.cache.IncrClick(ctx, code)
	return link.LongURL, nil
}

// Stats returns the link with clicks = persisted + pending Redis delta.
func (s *Service) Stats(ctx context.Context, code string) (*domain.Link, error) {
	link, err := s.repo.GetByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	if pending, err := s.cache.PendingClicks(ctx, code); err == nil {
		link.Clicks += pending
	}
	return link, nil
}

// Delete removes a link and evicts its cache entry.
func (s *Service) Delete(ctx context.Context, code string) error {
	if err := s.repo.Delete(ctx, code); err != nil {
		return err
	}
	_ = s.cache.DeleteURL(ctx, code)
	return nil
}

func validateURL(raw string) error {
	if raw == "" {
		return &ValidationError{Msg: "url is required"}
	}
	if len(raw) > 2048 {
		return &ValidationError{Msg: "url exceeds 2048 characters"}
	}
	u, err := url.ParseRequestURI(raw)
	if err != nil {
		return &ValidationError{Msg: "url is not a valid URI"}
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return &ValidationError{Msg: "url scheme must be http or https"}
	}
	if u.Host == "" {
		return &ValidationError{Msg: "url must include a host"}
	}
	return nil
}
