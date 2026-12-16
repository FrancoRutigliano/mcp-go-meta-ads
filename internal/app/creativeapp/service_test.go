package creativeapp

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

var t0 = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

type fakeObjects struct {
	put       map[string][]byte
	failPut   error
	objects   map[string]creative.Object
	failDel   error
	deleted   []string
	presigned int
}

func (f *fakeObjects) Put(_ context.Context, key string, body io.Reader, size int64, contentType string) error {
	if f.failPut != nil {
		return f.failPut
	}
	b, err := io.ReadAll(body)
	if err != nil || int64(len(b)) != size {
		return errors.New("fake: el tamaño no coincide")
	}
	if f.put == nil {
		f.put = map[string][]byte{}
	}
	f.put[key] = b
	f.objects[key] = creative.Object{Key: key, Size: size, ContentType: contentType}
	return nil
}
func (f *fakeObjects) Get(context.Context, string) (io.ReadCloser, creative.Object, error) {
	return io.NopCloser(strings.NewReader("")), creative.Object{}, nil
}
func (f *fakeObjects) Stat(_ context.Context, key string) (creative.Object, error) {
	o, ok := f.objects[key]
	if !ok {
		return creative.Object{}, domain.NewError(domain.KindNotFound, "fake", creative.ErrNotFound)
	}
	return o, nil
}
func (f *fakeObjects) Delete(_ context.Context, key string) error {
	if f.failDel != nil {
		return f.failDel
	}
	delete(f.objects, key)
	f.deleted = append(f.deleted, key)
	return nil
}
func (f *fakeObjects) List(_ context.Context, prefix string) ([]creative.Object, error) {
	var out []creative.Object
	for k, o := range f.objects {
		if strings.HasPrefix(k, prefix) {
			out = append(out, o)
		}
	}
	return out, nil
}
func (f *fakeObjects) PresignGet(_ context.Context, key string, _ time.Duration) (string, error) {
	f.presigned++
	return "https://bucket/" + key + "?firma", nil
}

type fakeStore struct {
	ads       map[string][]string
	deletions map[int64]creative.Deletion
	next      int64
}

func (f *fakeStore) CreativeAds(context.Context) (map[string][]string, error) { return f.ads, nil }
func (f *fakeStore) CreateCreativeDeletion(_ context.Context, d creative.Deletion) (creative.Deletion, error) {
	if _, ok, _ := f.PendingCreativeDeletion(context.Background(), d.Key); ok {
		return creative.Deletion{}, creative.ErrAlreadyProposed
	}
	f.next++
	d.ID = f.next
	f.deletions[d.ID] = d
	return d, nil
}
func (f *fakeStore) GetCreativeDeletion(_ context.Context, id int64) (creative.Deletion, error) {
	d, ok := f.deletions[id]
	if !ok {
		return creative.Deletion{}, domain.NewError(domain.KindNotFound, "fake", errors.New("no existe"))
	}
	return d, nil
}
func (f *fakeStore) PendingCreativeDeletion(_ context.Context, key string) (creative.Deletion, bool, error) {
	for _, d := range f.deletions {
		if d.Key == key && d.Status == creative.StatusPending {
			return d, true, nil
		}
	}
	return creative.Deletion{}, false, nil
}
func (f *fakeStore) UpdateCreativeDeletion(_ context.Context, d creative.Deletion, from creative.Status) error {
	if f.deletions[d.ID].Status != from {
		return registry.ErrConflict
	}
	f.deletions[d.ID] = d
	return nil
}

type fakeAds struct {
	ads map[string]domain.Ad
	err error
}

func (f fakeAds) GetAd(_ context.Context, id string) (domain.Ad, error) {
	if f.err != nil {
		return domain.Ad{}, f.err
	}
	ad, ok := f.ads[id]
	if !ok {
		return domain.Ad{}, domain.NewError(domain.KindNotFound, "fake", errors.New("no existe"))
	}
	return ad, nil
}

type fakeVerifier struct {
	calls  int
	ok     bool
	action string // "" = ActionApproveDeletion
}

func (v *fakeVerifier) Verify(_ context.Context, r registryapp.ApprovalRequest) (string, error) {
	v.calls++
	want := v.action
	if want == "" {
		want = ActionApproveDeletion
	}
	if !v.ok || r.Action != want || r.Proof != "123456" {
		return "", registryapp.ErrApprovalUnverified
	}
	return "totp", nil
}

type fixture struct {
	svc      *Service
	objects  *fakeObjects
	store    *fakeStore
	ads      *fakeAds
	verifier *fakeVerifier
	now      time.Time
}

func newFixture() *fixture {
	f := &fixture{
		objects: &fakeObjects{objects: map[string]creative.Object{
			"final/1/final.mp4": {Key: "final/1/final.mp4", Size: 2048, LastModified: t0},
			"final/2/final.mp4": {Key: "final/2/final.mp4", Size: 10, LastModified: t0.Add(time.Hour)},
			"music/playa.mp3":   {Key: "music/playa.mp3", Size: 5, LastModified: t0.Add(-time.Hour)},
		}},
		store:    &fakeStore{ads: map[string][]string{}, deletions: map[int64]creative.Deletion{}},
		ads:      &fakeAds{ads: map[string]domain.Ad{}},
		verifier: &fakeVerifier{ok: true},
		now:      t0,
	}
	f.svc = New(Deps{Objects: f.objects, Store: f.store, Ads: f.ads, Verifier: f.verifier}, func() time.Time { return f.now })
	return f
}

func TestList_NewestFirstWithSignedURLAndAdStatus(t *testing.T) {
	f := newFixture()
	f.store.ads["final/1/final.mp4"] = []string{"a1", "gone"}
	f.ads.ads["a1"] = domain.Ad{ID: "a1", Status: domain.CampaignPaused}

	got, err := f.svc.List(context.Background(), "final")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Key != "final/2/final.mp4" || got[1].Key != "final/1/final.mp4" {
		t.Fatalf("orden = %+v", got)
	}
	if !strings.Contains(got[1].URL, "firma") {
		t.Errorf("sin URL firmada: %q", got[1].URL)
	}
	uses := got[1].Ads
	if len(uses) != 2 || uses[0].Status != "PAUSED" || uses[0].Active || uses[1].Status != "DELETED" {
		t.Fatalf("anuncios = %+v", uses)
	}
}

func TestList_RejectsUnknownFolder(t *testing.T) {
	if _, err := newFixture().svc.List(context.Background(), "otra"); domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("err = %v", err)
	}
}

func TestProposeDelete_SavesPendingAndDeletesNothing(t *testing.T) {
	f := newFixture()
	d, err := f.svc.ProposeDelete(context.Background(), "final/1/final.mp4", "no vendió en 10 días")
	if err != nil || d.Status != creative.StatusPending || d.Size != 2048 || d.ID == 0 {
		t.Fatalf("ProposeDelete = %+v, %v", d, err)
	}
	if len(f.objects.deleted) != 0 || f.verifier.calls != 0 {
		t.Fatal("proponer borró algo o pidió código")
	}
	again, err := f.svc.ProposeDelete(context.Background(), "final/1/final.mp4", "otra vez")
	if err != nil || !again.AlreadyPending || again.ID != d.ID || again.Reason != "no vendió en 10 días" || len(f.store.deletions) != 1 {
		t.Fatalf("segundo pedido = %+v, %v; quiero el mismo pendiente", again, err)
	}
}

func TestProposeDelete_RefusesWhenAnActiveAdUsesIt(t *testing.T) {
	f := newFixture()
	f.store.ads["final/1/final.mp4"] = []string{"a1"}
	f.ads.ads["a1"] = domain.Ad{ID: "a1", Status: domain.CampaignActive, EffectiveStatus: "ADSET_PAUSED"}
	_, err := f.svc.ProposeDelete(context.Background(), "final/1/final.mp4", "no vendió")
	if !errors.Is(err, creative.ErrInUse) || domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("err = %v", err)
	}
}

func TestProposeDelete_FailsClosedWhenMetaDoesNotAnswer(t *testing.T) {
	f := newFixture()
	f.store.ads["final/1/final.mp4"] = []string{"a1"}
	f.ads.err = domain.NewError(domain.KindUpstream, "meta", errors.New("timeout"))
	if _, err := f.svc.ProposeDelete(context.Background(), "final/1/final.mp4", "no vendió"); domain.KindOf(err) != domain.KindUpstream {
		t.Fatalf("err = %v", err)
	}
}

func TestProposeDelete_ValidatesKeyReasonAndExistence(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	if _, err := f.svc.ProposeDelete(ctx, "../x", "r"); !errors.Is(err, creative.ErrInvalidKey) {
		t.Errorf("clave mala: %v", err)
	}
	if _, err := f.svc.ProposeDelete(ctx, "final/1/final.mp4", ""); !errors.Is(err, creative.ErrNoReason) {
		t.Errorf("sin motivo: %v", err)
	}
	if _, err := f.svc.ProposeDelete(ctx, "final/9/final.mp4", "r"); !errors.Is(err, creative.ErrNotFound) {
		t.Errorf("no existe: %v", err)
	}
}

func TestProposeDelete_ReplacesAnExpiredPendingRequest(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	old, _ := f.svc.ProposeDelete(ctx, "final/1/final.mp4", "r")
	f.now = t0.Add(49 * time.Hour)
	if _, err := f.svc.ProposeDelete(ctx, "final/1/final.mp4", "r"); err != nil {
		t.Fatalf("con el anterior vencido: %v", err)
	}
	if newer, _ := f.svc.ProposeDelete(ctx, "final/1/final.mp4", "r"); newer.ID == old.ID {
		t.Fatal("devolvió el pedido vencido")
	}
	if f.store.deletions[old.ID].Status != creative.StatusExpired {
		t.Fatalf("el viejo quedó %s", f.store.deletions[old.ID].Status)
	}
}

func TestApprove_DeletesWithAValidCode(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	d, _ := f.svc.ProposeDelete(ctx, "final/1/final.mp4", "no vendió")
	f.now = t0.Add(time.Hour)

	got, err := f.svc.Approve(ctx, d.ID, "123456")
	if err != nil || got.Status != creative.StatusDeleted || got.DeletedAt == nil || got.ApprovedBy != "totp" {
		t.Fatalf("Approve = %+v, %v", got, err)
	}
	if len(f.objects.deleted) != 1 || f.objects.deleted[0] != "final/1/final.mp4" {
		t.Fatalf("borrados = %v", f.objects.deleted)
	}
	if _, err := f.svc.Approve(ctx, d.ID, "123456"); !errors.Is(err, creative.ErrNotPending) {
		t.Fatalf("aprobar dos veces: %v", err)
	}
}

func TestApprove_WrongCodeDeletesNothing(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	d, _ := f.svc.ProposeDelete(ctx, "final/1/final.mp4", "no vendió")
	if _, err := f.svc.Approve(ctx, d.ID, "000000"); !errors.Is(err, registryapp.ErrApprovalUnverified) {
		t.Fatalf("err = %v", err)
	}
	if len(f.objects.deleted) != 0 || f.store.deletions[d.ID].Status != creative.StatusPending {
		t.Fatal("un código malo borró o cambió el pedido")
	}
}

func TestApprove_ChecksUseAgainBeforeSpendingTheCode(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	d, _ := f.svc.ProposeDelete(ctx, "final/1/final.mp4", "no vendió")
	f.store.ads["final/1/final.mp4"] = []string{"a1"}
	f.ads.ads["a1"] = domain.Ad{ID: "a1", Status: domain.CampaignActive}

	if _, err := f.svc.Approve(ctx, d.ID, "123456"); !errors.Is(err, creative.ErrInUse) {
		t.Fatalf("err = %v", err)
	}
	if f.verifier.calls != 0 || len(f.objects.deleted) != 0 {
		t.Fatal("gastó el código o borró un archivo en uso")
	}
}

func TestApprove_ExpiredRequestIsMarkedAndNotDeleted(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	d, _ := f.svc.ProposeDelete(ctx, "final/1/final.mp4", "no vendió")
	f.now = t0.Add(49 * time.Hour)
	if _, err := f.svc.Approve(ctx, d.ID, "123456"); !errors.Is(err, creative.ErrExpired) {
		t.Fatalf("err = %v", err)
	}
	if f.store.deletions[d.ID].Status != creative.StatusExpired || f.verifier.calls != 0 {
		t.Fatal("no quedó vencido o gastó el código")
	}
}

func TestApprove_BucketFailureIsSavedAsFailed(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	d, _ := f.svc.ProposeDelete(ctx, "final/1/final.mp4", "no vendió")
	f.objects.failDel = errors.New("503")
	got, err := f.svc.Approve(ctx, d.ID, "123456")
	if err != nil || got.Status != creative.StatusFailed || !strings.Contains(got.Detail, "503") {
		t.Fatalf("Approve = %+v, %v", got, err)
	}
}
