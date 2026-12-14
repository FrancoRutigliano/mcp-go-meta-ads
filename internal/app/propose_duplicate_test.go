package app

import (
	"context"
	"errors"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/adapters/memstore"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// otherAdSet es el conjunto destino de una copia de anuncio.
func otherAdSet() domain.AdSet {
	return domain.AdSet{ID: "202", Name: "Hombres 30-55", Status: domain.CampaignActive, CampaignID: "101"}
}

func TestProposeDuplicate_AdToAnotherAdSet(t *testing.T) {
	reader := &fakeReader{ad: adWith(domain.CampaignActive), adSet: otherAdSet()}
	store := memstore.New()

	p, err := NewProposeDuplicate(reader, store).Execute(context.Background(), domain.LevelAd, "301", "202")

	if err != nil {
		t.Fatal(err)
	}
	d := p.Duplicate
	if p.Kind != domain.ProposalDuplicate || p.TargetID() != "301" || p.Level != domain.LevelAd || d == nil {
		t.Fatalf("propuesta = %+v", p)
	}
	if d.DestID != "202" || d.DestName != "Hombres 30-55" || d.SourceParentID != "201" || p.EntityName != "Video sombreros" {
		t.Errorf("copia = %+v", d)
	}
	if _, ok := store.Get(p.ID); !ok {
		t.Error("la propuesta tiene que quedar guardada")
	}
}

func TestProposeDuplicate_AdSetDefaultsToItsCampaign(t *testing.T) {
	reader := &fakeReader{adSet: adSetWith(domain.CampaignActive, daily(3000)), campaign: cboCampaign(domain.CampaignActive)}

	p, err := NewProposeDuplicate(reader, memstore.New()).Execute(context.Background(), domain.LevelAdSet, "201", "")

	if err != nil {
		t.Fatal(err)
	}
	if p.Duplicate.DestID != "101" || p.Duplicate.DestName != "Ventas" || p.EntityName != "Mujeres 25-45" || p.Level != domain.LevelAdSet {
		t.Errorf("propuesta = %+v / %+v", p, p.Duplicate)
	}
}

func TestProposeDuplicate_Rejects(t *testing.T) {
	archivedSet := otherAdSet()
	archivedSet.Status = domain.CampaignArchived
	cases := []struct {
		name   string
		reader *fakeReader
		level  domain.BudgetLevel
		src    string
		dest   string
		want   error
		kind   domain.Kind
	}{
		{"nivel campaña", &fakeReader{}, domain.LevelCampaign, "101", "", nil, domain.KindInvalidInput},
		{"id inválido", &fakeReader{}, domain.LevelAd, "abc", "202", nil, domain.KindInvalidInput},
		{"anuncio sin destino", &fakeReader{}, domain.LevelAd, "301", "", nil, domain.KindInvalidInput},
		{"mismo conjunto", &fakeReader{ad: adWith(domain.CampaignActive), adSet: adSetWith(domain.CampaignActive, nil)},
			domain.LevelAd, "301", "201", domain.ErrSameDestination, domain.KindInvalidInput},
		{"destino archivado", &fakeReader{ad: adWith(domain.CampaignActive), adSet: archivedSet},
			domain.LevelAd, "301", "202", domain.ErrNotEditable, domain.KindInvalidInput},
		{"anuncio archivado", &fakeReader{ad: adWith(domain.CampaignArchived), adSet: otherAdSet()},
			domain.LevelAd, "301", "202", domain.ErrNotEditable, domain.KindInvalidInput},
		{"el destino no es un conjunto", &fakeReader{ad: adWith(domain.CampaignActive), adSet: domain.AdSet{ID: "999"}},
			domain.LevelAd, "301", "202", domain.ErrWrongEntity, domain.KindNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewProposeDuplicate(tc.reader, memstore.New()).Execute(context.Background(), tc.level, tc.src, tc.dest)
			if domain.KindOf(err) != tc.kind || (tc.want != nil && !errors.Is(err, tc.want)) {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestConfirmDuplicate_CopiesAdPausedWithAudienceVariable(t *testing.T) {
	reader := &fakeReader{ad: adWith(domain.CampaignActive), adSet: otherAdSet()}
	store := memstore.New()
	p, err := NewProposeDuplicate(reader, store).Execute(context.Background(), domain.LevelAd, "301", "202")
	if err != nil {
		t.Fatal(err)
	}
	writer, gate := &fakeWriter{copyID: "120000000000010"}, &allowGate{}

	done, err := NewConfirmProposal(store, reader, writer, gate, nil).Execute(context.Background(), p.ID, 9, "franco")

	if err != nil {
		t.Fatal(err)
	}
	c := gate.last
	if c.TargetID != "301" || c.Type != registry.TypeDuplicate || c.MainValue != "202" || c.Cost.Cents != 0 || c.ReducesSpend ||
		len(c.Variables) != 1 || c.Variables[0] != registry.VariableAudience {
		t.Errorf("cambio para los frenos = %+v", c)
	}
	if writer.gotCopy != "ad:301->202" || done.ResultID != "120000000000010" {
		t.Errorf("copia = %q, resultado = %q", writer.gotCopy, done.ResultID)
	}
}

func TestConfirmDuplicate_CopiesAdSetWithBudgetVariable(t *testing.T) {
	reader := &fakeReader{adSet: adSetWith(domain.CampaignActive, daily(3000)), campaign: cboCampaign(domain.CampaignActive)}
	store := memstore.New()
	p, err := NewProposeDuplicate(reader, store).Execute(context.Background(), domain.LevelAdSet, "201", "")
	if err != nil {
		t.Fatal(err)
	}
	writer, gate := &fakeWriter{copyID: "120000000000020"}, &allowGate{}

	if _, err := NewConfirmProposal(store, reader, writer, gate, nil).Execute(context.Background(), p.ID, 9, "franco"); err != nil {
		t.Fatal(err)
	}
	if c := gate.last; c.MainValue != "101" || c.Variables[0] != registry.VariableBudget {
		t.Errorf("cambio para los frenos = %+v", c)
	}
	if writer.gotCopy != "adset:201->101" {
		t.Errorf("copia = %q", writer.gotCopy)
	}
}

func TestConfirmDuplicate_RefusesWhenDestinationWasArchived(t *testing.T) {
	reader := &fakeReader{ad: adWith(domain.CampaignActive), adSet: otherAdSet()}
	store := memstore.New()
	p, err := NewProposeDuplicate(reader, store).Execute(context.Background(), domain.LevelAd, "301", "202")
	if err != nil {
		t.Fatal(err)
	}
	reader.adSet.Status = domain.CampaignArchived
	writer, gate := &fakeWriter{copyID: "120000000000010"}, &allowGate{}

	_, err = NewConfirmProposal(store, reader, writer, gate, nil).Execute(context.Background(), p.ID, 9, "franco")

	if !errors.Is(err, domain.ErrNotEditable) || writer.gotCopy != "" {
		t.Errorf("err = %v, copia = %q", err, writer.gotCopy)
	}
}

// TestConfirmDuplicate_Failures cubre lo que pasa con la reserva de gasto
// cuando la copia no sale: si seguro no se escribió se libera; si no se sabe,
// se conserva y el error avisa que hay que revisar en Meta antes de reintentar.
func TestConfirmDuplicate_Failures(t *testing.T) {
	cases := []struct {
		name        string
		arrange     func(r *fakeReader, w *fakeWriter)
		want        error
		wantCopy    bool
		wantRelease int
	}{
		{"el anuncio cambió de conjunto", func(r *fakeReader, _ *fakeWriter) { r.ad.AdSetID = "203" },
			domain.ErrDuplicateDrifted, false, 1},
		{"falla la relectura", func(r *fakeReader, _ *fakeWriter) {
			r.err = domain.NewError(domain.KindUpstream, "meta.GetAd", errors.New("timeout"))
		}, nil, false, 1},
		{"Meta no contesta al copiar", func(_ *fakeReader, w *fakeWriter) {
			w.err = domain.NewError(domain.KindUpstream, "meta.CopyAd", errors.New("timeout"))
		}, domain.ErrCopyUncertain, true, 0},
		{"Meta rechaza la copia", func(_ *fakeReader, w *fakeWriter) {
			w.err = domain.NewError(domain.KindInvalidInput, "meta.CopyAd", errors.New("rechazada"))
		}, nil, true, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reader := &fakeReader{ad: adWith(domain.CampaignActive), adSet: otherAdSet()}
			store := memstore.New()
			p, err := NewProposeDuplicate(reader, store).Execute(context.Background(), domain.LevelAd, "301", "202")
			if err != nil {
				t.Fatal(err)
			}
			writer, gate := &fakeWriter{copyID: "120000000000010"}, &allowGate{}
			tc.arrange(reader, writer)

			_, err = NewConfirmProposal(store, reader, writer, gate, nil).Execute(context.Background(), p.ID, 9, "franco")

			if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) {
				t.Fatalf("err = %v, quería %v", err, tc.want)
			}
			if tc.want == nil && errors.Is(err, domain.ErrCopyUncertain) {
				t.Errorf("un error que seguro no escribió no puede decir que la copia es incierta: %v", err)
			}
			if (writer.gotCopy != "") != tc.wantCopy {
				t.Errorf("copia = %q, quería intento de copia = %v", writer.gotCopy, tc.wantCopy)
			}
			if gate.released != tc.wantRelease {
				t.Errorf("reservas liberadas = %d, quería %d", gate.released, tc.wantRelease)
			}
		})
	}
}
