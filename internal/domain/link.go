// Package domain holds core entities and errors shared across layers.
package domain

import (
	"errors"
	"time"
)

// Link is a shortened URL record.
type Link struct {
	ID        int64     `json:"-"`
	Code      string    `json:"code"`
	LongURL   string    `json:"long_url"`
	Clicks    int64     `json:"clicks"`
	CreatedAt time.Time `json:"created_at"`
}

// Sentinel errors used across layers to signal well-known conditions.
var (
	// ErrNotFound indicates the requested code does not exist.
	ErrNotFound = errors.New("link not found")
	// ErrAliasTaken indicates a requested custom alias is already in use.
	ErrAliasTaken = errors.New("alias already taken")
)
