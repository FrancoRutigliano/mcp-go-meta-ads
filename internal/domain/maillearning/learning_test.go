package maillearning

import (
	"errors"
	"math"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

func TestNew(t *testing.T) {
	l, err := New(Subject, OpenRate, "  El nombre en el asunto abre más  ", Emails(3, 4, 3), 12.345, 0.555, now)
	if err != nil {
		t.Fatal(err)
	}
	if l.Statement != "El nombre en el asunto abre más" || len(l.EvidenceEmailIDs) != 2 || l.NTests != 2 ||
		l.EffectPctAvg != 12.35 || l.Confidence != 0.56 || l.Status != Active || !l.LastUpdated.Equal(now) {
		t.Fatalf("lección = %+v", l)
	}

	bad := map[string]func() error{
		"variable":      func() error { _, err := New("color", OpenRate, "x", Emails(1), 1, 0.5, now); return err },
		"métrica":       func() error { _, err := New(Subject, "likes", "x", Emails(1), 1, 0.5, now); return err },
		"enunciado":     func() error { _, err := New(Subject, OpenRate, " ", Emails(1), 1, 0.5, now); return err },
		"evidencia":     func() error { _, err := New(Subject, OpenRate, "x", Evidence{}, 1, 0.5, now); return err },
		"id malo":       func() error { _, err := New(Subject, OpenRate, "x", Emails(0), 1, 0.5, now); return err },
		"confianza":     func() error { _, err := New(Subject, OpenRate, "x", Emails(1), 1, 1.5, now); return err },
		"efecto NaN":    func() error { _, err := New(Subject, OpenRate, "x", Emails(1), math.NaN(), 0.5, now); return err },
		"efecto enorme": func() error { _, err := New(Subject, OpenRate, "x", Emails(1), 1e6, 0.5, now); return err },
		"confianza NaN": func() error { _, err := New(Subject, OpenRate, "x", Emails(1), 1, math.NaN(), now); return err },
		"demasiada evidencia": func() error {
			ids := make([]int64, 501)
			for i := range ids {
				ids[i] = int64(i + 1)
			}
			_, err := New(Subject, OpenRate, "x", Emails(ids...), 1, 0.5, now)
			return err
		},
		"largo": func() error {
			_, err := New(Subject, OpenRate, string(make([]rune, 501)), Emails(1), 1, 0.5, now)
			return err
		},
	}
	for name, f := range bad {
		if err := f(); !errors.Is(err, ErrInvalidLearning) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestAddEvidence_AveragesAndDiscardsAfterTwoContradictions(t *testing.T) {
	l, _ := New(Offer, Sales, "El cupón de 10 % recupera más carritos", Emails(1), 20, 0.5, now)

	l2, err := l.AddEvidence(Emails(2, 1), 10, 0.7, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if l2.NTests != 2 || l2.EffectPctAvg != 15 || l2.Contradictions != 0 || l2.Confidence != 0.7 || len(l.EvidenceEmailIDs) != 1 {
		t.Fatalf("después de 2 = %+v (original %+v)", l2, l)
	}

	l3, _ := l2.AddEvidence(Emails(3), -15, 0.5, now)
	l4, _ := l3.AddEvidence(Emails(4), -15, 0.5, now)
	if l3.Contradictions != 1 || l3.Status != Active || l4.Status != Discarded {
		t.Fatalf("contradicciones = %+v / %+v", l3, l4)
	}
	if _, err := l4.AddEvidence(Emails(5), 1, 0.5, now); !errors.Is(err, ErrInvalidLearning) {
		t.Errorf("descartada: %v", err)
	}
	if _, err := l2.AddEvidence(Emails(1, 2), 1, 0.5, now); !errors.Is(err, ErrInvalidLearning) {
		t.Errorf("evidencia repetida: %v", err)
	}
}

func TestCampaignEvidence(t *testing.T) {
	l, err := New(Subject, Sales, "El nombre en el asunto vende más", Evidence{CampaignIDs: []int64{1, 1}}, 20, 0.6, now)
	if err != nil || l.NTests != 1 || len(l.EvidenceCampaignIDs) != 1 || len(l.EvidenceEmailIDs) != 0 {
		t.Fatalf("lección %+v %v", l, err)
	}
	l2, err := l.AddEvidence(Evidence{EmailIDs: []int64{9}, CampaignIDs: []int64{1, 2}}, 10, 0.7, now)
	if err != nil || l2.NTests != 3 || len(l2.EvidenceCampaignIDs) != 2 || len(l2.EvidenceEmailIDs) != 1 || len(l.EvidenceCampaignIDs) != 1 {
		t.Fatalf("sumada %+v %v", l2, err)
	}
	if _, err := l2.AddEvidence(Evidence{CampaignIDs: []int64{2}}, 1, 0.5, now); !errors.Is(err, ErrInvalidLearning) {
		t.Fatalf("repetida: %v", err)
	}
	if _, err := New(Subject, Sales, "x", Evidence{CampaignIDs: []int64{0}}, 1, 0.5, now); !errors.Is(err, ErrInvalidLearning) {
		t.Fatalf("id malo: %v", err)
	}
}
