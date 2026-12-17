package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

func TestMailCampaignTests_ReserveFinishAndLatest(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	c := newMailCampaign(t, s)
	since := custNow.Add(-time.Hour)
	reserve := func(fp string, mails, dailyCap int) (mailcampaign.TestMail, bool) {
		got, ok, err := s.ReserveCampaignTest(ctx, mailcampaign.TestMail{CampaignID: c.ID, Fingerprint: fp, Mails: mails,
			Status: mailcampaign.TestSending, CreatedAt: custNow}, since, dailyCap)
		if err != nil {
			t.Fatal(err)
		}
		return got, ok
	}

	if _, _, err := s.LatestCampaignTest(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	first, ok := reserve("vieja", 2, 3)
	if !ok || first.ID == 0 {
		t.Fatal("2 mails entran en un tope de 3")
	}
	if _, ok := reserve("otra", 2, 3); ok {
		t.Fatal("2 + 2 no entran en un tope de 3")
	}
	if _, found, _ := s.LatestCampaignTest(ctx, c.ID); found {
		t.Fatal("una prueba que sigue saliendo no habilita nada")
	}
	if err := s.FinishCampaignTest(ctx, first.Finished(mailcampaign.TestSent, 2, "")); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishCampaignTest(ctx, first.Finished(mailcampaign.TestFailed, 2, "")); !errors.Is(err, registry.ErrConflict) {
		t.Fatalf("terminar dos veces: %v", err)
	}
	second, ok := reserve("nueva", 1, 10)
	if !ok {
		t.Fatal("entra")
	}
	if err := s.FinishCampaignTest(ctx, second.Finished(mailcampaign.TestFailed, 1, "Resend rechazó")); err != nil {
		t.Fatal(err)
	}
	last, found, err := s.LatestCampaignTest(ctx, c.ID)
	if err != nil || !found || last.Fingerprint != "vieja" || last.Status != mailcampaign.TestSent || last.Mails != 2 {
		t.Fatalf("la última que salió entera es la primera: %+v %v %v", last, found, err)
	}
	if n, _ := s.CountCampaignAttemptsSince(ctx, since); n != 3 {
		t.Fatalf("las pruebas cuentan para el tope, también la fallida: %d", n)
	}
}

func TestMailCampaignTests_CountForTheClaimCap(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	c := startedCampaign(t, s, 6)
	since := custNow.Add(-time.Hour)
	if _, ok, err := s.ReserveCampaignTest(ctx, mailcampaign.TestMail{CampaignID: c.ID, Fingerprint: "x", Mails: 2,
		Status: mailcampaign.TestSending, CreatedAt: custNow}, since, 3); err != nil || !ok {
		t.Fatalf("reservar: %v %v", ok, err)
	}
	claim := func() bool {
		_, ok, err := s.ClaimCampaignRecipient(ctx, mailcampaign.Claim{CampaignID: c.ID, Label: "A", At: custNow,
			Since: since, VersionQuota: 10, DailyCap: 3})
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !claim() || claim() {
		t.Fatal("con 2 mails de prueba, en un tope de 3 queda lugar para uno solo")
	}
}
