package postgres

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/maillearning"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

func TestMailLearnings_RoundTripConflictAndEvidenceCheck(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	at := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

	sentEmail, err := s.CreateRecoveryEmail(ctx, pendingEmail(21, at))
	if err != nil {
		t.Fatal(err)
	}
	sent := sentEmail.WithStatus(recovery.StatusSent, "")
	sent.AttemptedAt, sent.SentAt, sent.ProviderID = &at, &at, "re_21"
	if err := s.UpdateRecoveryEmail(ctx, sent, recovery.StatusPending); err != nil {
		t.Fatal(err)
	}
	pending, err := s.CreateRecoveryEmail(ctx, pendingEmail(22, at))
	if err != nil {
		t.Fatal(err)
	}
	if missing, err := s.UnsentEmails(ctx, []int64{pending.ID, sentEmail.ID, 9999}); err != nil || !slices.Equal(missing, []int64{pending.ID, 9999}) {
		t.Fatalf("sin salir = %v, %v", missing, err)
	}

	l, _ := maillearning.New(maillearning.Subject, maillearning.OpenRate, "El nombre en el asunto abre más", maillearning.Emails(sentEmail.ID), 12.5, 0.6, at)
	created, err := s.CreateMailLearning(ctx, l)
	if err != nil || created.ID == 0 || created.EffectPctAvg != 12.5 || !slices.Equal(created.EvidenceEmailIDs, []int64{sentEmail.ID}) {
		t.Fatalf("creada = %+v, %v", created, err)
	}

	more, _ := created.AddEvidence(maillearning.Evidence{EmailIDs: []int64{sentEmail.ID + 100}, CampaignIDs: []int64{7}}, 7.5, 0.7, at)
	if err := s.UpdateMailLearning(ctx, more, created.NTests); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateMailLearning(ctx, more, created.NTests); !errors.Is(err, registry.ErrConflict) {
		t.Fatalf("actualizar desde una versión vieja: %v", err)
	}
	got, err := s.GetMailLearning(ctx, created.ID)
	if err != nil || got.NTests != 3 || got.EffectPctAvg != 9.17 || got.Confidence != 0.7 || !slices.Equal(got.EvidenceCampaignIDs, []int64{7}) {
		t.Fatalf("leída = %+v, %v", got, err)
	}

	if list, err := s.ListMailLearnings(ctx, maillearning.Subject, "", 0.5); err != nil || len(list) != 1 {
		t.Fatalf("lista = %+v, %v", list, err)
	}
	if list, _ := s.ListMailLearnings(ctx, maillearning.Offer, "", 0); len(list) != 0 {
		t.Fatalf("otra variable = %+v", list)
	}
	if list, _ := s.ListMailLearnings(ctx, "", maillearning.Sales, 0); len(list) != 0 {
		t.Fatalf("otra métrica = %+v", list)
	}
	if list, _ := s.ListMailLearnings(ctx, "", "", 0.9); len(list) != 0 {
		t.Fatalf("confianza mínima = %+v", list)
	}
}
