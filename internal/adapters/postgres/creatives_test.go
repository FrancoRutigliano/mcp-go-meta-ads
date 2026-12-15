package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/creative"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

func TestCreativeDeletion_OnePendingPerKeyAndConditionalUpdate(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	at := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	d, err := creative.NewDeletion(creative.Object{Key: "final/9/final.mp4", Size: 2048}, "no vendió", at)
	if err != nil {
		t.Fatal(err)
	}

	saved, err := s.CreateCreativeDeletion(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateCreativeDeletion(ctx, d); !errors.Is(err, creative.ErrAlreadyProposed) {
		t.Fatalf("segundo pedido pendiente para el mismo archivo: %v", err)
	}
	got, err := s.GetCreativeDeletion(ctx, saved.ID)
	if err != nil || got.Key != d.Key || got.Size != 2048 || got.Status != creative.StatusPending || !got.ProposedAt.Equal(at) {
		t.Fatalf("ida y vuelta = %+v, %v", got, err)
	}

	if p, ok, err := s.PendingCreativeDeletion(ctx, d.Key); err != nil || !ok || p.ID != saved.ID {
		t.Fatalf("PendingCreativeDeletion = %+v, %v, %v", p, ok, err)
	}
	done := got.WithStatus(creative.StatusDeleted, "")
	done.ApprovedBy, done.ApprovedAt, done.DeletedAt = "totp", &at, &at
	if err := s.UpdateCreativeDeletion(ctx, done, creative.StatusPending); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateCreativeDeletion(ctx, done, creative.StatusPending); !errors.Is(err, registry.ErrConflict) {
		t.Fatalf("segunda actualización desde pending: %v", err)
	}
	if _, ok, _ := s.PendingCreativeDeletion(ctx, d.Key); ok {
		t.Fatal("un pedido resuelto sigue como pendiente")
	}
	if _, err := s.CreateCreativeDeletion(ctx, d); err != nil {
		t.Fatalf("con el anterior resuelto se puede pedir otro: %v", err)
	}
}

func TestCreativeAds_GroupsAdsByKey(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	for _, link := range [][2]string{{"final/1/final.mp4", "a1"}, {"final/1/final.mp4", "a2"}, {"final/1/final.mp4", "a1"}, {"final/2/final.mp4", "b"}} {
		if err := s.LinkCreativeAd(ctx, link[0], link[1]); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.CreativeAds(ctx)
	if err != nil || len(got["final/1/final.mp4"]) != 2 || len(got["final/2/final.mp4"]) != 1 {
		t.Fatalf("CreativeAds = %v, %v", got, err)
	}
}
