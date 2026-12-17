package mailresults

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailevent"
)

type fakeStore struct {
	saved      map[string]bool
	recipients map[string]string
	unsub      []string
	failOn     string
	unsubFails int
	since      time.Time
	limit      int
	results    []mailevent.Result
}

func (f *fakeStore) SaveMailEvent(_ context.Context, e mailevent.Event) (bool, error) {
	if e.ID == f.failOn {
		return false, errors.New("base caída")
	}
	if f.saved == nil {
		f.saved = map[string]bool{}
	}
	if f.saved[e.ID] {
		return false, nil
	}
	f.saved[e.ID] = true
	return true, nil
}

func (f *fakeStore) RecipientOf(_ context.Context, emailID string) (string, bool, error) {
	to, ok := f.recipients[emailID]
	return to, ok, nil
}

func (f *fakeStore) MailResults(_ context.Context, since time.Time, _ mailevent.MailKind, limit int) ([]mailevent.Result, error) {
	f.since, f.limit = since, limit
	return f.results, nil
}

func (f *fakeStore) Unsubscribe(_ context.Context, address string, _ time.Time) error {
	if f.unsubFails > 0 {
		f.unsubFails--
		return errors.New("base caída")
	}
	f.unsub = append(f.unsub, address)
	return nil
}

var now = time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)

func newService(f *fakeStore) *Service {
	return New(f, f, func() time.Time { return now })
}

func TestRecord_ComplaintUnsubscribesOurRecipient(t *testing.T) {
	f := &fakeStore{recipients: map[string]string{"re_1": " Ana@Example.com "}}
	e := mailevent.Event{ID: "a", EmailID: "re_1", Kind: mailevent.Complained, At: now}

	if err := newService(f).Record(context.Background(), e); err != nil {
		t.Fatal(err)
	}

	if len(f.unsub) != 1 || f.unsub[0] != "ana@example.com" {
		t.Fatalf("bajas = %v", f.unsub)
	}
}

// Si la baja falla, Resend reintenta el mismo aviso (ya guardado) y la baja
// tiene que salir igual.
func TestRecord_RetryAfterFailedUnsubscribeStillUnsubscribes(t *testing.T) {
	f := &fakeStore{recipients: map[string]string{"re_1": "ana@example.com"}, unsubFails: 1}
	s := newService(f)
	e := mailevent.Event{ID: "a", EmailID: "re_1", Kind: mailevent.Bounced, BounceType: "Permanent", At: now}

	if err := s.Record(context.Background(), e); err == nil {
		t.Fatal("la baja falló: tiene que devolver error para que Resend reintente")
	}
	if err := s.Record(context.Background(), e); err != nil {
		t.Fatal(err)
	}

	if len(f.unsub) != 1 {
		t.Fatalf("bajas = %v", f.unsub)
	}
}

func TestRecord_NoUnsubscribe(t *testing.T) {
	f := &fakeStore{recipients: map[string]string{"re_1": "ana@example.com"}}
	s := newService(f)
	for _, e := range []mailevent.Event{
		{ID: "b", EmailID: "re_1", Kind: mailevent.Opened, At: now},
		{ID: "c", EmailID: "re_1", Kind: mailevent.Bounced, BounceType: "Temporary", At: now},
		{ID: "d", EmailID: "re_ajeno", Kind: mailevent.Complained, At: now},
	} {
		if err := s.Record(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.unsub) != 0 || len(f.saved) != 3 {
		t.Fatalf("bajas = %v, guardados = %v", f.unsub, f.saved)
	}
}

func TestRecord_InvalidAndStoreErrors(t *testing.T) {
	f := &fakeStore{failOn: "x"}
	s := newService(f)
	if err := s.Record(context.Background(), mailevent.Event{ID: "y"}); domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("inválido: %v", err)
	}
	if err := s.Record(context.Background(), mailevent.Event{ID: "x", EmailID: "re", Kind: mailevent.Opened, At: now}); err == nil {
		t.Error("la base caída tiene que devolver error para que Resend reintente")
	}
}

func TestResults_DaysAndLimit(t *testing.T) {
	f := &fakeStore{results: []mailevent.Result{{MailID: 1}}}
	s := newService(f)

	got, err := s.Results(context.Background(), 0, "")
	if err != nil || len(got) != 1 || !f.since.Equal(now.AddDate(0, 0, -DefaultDays)) || f.limit != MaxResults {
		t.Fatalf("defecto: %v %v %v %v", got, err, f.since, f.limit)
	}
	if _, err := s.Results(context.Background(), MaxDays+1, ""); domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("más de %d días: %v", MaxDays, err)
	}
	if _, err := s.Results(context.Background(), -1, ""); domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("negativo: %v", err)
	}
}
