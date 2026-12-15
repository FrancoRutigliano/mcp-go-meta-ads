package app

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/adapters/memstore"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

type fakeWriter struct {
	calls        int
	gotID        string
	gotStatus    domain.CampaignStatus
	gotBudget    domain.Budget
	gotLevel     domain.BudgetLevel
	gotAudience  domain.NewAudience
	gotTargeting domain.Targeting
	copyID       string
	copySetID    string
	gotCopy      string
	copies       []string
	copyErrAt    int // si > 0, la copia número copyErrAt falla con err
	err          error
	onCall       func()

	campaignID      string
	adSetID         string
	adSetErr        error // falla sólo la creación del conjunto
	gotCampaignName string
	gotAdSet        domain.NewAdSet

	creativeID    string
	gotCopyChange domain.CopyChange

	// Anuncio nuevo.
	uploads     []string // nombres de las imágenes subidas
	videoURLs   []string
	videoStates []string // lo que devuelve VideoStatus, en orden; vacío = ready
	newAdID     string
	gotNewAd    domain.NewAd
	createAdErr error
}

func (w *fakeWriter) UploadAdImage(_ context.Context, name string, data []byte) (string, error) {
	w.calls++
	w.uploads = append(w.uploads, name)
	if w.err != nil {
		return "", w.err
	}
	return "hash-" + name, nil
}

func (w *fakeWriter) UploadAdVideo(_ context.Context, name, fileURL string) (string, error) {
	w.calls++
	w.videoURLs = append(w.videoURLs, fileURL)
	if w.err != nil {
		return "", w.err
	}
	return "990000000000001", nil
}

func (w *fakeWriter) VideoStatus(context.Context, string) (string, error) {
	if len(w.videoStates) == 0 {
		return "ready", nil
	}
	st := w.videoStates[0]
	w.videoStates = w.videoStates[1:]
	return st, nil
}

func (w *fakeWriter) CreateAd(_ context.Context, ad domain.NewAd) (string, error) {
	w.calls++
	w.gotNewAd = ad
	if w.createAdErr != nil {
		return "", w.createAdErr
	}
	return w.newAdID, nil
}

func (w *fakeWriter) CreateCampaign(_ context.Context, name string) (string, error) {
	w.calls++
	w.hook()
	w.gotCampaignName = name
	if w.err != nil {
		return "", w.err
	}
	return w.campaignID, nil
}

func (w *fakeWriter) CreateAdSet(_ context.Context, in domain.NewAdSet) (string, error) {
	w.calls++
	w.hook()
	w.gotAdSet = in
	if w.adSetErr != nil {
		return "", w.adSetErr
	}
	if w.err != nil {
		return "", w.err
	}
	return w.adSetID, nil
}

func (w *fakeWriter) hook() {
	if w.onCall != nil {
		w.onCall()
	}
}

func (w *fakeWriter) UpdateCampaignStatus(_ context.Context, id string, s domain.CampaignStatus) error {
	w.calls++
	w.hook()
	w.gotID = id
	w.gotStatus = s
	return w.err
}

func (w *fakeWriter) UpdateAdSetBudget(_ context.Context, id string, b domain.Budget) error {
	w.calls++
	w.hook()
	w.gotID = id
	w.gotBudget = b
	return w.err
}

func (w *fakeWriter) UpdateCampaignBudget(_ context.Context, id string, b domain.Budget) error {
	w.calls++
	w.hook()
	w.gotID = id
	w.gotBudget = b
	return w.err
}

func (w *fakeWriter) UpdateAdSetStatus(_ context.Context, id string, s domain.AdSetStatus) error {
	w.calls++
	w.hook()
	w.gotID = id
	w.gotStatus = s
	w.gotLevel = domain.LevelAdSet
	return w.err
}

func (w *fakeWriter) UpdateAdStatus(_ context.Context, id string, s domain.AdStatus) error {
	w.calls++
	w.hook()
	w.gotID = id
	w.gotStatus = s
	w.gotLevel = domain.LevelAd
	return w.err
}

func TestProposeCampaignStatus_BuildsProposalWithoutWriting(t *testing.T) {
	fake := &fakeReader{campaign: domain.Campaign{ID: "1", Name: "Ventas", Status: domain.CampaignActive}}
	store := memstore.New()
	uc := NewProposeCampaignStatus(fake, store)

	p, err := uc.Execute(context.Background(), "1", domain.ActionPause)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.Before != "ACTIVE" || p.After != "PAUSED" {
		t.Errorf("propuesta mal armada: %+v", p)
	}
	if _, ok := store.Get(p.ID); !ok {
		t.Error("la propuesta debe quedar guardada en el store")
	}
}

func TestProposeCampaignStatus_RejectsNoOp(t *testing.T) {
	fake := &fakeReader{campaign: domain.Campaign{ID: "1", Status: domain.CampaignPaused}}
	uc := NewProposeCampaignStatus(fake, memstore.New())

	_, err := uc.Execute(context.Background(), "1", domain.ActionPause) // ya está pausada
	if domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("pausar algo ya pausado debe ser invalid_input, got %v", err)
	}
}

func TestConfirmProposal_AppliesAndAudits(t *testing.T) {
	store := memstore.New()
	writer := &fakeWriter{}
	var buf bytes.Buffer
	audit := slog.New(slog.NewTextHandler(&buf, nil))
	uc := NewConfirmProposal(store, &fakeReader{}, writer, &allowGate{}, audit)

	now := time.Now()
	p := domain.Proposal{
		ID: "prop_x", Kind: domain.ProposalCampaignStatus, CampaignID: "1", CampaignName: "Ventas",
		Field: "estado", Before: "ACTIVE", After: "PAUSED", ExpiresAt: now.Add(5 * time.Minute),
	}
	store.Save(p)

	out, err := uc.Execute(context.Background(), "prop_x", 1, "Mariana")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if writer.calls != 1 || writer.gotStatus != domain.CampaignPaused {
		t.Errorf("no aplicó el cambio correcto: %+v", writer)
	}
	if _, ok := store.Get("prop_x"); ok {
		t.Error("la propuesta debe consumirse (un solo uso)")
	}
	if out.CampaignName != "Ventas" {
		t.Errorf("debe devolver la propuesta aplicada")
	}
	log := buf.String()
	for _, want := range []string{"escritura confirmada", "antes=ACTIVE", "despues=PAUSED", "confirmado_por=Mariana"} {
		if !strings.Contains(log, want) {
			t.Errorf("auditoría sin %q en: %s", want, log)
		}
	}
}

// Principio II: no se puede confirmar algo que no fue propuesto.
func TestConfirmProposal_UnknownIDRejected(t *testing.T) {
	uc := NewConfirmProposal(memstore.New(), &fakeReader{}, &fakeWriter{}, &allowGate{}, slog.Default())
	_, err := uc.Execute(context.Background(), "prop_inventado", 1, "x")
	if domain.KindOf(err) != domain.KindNotFound {
		t.Errorf("id inexistente debe ser not_found, got %v", err)
	}
}

func TestConfirmProposal_ExpiredRejected(t *testing.T) {
	store := memstore.New()
	store.Save(domain.Proposal{ID: "prop_v", Kind: domain.ProposalCampaignStatus, ExpiresAt: time.Now().Add(-time.Minute)})
	writer := &fakeWriter{}
	uc := NewConfirmProposal(store, &fakeReader{}, writer, &allowGate{}, slog.Default())

	_, err := uc.Execute(context.Background(), "prop_v", 1, "x")
	if domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("propuesta vencida debe ser invalid_input, got %v", err)
	}
	if writer.calls != 0 {
		t.Error("no debe escribir si la propuesta venció")
	}
}

func TestConfirmProposal_KeepsProposalOnWriteFailure(t *testing.T) {
	store := memstore.New()
	store.Save(domain.Proposal{
		ID: "prop_e", Kind: domain.ProposalCampaignStatus, CampaignID: "1",
		After: "PAUSED", ExpiresAt: time.Now().Add(5 * time.Minute),
	})
	writer := &fakeWriter{err: domain.NewError(domain.KindUnauthorized, "meta", errors.New("solo lectura"))}
	uc := NewConfirmProposal(store, &fakeReader{}, writer, &allowGate{}, slog.Default())

	_, err := uc.Execute(context.Background(), "prop_e", 1, "x")
	if domain.KindOf(err) != domain.KindUnauthorized {
		t.Errorf("debe propagar el error de escritura, got %v", err)
	}
	if _, ok := store.Get("prop_e"); !ok {
		t.Error("si falla la escritura, la propuesta NO debe consumirse (para reintentar)")
	}
}

// budgetProposal arma una propuesta de presupuesto vigente sobre una campaña.
func budgetProposal(id string, before, after float64) domain.Proposal {
	return domain.Proposal{
		ID:           id,
		Kind:         domain.ProposalBudget,
		CampaignID:   "c1",
		CampaignName: "Ventas",
		Level:        domain.LevelCampaign,
		EntityID:     "c1",
		EntityName:   "Ventas",
		Field:        "presupuesto",
		Before:       pesosText(domain.MoneyFromPesos(before)),
		After:        pesosText(domain.MoneyFromPesos(after)),
		Budget: &domain.BudgetDelta{
			Type:   domain.BudgetDaily,
			Before: domain.MoneyFromPesos(before),
			After:  domain.MoneyFromPesos(after),
		},
		ExpiresAt: time.Now().Add(5 * time.Minute),
	}
}

func TestConfirmProposal_AppliesBudgetAndAudits(t *testing.T) {
	store := memstore.New()
	store.Save(budgetProposal("prop_b", 3000, 5000))
	writer := &fakeWriter{}
	reader := &fakeReader{campaign: campaignWithBudget(3000)} // la base no cambió
	var buf bytes.Buffer
	audit := slog.New(slog.NewTextHandler(&buf, nil))
	uc := NewConfirmProposal(store, reader, writer, &allowGate{}, audit)

	_, err := uc.Execute(context.Background(), "prop_b", 1, "Mariana")
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if writer.calls != 1 {
		t.Fatalf("esperaba 1 escritura, hubo %d", writer.calls)
	}
	if writer.gotID != "c1" {
		t.Errorf("escribió sobre %q, esperaba c1", writer.gotID)
	}
	if writer.gotBudget.Amount.Pesos() != 5000 || writer.gotBudget.Type != domain.BudgetDaily {
		t.Errorf("presupuesto aplicado = %+v, esperaba 5000 diario", writer.gotBudget)
	}
	if _, ok := store.Get("prop_b"); ok {
		t.Error("la propuesta debe consumirse (un solo uso)")
	}

	log := buf.String()
	for _, want := range []string{"escritura confirmada", "nivel=campaign", "entidad_id=c1", "confirmado_por=Mariana"} {
		if !strings.Contains(log, want) {
			t.Errorf("auditoría sin %q en: %s", want, log)
		}
	}
}

func TestConfirmProposal_RejectsDriftedBudget(t *testing.T) {
	// Alguien cambió el presupuesto desde el Business Manager entre el propose y
	// el confirm: la base ya no es la que se le mostró al usuario (FR-030).
	store := memstore.New()
	store.Save(budgetProposal("prop_d", 3000, 5000))
	writer := &fakeWriter{}
	reader := &fakeReader{campaign: campaignWithBudget(4200)} // derivó
	uc := NewConfirmProposal(store, reader, writer, &allowGate{}, slog.Default())

	_, err := uc.Execute(context.Background(), "prop_d", 1, "Mariana")

	if !errors.Is(err, domain.ErrBudgetDrifted) {
		t.Errorf("error = %v, esperaba que envolviera ErrBudgetDrifted", err)
	}
	if writer.calls != 0 {
		t.Error("no debe escribir si la base cambió")
	}
	if _, ok := store.Get("prop_d"); !ok {
		t.Error("la propuesta no debe consumirse: el usuario puede volver a proponer")
	}
}

func TestConfirmProposal_KeepsBudgetProposalOnWriteFailure(t *testing.T) {
	store := memstore.New()
	store.Save(budgetProposal("prop_f", 3000, 5000))
	writer := &fakeWriter{err: domain.NewError(domain.KindUnauthorized, "meta", errors.New("sin ads_management"))}
	reader := &fakeReader{campaign: campaignWithBudget(3000)}
	uc := NewConfirmProposal(store, reader, writer, &allowGate{}, slog.Default())

	_, err := uc.Execute(context.Background(), "prop_f", 1, "x")

	if domain.KindOf(err) != domain.KindUnauthorized {
		t.Errorf("debe propagar el error de escritura, got %v", err)
	}
	if _, ok := store.Get("prop_f"); !ok {
		t.Error("si falla la escritura, la propuesta NO debe consumirse")
	}
}

func TestConfirmProposal_BudgetProposalCannotBeConfirmedTwice(t *testing.T) {
	store := memstore.New()
	store.Save(budgetProposal("prop_2x", 3000, 5000))
	writer := &fakeWriter{}
	reader := &fakeReader{campaign: campaignWithBudget(3000)}
	uc := NewConfirmProposal(store, reader, writer, &allowGate{}, slog.Default())

	if _, err := uc.Execute(context.Background(), "prop_2x", 1, "x"); err != nil {
		t.Fatalf("primera confirmación falló: %v", err)
	}
	_, err := uc.Execute(context.Background(), "prop_2x", 1, "x")
	if domain.KindOf(err) != domain.KindNotFound {
		t.Errorf("la segunda confirmación debe ser not_found, got %v", err)
	}
	if writer.calls != 1 {
		t.Errorf("escribió %d veces, esperaba 1", writer.calls)
	}
}

func TestConfirmProposal_AppliesAdSetBudgetOnly(t *testing.T) {
	// Confirmar sobre un conjunto escribe en el nodo del conjunto, nunca en la
	// campaña ni en los otros conjuntos (FR-031).
	store := memstore.New()
	p := budgetProposal("prop_as", 1500, 2500)
	p.Level = domain.LevelAdSet
	p.EntityID = "as1"
	p.EntityName = "Público frío"
	store.Save(p)

	writer := &fakeWriter{}
	reader := &fakeReader{adSet: domain.AdSet{
		ID: "as1", Name: "Público frío", Status: domain.CampaignActive, CampaignID: "c1",
		Budget: &domain.Budget{Type: domain.BudgetDaily, Amount: domain.MoneyFromPesos(1500)},
	}}
	var buf bytes.Buffer
	uc := NewConfirmProposal(store, reader, writer, &allowGate{}, slog.New(slog.NewTextHandler(&buf, nil)))

	if _, err := uc.Execute(context.Background(), "prop_as", 1, "Mariana"); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if writer.gotID != "as1" {
		t.Errorf("escribió sobre %q, esperaba as1", writer.gotID)
	}
	if writer.gotBudget.Amount.Pesos() != 2500 {
		t.Errorf("monto aplicado = %v, esperaba 2500", writer.gotBudget.Amount.Pesos())
	}
	if log := buf.String(); !strings.Contains(log, "nivel=adset") || !strings.Contains(log, "entidad_id=as1") {
		t.Errorf("la auditoría debe identificar el conjunto: %s", log)
	}
}

func TestConfirmProposal_AdSetDriftRejected(t *testing.T) {
	store := memstore.New()
	p := budgetProposal("prop_asd", 1500, 2500)
	p.Level = domain.LevelAdSet
	p.EntityID = "as1"
	store.Save(p)

	writer := &fakeWriter{}
	reader := &fakeReader{adSet: domain.AdSet{
		ID: "as1", Status: domain.CampaignActive, CampaignID: "c1",
		Budget: &domain.Budget{Type: domain.BudgetDaily, Amount: domain.MoneyFromPesos(1900)}, // derivó
	}}
	uc := NewConfirmProposal(store, reader, writer, &allowGate{}, slog.Default())

	_, err := uc.Execute(context.Background(), "prop_asd", 1, "x")
	if !errors.Is(err, domain.ErrBudgetDrifted) {
		t.Errorf("error = %v, esperaba ErrBudgetDrifted", err)
	}
	if writer.calls != 0 {
		t.Error("no debe escribir si la base cambió")
	}
}

func TestConfirmProposal_IndependentProposalsDoNotInterfere(t *testing.T) {
	// Reasignación entre campañas: bajar en una y subir en otra son dos
	// operaciones separadas; confirmar una no arrastra a la otra (US4).
	store := memstore.New()

	baja := budgetProposal("prop_baja", 5000, 2000)
	suba := budgetProposal("prop_suba", 3000, 6000)
	suba.CampaignID = "c2"
	suba.EntityID = "c2"
	suba.CampaignName = "Remarketing"
	store.Save(baja)
	store.Save(suba)

	writer := &fakeWriter{}
	reader := &fakeReader{campaign: campaignWithBudget(5000)}
	uc := NewConfirmProposal(store, reader, writer, &allowGate{}, slog.Default())

	if _, err := uc.Execute(context.Background(), "prop_baja", 1, "Mariana"); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if writer.calls != 1 {
		t.Errorf("escribió %d veces, esperaba 1", writer.calls)
	}
	if writer.gotBudget.Amount.Pesos() != 2000 {
		t.Errorf("aplicó %v, esperaba la baja a 2000", writer.gotBudget.Amount.Pesos())
	}
	if _, ok := store.Get("prop_suba"); !ok {
		t.Error("la otra propuesta debe seguir pendiente e intacta")
	}
}

func (w *fakeWriter) CreateCustomAudience(_ context.Context, in domain.NewAudience) (string, error) {
	w.calls++
	w.gotAudience = in
	w.hook()
	if w.err != nil {
		return "", w.err
	}
	return "120000000000001", nil
}

func (w *fakeWriter) UpdateAdSetTargeting(_ context.Context, id string, t domain.Targeting) error {
	w.calls++
	w.gotID, w.gotTargeting = id, t
	w.hook()
	return w.err
}

func (w *fakeWriter) UpdateAdCopy(_ context.Context, id string, c domain.CopyChange) (string, error) {
	w.calls++
	w.hook()
	w.gotID, w.gotCopyChange = id, c
	if w.err != nil {
		return "", w.err
	}
	return w.creativeID, nil
}

func (w *fakeWriter) CopyAd(_ context.Context, id, dest string) (string, error) {
	return w.copy("ad:"+id+"->"+dest, w.copyID)
}

func (w *fakeWriter) CopyAdSet(_ context.Context, id, dest string) (string, error) {
	newID := w.copySetID
	if newID == "" {
		newID = w.copyID
	}
	return w.copy("adset:"+id+"->"+dest, newID)
}

// copy registra cada copia en orden. Sin copyErrAt, err aplica a todas.
func (w *fakeWriter) copy(what, newID string) (string, error) {
	w.calls++
	w.hook()
	w.gotCopy = what
	w.copies = append(w.copies, what)
	if w.copyErrAt > 0 {
		if len(w.copies) == w.copyErrAt {
			return "", w.err
		}
		return newID, nil
	}
	if w.err != nil {
		return "", w.err
	}
	return newID, nil
}
