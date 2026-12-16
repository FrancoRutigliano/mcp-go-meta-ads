package mcp

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/creativeapp"
	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
)

type crObjects struct{ objs map[string]creative.Object }

func (crObjects) Put(context.Context, string, io.Reader, int64, string) error { return nil }
func (crObjects) Get(context.Context, string) (io.ReadCloser, creative.Object, error) {
	return nil, creative.Object{}, nil
}
func (f crObjects) Stat(_ context.Context, key string) (creative.Object, error) {
	o, ok := f.objs[key]
	if !ok {
		return creative.Object{}, domain.NewError(domain.KindNotFound, "fake", creative.ErrNotFound)
	}
	return o, nil
}
func (crObjects) Delete(context.Context, string) error { return fmt.Errorf("proponer no borra") }
func (f crObjects) List(context.Context, string) ([]creative.Object, error) {
	out := make([]creative.Object, 0, len(f.objs))
	for _, o := range f.objs {
		out = append(out, o)
	}
	return out, nil
}
func (crObjects) PresignGet(_ context.Context, key string, _ time.Duration) (string, error) {
	return "https://bucket.example/" + key + "?sig", nil
}

type crStore struct{ saved []creative.Deletion }

func (crStore) CreativeAds(context.Context) (map[string][]string, error) {
	return map[string][]string{"final/13/final.mp4": {"a1"}}, nil
}
func (s *crStore) CreateCreativeDeletion(ctx context.Context, d creative.Deletion) (creative.Deletion, error) {
	if _, ok, _ := s.PendingCreativeDeletion(ctx, d.Key); ok {
		return creative.Deletion{}, creative.ErrAlreadyProposed
	}
	d.ID = int64(len(s.saved) + 1)
	s.saved = append(s.saved, d)
	return d, nil
}
func (crStore) GetCreativeDeletion(context.Context, int64) (creative.Deletion, error) {
	return creative.Deletion{}, fmt.Errorf("no usado")
}
func (s *crStore) PendingCreativeDeletion(_ context.Context, key string) (creative.Deletion, bool, error) {
	for _, d := range s.saved {
		if d.Key == key && d.Status == creative.StatusPending {
			return d, true, nil
		}
	}
	return creative.Deletion{}, false, nil
}
func (crStore) UpdateCreativeDeletion(context.Context, creative.Deletion, creative.Status) error {
	return nil
}

type crAds struct{}

func (crAds) GetAd(_ context.Context, id string) (domain.Ad, error) {
	return domain.Ad{ID: id, Status: domain.CampaignActive}, nil
}

type crLinks struct{}

func (crLinks) CreativeDeletion(id int64) (string, time.Time) {
	return fmt.Sprintf("https://mcp.example/aprobar-borrado?t=%d", id), recNow.Add(48 * time.Hour)
}

func (crLinks) Upload() (string, time.Time) {
	return "https://mcp.example/subir?t=up", recNow.Add(48 * time.Hour)
}

func TestUploadLinkTool_ReturnsThePageLink(t *testing.T) {
	env, _ := callTool(t, uploadLinkHandler(crLinks{}), map[string]any{})
	data := string(env.Data)
	for _, want := range []string{`"url":"https://mcp.example/subir?t=up"`, `"expires_at":"2026-`, "list_creatives"} {
		if !strings.Contains(data, want) {
			t.Errorf("falta %s en %s", want, data)
		}
	}
}

func creativeService() (*creativeapp.Service, *crStore) {
	st := &crStore{}
	objs := crObjects{objs: map[string]creative.Object{
		"final/13/final.mp4": {Key: "final/13/final.mp4", Size: 3250585, LastModified: recNow},
		"test/prueba.txt":    {Key: "test/prueba.txt", Size: 29, LastModified: recNow.Add(-time.Hour)},
	}}
	svc := creativeapp.New(creativeapp.Deps{Objects: objs, Store: st, Ads: crAds{}, Verifier: registryapp.DenyAll{}},
		func() time.Time { return recNow })
	return svc, st
}

func TestListCreativesTool_SizesLinksAndActiveAds(t *testing.T) {
	svc, _ := creativeService()
	env, _ := callTool(t, listCreativesHandler(svc), map[string]any{})
	data := string(env.Data)
	for _, want := range []string{`"count":2`, `"key":"final/13/final.mp4"`, `"size":"3,1 MB"`, `"view_url":"https://bucket.example/final/13/final.mp4?sig"`,
		`"ad_id":"a1"`, `"status":"ACTIVE"`, `"in_active_ad":true`, `"key":"test/prueba.txt"`} {
		if !strings.Contains(data, want) {
			t.Errorf("falta %s en %s", want, data)
		}
	}
	if env, _ := callTool(t, listCreativesHandler(svc), map[string]any{"folder": "otra"}); env.OK {
		t.Fatal("una carpeta desconocida se rechaza")
	}
}

func TestProposeDeleteCreativeTool_ReturnsApprovalLinkAndRefusesActiveAds(t *testing.T) {
	svc, st := creativeService()
	env, _ := callTool(t, proposeDeleteCreativeHandler(svc, crLinks{}), map[string]any{"key": "test/prueba.txt", "reason": "prueba del bucket"})
	if !env.OK || !strings.Contains(string(env.Data), `"approval_url":"https://mcp.example/aprobar-borrado?t=1"`) || len(st.saved) != 1 {
		t.Fatalf("respuesta = %s / %+v", env.Data, env.Error)
	}
	again, _ := callTool(t, proposeDeleteCreativeHandler(svc, crLinks{}), map[string]any{"key": "test/prueba.txt", "reason": "otra vez"})
	if !again.OK || !strings.Contains(string(again.Data), `"already_pending":true`) || !strings.Contains(string(again.Data), "aprobar-borrado?t=1") {
		t.Fatalf("segundo pedido = %s / %+v", again.Data, again.Error)
	}
	inUse, _ := callTool(t, proposeDeleteCreativeHandler(svc, crLinks{}), map[string]any{"key": "final/13/final.mp4", "reason": "no vendió"})
	if inUse.OK || !strings.Contains(inUse.Error.Message, "anuncio activo") {
		t.Fatalf("archivo en uso: %+v", inUse.Error)
	}
}
