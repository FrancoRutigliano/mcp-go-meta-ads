package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/adapters/memstore"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

func adCopyWith(status domain.CampaignStatus, creativeID string, editable bool) domain.AdCopy {
	return domain.AdCopy{Ad: adWith(status), CreativeID: creativeID,
		PrimaryTexts: []string{"Texto viejo"}, Headlines: []string{"Título viejo"}, TextEditable: editable}
}

var newCopy = domain.CopyChange{PrimaryText: " Texto nuevo ", Headline: "Más Hats"}

func TestProposeCopyChange_SavesDraftWithCurrentCreative(t *testing.T) {
	reader := &fakeReader{adCopy: adCopyWith(domain.CampaignActive, "555", true)}
	store := memstore.New()

	p, err := NewProposeCopyChange(reader, store).Execute(context.Background(), "301", newCopy)

	if err != nil {
		t.Fatal(err)
	}
	d := p.CopyChange
	if p.Kind != domain.ProposalCopyChange || p.TargetID() != "301" || p.Level != domain.LevelAd || d == nil {
		t.Fatalf("propuesta = %+v", p)
	}
	if d.CreativeID != "555" || d.Change.PrimaryText != "Texto nuevo" || p.EntityName != "Video sombreros" || p.CampaignID != "101" {
		t.Errorf("borrador = %+v", d)
	}
	if p.Before != "Texto viejo" || p.After != "Texto nuevo" {
		t.Errorf("antes/después = %q / %q", p.Before, p.After)
	}
	if _, ok := store.Get(p.ID); !ok {
		t.Error("la propuesta tiene que quedar guardada")
	}
}

func TestProposeCopyChange_Rejects(t *testing.T) {
	cases := []struct {
		name   string
		reader *fakeReader
		adID   string
		change domain.CopyChange
		want   error
	}{
		{"texto vacío", &fakeReader{adCopy: adCopyWith(domain.CampaignActive, "555", true)}, "301", domain.CopyChange{}, domain.ErrInvalidCopyChange},
		{"publicación", &fakeReader{adCopy: adCopyWith(domain.CampaignActive, "555", false)}, "301", newCopy, domain.ErrCopyNotEditable},
		{"archivado", &fakeReader{adCopy: adCopyWith(domain.CampaignArchived, "555", true)}, "301", newCopy, domain.ErrNotEditable},
		{"mismo texto", &fakeReader{adCopy: adCopyWith(domain.CampaignActive, "555", true)}, "301",
			domain.CopyChange{PrimaryText: "Texto viejo", Headline: "Título viejo"}, domain.ErrCopyUnchanged},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewProposeCopyChange(tc.reader, memstore.New()).Execute(context.Background(), tc.adID, tc.change)

			if !errors.Is(err, tc.want) || domain.KindOf(err) != domain.KindInvalidInput {
				t.Fatalf("err = %v (kind %s), want %v", err, domain.KindOf(err), tc.want)
			}
		})
	}
	if _, err := NewProposeCopyChange(&fakeReader{}, memstore.New()).Execute(context.Background(), "abc", newCopy); domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("id inválido: %v", err)
	}
}

func proposeCopy(t *testing.T, reader *fakeReader) (*memstore.Store, domain.Proposal) {
	t.Helper()
	store := memstore.New()
	p, err := NewProposeCopyChange(reader, store).Execute(context.Background(), "301", newCopy)
	if err != nil {
		t.Fatal(err)
	}
	return store, p
}

func TestConfirmCopyChange_UpdatesTextWithCopyVariable(t *testing.T) {
	reader := &fakeReader{adCopy: adCopyWith(domain.CampaignActive, "555", true)}
	store, p := proposeCopy(t, reader)
	writer, gate := &fakeWriter{creativeID: "120000000000500"}, &allowGate{}

	done, err := NewConfirmProposal(store, reader, writer, gate, nil).Execute(context.Background(), p.ID, 9, "franco")

	if err != nil {
		t.Fatal(err)
	}
	c := gate.last
	if c.TargetID != "301" || c.Type != registry.TypeCopyChange || c.MainValue != `{"primary_text":"Texto nuevo","headline":"Más Hats"}` ||
		c.Cost.Cents != 0 || len(c.Variables) != 1 || c.Variables[0] != registry.VariableCopy {
		t.Errorf("cambio para los frenos = %+v", c)
	}
	if writer.gotID != "301" || writer.gotCopyChange.PrimaryText != "Texto nuevo" || done.ResultID != "120000000000500" {
		t.Errorf("escritura = %q %+v, resultado %q", writer.gotID, writer.gotCopyChange, done.ResultID)
	}
}

func TestConfirmCopyChange_CreativeChangedDoesNotWrite(t *testing.T) {
	reader := &fakeReader{adCopy: adCopyWith(domain.CampaignActive, "555", true)}
	store, p := proposeCopy(t, reader)
	reader.adCopy.CreativeID = "999"
	writer, gate := &fakeWriter{}, &allowGate{}

	_, err := NewConfirmProposal(store, reader, writer, gate, nil).Execute(context.Background(), p.ID, 9, "franco")

	if !errors.Is(err, domain.ErrCopyDrifted) || writer.calls != 0 {
		t.Fatalf("err = %v, llamadas %d", err, writer.calls)
	}
	if gate.released != 1 {
		t.Errorf("no se escribió nada: la reserva se libera (liberadas %d)", gate.released)
	}
}

func TestConfirmCopyChange_RealGuardsCheckApprovedText(t *testing.T) {
	for _, tc := range []struct {
		name     string
		approved string
		wantErr  error
	}{
		{"lo mismo", `{"headline":"Más Hats","primary_text":"Texto nuevo"}`, nil},
		{"otro texto", `{"primary_text":"Otro texto","headline":"Más Hats"}`, registry.ErrChangeMismatch},
		{"sin título", `{"primary_text":"Texto nuevo"}`, registry.ErrChangeMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := &fakeReader{adCopy: adCopyWith(domain.CampaignActive, "555", true)}
			e := newGateEnv(t, reader)
			e.writer.creativeID = "120000000000500"
			p, err := NewProposeCopyChange(reader, e.props).Execute(context.Background(), "301", newCopy)
			if err != nil {
				t.Fatal(err)
			}
			zero := domain.Money{}
			rec, err := registry.NewRecommendation(registry.NewRecommendationInput{
				TargetType: registry.TargetAd, TargetID: "301", Type: registry.TypeCopyChange,
				Variable: registry.VariableCopy, MainValue: tc.approved, Hypothesis: "h", ExpectedEffect: "e",
				Baseline: registry.Metrics{}, CostEstimate: &zero,
			}, gateNow)
			if err != nil {
				t.Fatal(err)
			}
			saved, _ := e.reg.CreateRecommendation(context.Background(), rec)
			ok, _ := saved.Approve("franco", gateNow.Add(-time.Hour))
			if err := e.reg.UpdateRecommendationStatus(context.Background(), ok, registry.StatusProposed); err != nil {
				t.Fatal(err)
			}

			_, err = e.uc.Execute(context.Background(), p.ID, saved.ID, "franco")

			if tc.wantErr == nil && err != nil {
				t.Fatalf("aprobada: %v", err)
			}
			if tc.wantErr != nil && (!errors.Is(err, tc.wantErr) || e.writer.calls != 0) {
				t.Fatalf("err = %v, llamadas %d", err, e.writer.calls)
			}
		})
	}
}
