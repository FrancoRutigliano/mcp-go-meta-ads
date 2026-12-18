package mailquotaapp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
)

var (
	art = time.FixedZone("ART", -3*3600)
	now = time.Date(2026, 12, 19, 10, 0, 0, 0, art)
)

type fakeStore struct {
	saved  []mailquota.Settings
	usage  mailquota.Usage
	window mailquota.Window
}

func (f *fakeStore) MailQuotaSettings(context.Context) (mailquota.Settings, bool, error) {
	if len(f.saved) == 0 {
		return mailquota.Settings{}, false, nil
	}
	return f.saved[len(f.saved)-1], true, nil
}

func (f *fakeStore) SaveMailQuotaSettings(_ context.Context, s mailquota.Settings) (mailquota.Settings, error) {
	f.saved = append(f.saved, s)
	return s, nil
}

func (f *fakeStore) SeedMailQuotaSettings(ctx context.Context, s mailquota.Settings) (mailquota.Settings, error) {
	if len(f.saved) == 0 {
		f.saved = append(f.saved, s)
	}
	got, _, err := f.MailQuotaSettings(ctx)
	return got, err
}

func (f *fakeStore) MailQuotaUsage(_ context.Context, w mailquota.Window) (mailquota.Usage, error) {
	f.window = w
	return f.usage, nil
}

type fakeVerifier struct {
	identity string
	err      error
	got      []registryapp.ApprovalRequest
}

func (f *fakeVerifier) Verify(_ context.Context, r registryapp.ApprovalRequest) (string, error) {
	f.got = append(f.got, r)
	return f.identity, f.err
}

func newService(store *fakeStore, v *fakeVerifier) *Service {
	return New(store, v, art, func() time.Time { return now })
}

func initial() mailquota.Settings {
	return mailquota.Defaults(mailquota.InitialCaps{Recovery: 100, Purchase: 30, Campaign: 90})
}

// weekend es la configuración del primer caso: Resend Pro, 1.500 de campaña.
func weekend() mailquota.Settings {
	s := mailquota.Settings{PlanMonthly: 50000, DailyTotal: 1700}
	s = s.WithLimit(mailquota.KindRecovery, mailquota.Limit{Reserve: 100, Cap: 150})
	s = s.WithLimit(mailquota.KindPurchase, mailquota.Limit{Reserve: 30, Cap: 50})
	s = s.WithLimit(mailquota.KindCampaign, mailquota.Limit{Cap: 1500})
	return s.WithLimit(mailquota.KindTest, mailquota.Limit{Cap: 20})
}

func TestSeedKeepsExistingSettings(t *testing.T) {
	store := &fakeStore{saved: []mailquota.Settings{weekend()}}
	got, err := newService(store, &fakeVerifier{}).Seed(context.Background(), initial())
	if err != nil {
		t.Fatal(err)
	}
	if got.DailyTotal != 1700 || len(store.saved) != 1 {
		t.Fatalf("el arranque pisó la configuración de Franco: %+v", got)
	}
}

func TestSeedSavesInitialWithTime(t *testing.T) {
	store := &fakeStore{}
	got, err := newService(store, &fakeVerifier{}).Seed(context.Background(), initial())
	if err != nil {
		t.Fatal(err)
	}
	if !got.SetAt.Equal(now) || got.Limits[mailquota.KindCampaign].Cap != 90 {
		t.Fatalf("configuración inicial mal guardada: %+v", got)
	}
}

func TestSeedRejectsInvalidInitial(t *testing.T) {
	bad := initial()
	bad.DailyTotal = 0
	if _, err := newService(&fakeStore{}, &fakeVerifier{}).Seed(context.Background(), bad); !errors.Is(err, mailquota.ErrInvalidSettings) {
		t.Fatalf("quería ErrInvalidSettings, salió %v", err)
	}
}

func TestUpdateChecksBeforeSpendingTheCode(t *testing.T) {
	store := &fakeStore{saved: []mailquota.Settings{initial()}}
	v := &fakeVerifier{identity: "franco"}
	bad := weekend()
	bad.PlanDaily = 100 // el total de 1.700 no entra en un plan de 100 por día
	_, err := newService(store, v).Update(context.Background(), bad, "123456")
	if domain.KindOf(err) != domain.KindInvalidInput || !errors.Is(err, mailquota.ErrInvalidSettings) {
		t.Fatalf("quería un error de datos, salió %v", err)
	}
	if len(v.got) != 0 {
		t.Fatal("se gastó el código en una configuración que no sirve")
	}
}

func TestUpdateSavesWithVerifiedIdentity(t *testing.T) {
	store := &fakeStore{saved: []mailquota.Settings{initial()}}
	v := &fakeVerifier{identity: "franco (código)"}
	got, err := newService(store, v).Update(context.Background(), weekend(), "123456")
	if err != nil {
		t.Fatal(err)
	}
	if len(v.got) != 1 || v.got[0].Action != ActionSetMailQuota || v.got[0].Proof != "123456" {
		t.Fatalf("verificación mal pedida: %+v", v.got)
	}
	if got.SetBy != "franco (código)" || !got.SetAt.Equal(now) || len(store.saved) != 2 {
		t.Fatalf("no se guardó como la nueva: %+v", got)
	}
}

func TestUpdateRejectedCodeSavesNothing(t *testing.T) {
	store := &fakeStore{saved: []mailquota.Settings{initial()}}
	v := &fakeVerifier{err: registryapp.ErrApprovalUnverified}
	if _, err := newService(store, v).Update(context.Background(), weekend(), "000000"); !errors.Is(err, registryapp.ErrApprovalUnverified) {
		t.Fatalf("quería el error del código, salió %v", err)
	}
	if len(store.saved) != 1 {
		t.Fatal("se guardó sin código válido")
	}
	v = &fakeVerifier{} // identidad vacía: tampoco
	if _, err := newService(store, v).Update(context.Background(), weekend(), "000000"); !errors.Is(err, registryapp.ErrApprovalUnverified) {
		t.Fatalf("identidad vacía: %v", err)
	}
}

func TestKindAndStatusCountInAccountTimezone(t *testing.T) {
	store := &fakeStore{saved: []mailquota.Settings{weekend()}, usage: mailquota.Usage{
		Day: map[mailquota.Kind]int{mailquota.KindCampaign: 1000, mailquota.KindRecovery: 5}, Month: 3000}}
	s := newService(store, &fakeVerifier{})
	k, err := s.Kind(context.Background(), mailquota.KindCampaign)
	if err != nil {
		t.Fatal(err)
	}
	if k.Free != 500 || k.Used != 1000 || k.Cap != 1500 {
		t.Fatalf("campaña = %+v, quería 500 libres de 1500", k)
	}
	if want := time.Date(2026, 12, 19, 0, 0, 0, 0, art); !store.window.Day.Equal(want) {
		t.Fatalf("día contado desde %v, quería %v", store.window.Day, want)
	}
	st, err := s.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Report.MonthFree != 47000 || st.Settings.PlanMonthly != 50000 {
		t.Fatalf("estado mal: %+v", st)
	}
}

func TestWithoutSettingsFailsClosed(t *testing.T) {
	s := newService(&fakeStore{}, &fakeVerifier{})
	if _, err := s.Kind(context.Background(), mailquota.KindRecovery); err == nil {
		t.Fatal("sin configuración no puede haber cupo")
	}
}

func TestGate(t *testing.T) {
	s := newService(&fakeStore{}, &fakeVerifier{})
	g := s.Gate(mailquota.KindTest, 3)
	if g.Kind != mailquota.KindTest || g.Mails != 3 || !g.Window.Day.Equal(time.Date(2026, 12, 19, 0, 0, 0, 0, art)) {
		t.Fatalf("gate mal armado: %+v", g)
	}
}
