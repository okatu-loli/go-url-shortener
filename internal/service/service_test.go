package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/okatu-loli/go-url-shortener/internal/domain"
	"github.com/okatu-loli/go-url-shortener/internal/service/mocks"
)

func TestCreate_RandomCode(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockLinkRepository(ctrl)
	cache := mocks.NewMockCache(ctrl)

	repo.EXPECT().Create(gomock.Any(), gomock.Len(7), "https://example.com").
		DoAndReturn(func(_ context.Context, code, url string) (*domain.Link, error) {
			return &domain.Link{Code: code, LongURL: url}, nil
		})
	cache.EXPECT().SetURL(gomock.Any(), gomock.Any(), "https://example.com").Return(nil)

	svc := New(repo, cache, 7)
	link, err := svc.Create(context.Background(), "https://example.com", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(link.Code) != 7 {
		t.Fatalf("expected 7-char code, got %q", link.Code)
	}
}

func TestCreate_CustomAlias(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockLinkRepository(ctrl)
	cache := mocks.NewMockCache(ctrl)

	repo.EXPECT().Create(gomock.Any(), "my-link", "https://example.com").
		Return(&domain.Link{Code: "my-link", LongURL: "https://example.com"}, nil)
	cache.EXPECT().SetURL(gomock.Any(), "my-link", "https://example.com").Return(nil)

	svc := New(repo, cache, 7)
	link, err := svc.Create(context.Background(), "https://example.com", "my-link")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if link.Code != "my-link" {
		t.Fatalf("expected alias used, got %q", link.Code)
	}
}

func TestCreate_AliasTaken(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockLinkRepository(ctrl)
	cache := mocks.NewMockCache(ctrl)

	repo.EXPECT().Create(gomock.Any(), "dup", gomock.Any()).Return(nil, ErrAliasAlreadyExists)

	svc := New(repo, cache, 7)
	_, err := svc.Create(context.Background(), "https://other.com", "dup")
	if !errors.Is(err, domain.ErrAliasTaken) {
		t.Fatalf("expected ErrAliasTaken, got %v", err)
	}
}

func TestCreate_InvalidURL(t *testing.T) {
	ctrl := gomock.NewController(t)
	// No repo/cache calls expected: validation fails before reaching them.
	svc := New(mocks.NewMockLinkRepository(ctrl), mocks.NewMockCache(ctrl), 7)
	cases := []string{"", "ftp://example.com", "not-a-url", "javascript:alert(1)"}
	for _, c := range cases {
		_, err := svc.Create(context.Background(), c, "")
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("url %q: expected ValidationError, got %v", c, err)
		}
	}
}

func TestCreate_InvalidAlias(t *testing.T) {
	ctrl := gomock.NewController(t)
	svc := New(mocks.NewMockLinkRepository(ctrl), mocks.NewMockCache(ctrl), 7)
	var ve *ValidationError
	if _, err := svc.Create(context.Background(), "https://example.com", "no"); !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError for short alias, got %v", err)
	}
	if _, err := svc.Create(context.Background(), "https://example.com", "api"); !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError for reserved alias, got %v", err)
	}
}

func TestCreate_CollisionRetry(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockLinkRepository(ctrl)
	cache := mocks.NewMockCache(ctrl)

	gomock.InOrder(
		repo.EXPECT().Create(gomock.Any(), gomock.Len(7), "https://example.com").
			Return(nil, ErrAliasAlreadyExists),
		repo.EXPECT().Create(gomock.Any(), gomock.Len(7), "https://example.com").
			DoAndReturn(func(_ context.Context, code, url string) (*domain.Link, error) {
				return &domain.Link{Code: code, LongURL: url}, nil
			}),
	)
	cache.EXPECT().SetURL(gomock.Any(), gomock.Any(), "https://example.com").Return(nil)

	svc := New(repo, cache, 7)
	link, err := svc.Create(context.Background(), "https://example.com", "")
	if err != nil {
		t.Fatalf("expected retry to succeed, got %v", err)
	}
	if link == nil {
		t.Fatal("expected a link after retry")
	}
}

func TestResolve_CacheHit(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockLinkRepository(ctrl)
	cache := mocks.NewMockCache(ctrl)

	cache.EXPECT().GetURL(gomock.Any(), "abc").Return("https://cached.com", true, nil)
	cache.EXPECT().IncrClick(gomock.Any(), "abc").Return(nil)

	svc := New(repo, cache, 7)
	got, err := svc.Resolve(context.Background(), "abc")
	if err != nil || got != "https://cached.com" {
		t.Fatalf("expected cached url, got %q err=%v", got, err)
	}
}

func TestResolve_CacheMissReadsRepo(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockLinkRepository(ctrl)
	cache := mocks.NewMockCache(ctrl)

	cache.EXPECT().GetURL(gomock.Any(), "abc").Return("", false, nil)
	repo.EXPECT().GetByCode(gomock.Any(), "abc").
		Return(&domain.Link{Code: "abc", LongURL: "https://db.com"}, nil)
	cache.EXPECT().SetURL(gomock.Any(), "abc", "https://db.com").Return(nil)
	cache.EXPECT().IncrClick(gomock.Any(), "abc").Return(nil)

	svc := New(repo, cache, 7)
	got, err := svc.Resolve(context.Background(), "abc")
	if err != nil || got != "https://db.com" {
		t.Fatalf("expected db url, got %q err=%v", got, err)
	}
}

func TestResolve_NotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockLinkRepository(ctrl)
	cache := mocks.NewMockCache(ctrl)

	cache.EXPECT().GetURL(gomock.Any(), "missing").Return("", false, nil)
	repo.EXPECT().GetByCode(gomock.Any(), "missing").Return(nil, domain.ErrNotFound)

	svc := New(repo, cache, 7)
	if _, err := svc.Resolve(context.Background(), "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestStats_SumsPending(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockLinkRepository(ctrl)
	cache := mocks.NewMockCache(ctrl)

	repo.EXPECT().GetByCode(gomock.Any(), "abc").
		Return(&domain.Link{Code: "abc", Clicks: 10, CreatedAt: time.Now()}, nil)
	cache.EXPECT().PendingClicks(gomock.Any(), "abc").Return(int64(2), nil)

	svc := New(repo, cache, 7)
	link, err := svc.Stats(context.Background(), "abc")
	if err != nil {
		t.Fatal(err)
	}
	if link.Clicks != 12 {
		t.Fatalf("expected 12 clicks (10 db + 2 pending), got %d", link.Clicks)
	}
}

func TestDelete_EvictsCache(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockLinkRepository(ctrl)
	cache := mocks.NewMockCache(ctrl)

	repo.EXPECT().Delete(gomock.Any(), "abc").Return(nil)
	cache.EXPECT().DeleteURL(gomock.Any(), "abc").Return(nil)

	svc := New(repo, cache, 7)
	if err := svc.Delete(context.Background(), "abc"); err != nil {
		t.Fatal(err)
	}
}

func TestDelete_NotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockLinkRepository(ctrl)
	cache := mocks.NewMockCache(ctrl)

	repo.EXPECT().Delete(gomock.Any(), "abc").Return(domain.ErrNotFound)

	svc := New(repo, cache, 7)
	if err := svc.Delete(context.Background(), "abc"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}
