package maillearnings

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/maillearning"
)

type fakeStore struct {
	byID   map[int64]maillearning.Learning
	unsent map[int64]bool
	next   int64
	listed [3]any
}

func newFake() *fakeStore {
	return &fakeStore{byID: map[int64]maillearning.Learning{}, unsent: map[int64]bool{}}
}

func (f *fakeStore) CreateMailLearning(_ context.Context, l maillearning.Learning) (maillearning.Learning, error) {
	f.next++
	l.ID = f.next
	f.byID[l.ID] = l
	return l, nil
}

func (f *fakeStore) GetMailLearning(_ context.Context, id int64) (maillearning.Learning, error) {
	l, ok := f.byID[id]
	if !ok {
		return maillearning.Learning{}, domain.NewError(domain.KindNotFound, "fake", errors.New("no existe"))
	}
	return l, nil
}

func (f *fakeStore) UpdateMailLearning(_ context.Context, l maillearning.Learning, _ int) error {
	f.byID[l.ID] = l
	return nil
}

func (f *fakeStore) ListMailLearnings(_ context.Context, v maillearning.Variable, m maillearning.Metric, min float64) ([]maillearning.Learning, error) {
	f.listed = [3]any{v, m, min}
	return nil, nil
}

func (f *fakeStore) UnsentEmails(_ context.Context, ids []int64) ([]int64, error) {
	var out []int64
	for _, id := range ids {
		if f.unsent[id] {
			out = append(out, id)
		}
	}
	return out, nil
}

func (f *fakeStore) UnsentCampaigns(_ context.Context, ids []int64) ([]int64, error) {
	var out []int64
	for _, id := range ids {
		if f.unsent[-id] { // las campañas sin mails van con id negativo en unsent
			out = append(out, id)
		}
	}
	return out, nil
}

var now = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

func TestUpsert_CampaignEvidence(t *testing.T) {
	f := newFake()
	f.unsent[-5] = true
	s := New(f, func() time.Time { return now })
	l, err := s.Upsert(context.Background(), Input{Variable: maillearning.Subject, Metric: maillearning.Sales,
		Statement: "El nombre vende más", EvidenceCampaignIDs: []int64{4}, EffectPct: 30, Confidence: 0.6})
	if err != nil || l.NTests != 1 || l.EvidenceCampaignIDs[0] != 4 {
		t.Fatalf("lección %+v %v", l, err)
	}
	_, err = s.Upsert(context.Background(), Input{ID: l.ID, EvidenceCampaignIDs: []int64{5}, EffectPct: 1, Confidence: 0.5})
	if domain.KindOf(err) != domain.KindInvalidInput || !strings.Contains(err.Error(), "campañas") {
		t.Fatalf("campaña sin mails: %v", err)
	}
}

func TestUpsert_CreatesThenAddsEvidence(t *testing.T) {
	f := newFake()
	s := New(f, func() time.Time { return now })

	l, err := s.Upsert(context.Background(), Input{Variable: maillearning.Subject, Metric: maillearning.OpenRate,
		Statement: "El nombre en el asunto abre más", EvidenceEmailIDs: []int64{3}, EffectPct: 12, Confidence: 0.6})
	if err != nil || l.ID != 1 || l.NTests != 1 {
		t.Fatalf("crear = %+v, %v", l, err)
	}

	l, err = s.Upsert(context.Background(), Input{ID: 1, EvidenceEmailIDs: []int64{4}, EffectPct: 8, Confidence: 0.7})
	if err != nil || l.NTests != 2 || l.EffectPctAvg != 10 || f.byID[1].NTests != 2 {
		t.Fatalf("sumar = %+v, %v", l, err)
	}
}

// La evidencia tiene que ser de mails que salieron: Duet no puede inventarla.
func TestUpsert_RejectsEvidenceFromUnsentEmails(t *testing.T) {
	f := newFake()
	f.unsent[9] = true
	s := New(f, func() time.Time { return now })

	_, err := s.Upsert(context.Background(), Input{Variable: maillearning.Offer, Metric: maillearning.Sales,
		Statement: "x", EvidenceEmailIDs: []int64{3, 9}, EffectPct: 1, Confidence: 0.5})

	if domain.KindOf(err) != domain.KindInvalidInput || !strings.Contains(err.Error(), "9") || len(f.byID) != 0 {
		t.Fatalf("err = %v, guardadas = %d", err, len(f.byID))
	}
}

func TestUpsert_InvalidIsInvalidInput(t *testing.T) {
	s := New(newFake(), func() time.Time { return now })
	_, err := s.Upsert(context.Background(), Input{Variable: "color", Metric: maillearning.Sales, Statement: "x", EvidenceEmailIDs: []int64{1}, Confidence: 0.5})
	if domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("err = %v", err)
	}
	if _, err := s.Upsert(context.Background(), Input{ID: 77, EvidenceEmailIDs: []int64{1}, Confidence: 0.5}); domain.KindOf(err) != domain.KindNotFound {
		t.Fatalf("lección inexistente: %v", err)
	}
}

func TestList_ValidatesFilters(t *testing.T) {
	f := newFake()
	s := New(f, func() time.Time { return now })
	if _, err := s.List(context.Background(), maillearning.Subject, maillearning.OpenRate, 0.5); err != nil || f.listed[0] != maillearning.Subject {
		t.Fatalf("lista = %v %v", err, f.listed)
	}
	for _, bad := range []func() error{
		func() error { _, err := s.List(context.Background(), "color", "", 0); return err },
		func() error { _, err := s.List(context.Background(), "", "likes", 0); return err },
		func() error { _, err := s.List(context.Background(), "", "", 2); return err },
	} {
		if err := bad(); domain.KindOf(err) != domain.KindInvalidInput {
			t.Errorf("err = %v", err)
		}
	}
}
