package approvalweb

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
)

func imageCampaigns() *fakeCampaigns {
	c := pendingCampaign()
	c.Versions[0].ImageKey, c.Versions[0].ImageAlt = "uploads/a.jpg", "Capelinas"
	return &fakeCampaigns{c: c, images: map[string]string{"uploads/a.jpg": "JPEG"}}
}

func TestCampaignImage_ServesTheVersionImage(t *testing.T) {
	f := imageCampaigns()
	h, links := newCampaignHandler(t, f)
	link := links.CampaignImage(9, "A", mailcampaign.ImageToken("uploads/a.jpg"))
	if !strings.HasPrefix(link, "https://mcp.example"+PathCampaignImage+"?") {
		t.Fatalf("link %s", link)
	}

	rr := get(h, strings.TrimPrefix(link, "https://mcp.example"))
	if rr.Code != http.StatusOK || rr.Body.String() != "JPEG" {
		t.Fatalf("imagen: %d %q", rr.Code, rr.Body.String())
	}
	hd := rr.Header()
	if hd.Get("Content-Type") != "image/jpeg" || hd.Get("Cache-Control") != "public, max-age=86400" ||
		hd.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("encabezados %v", hd)
	}
}

func TestCampaignImage_HeadHasNoBody(t *testing.T) {
	h, links := newCampaignHandler(t, imageCampaigns())
	link := links.CampaignImage(9, "A", mailcampaign.ImageToken("uploads/a.jpg"))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodHead, link, nil))
	if rr.Code != http.StatusOK || rr.Body.Len() != 0 || rr.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("HEAD: %d %q %v", rr.Code, rr.Body.String(), rr.Header())
	}
}

func TestCampaignImage_BusyIs503(t *testing.T) {
	h, links := newCampaignHandler(t, imageCampaigns())
	for range maxImageStreams {
		imageSlots <- struct{}{}
	}
	defer func() {
		for range maxImageStreams {
			<-imageSlots
		}
	}()
	link := links.CampaignImage(9, "A", mailcampaign.ImageToken("uploads/a.jpg"))
	if rr := get(h, strings.TrimPrefix(link, "https://mcp.example")); rr.Code != http.StatusServiceUnavailable || rr.Header().Get("Retry-After") == "" {
		t.Fatalf("lleno: %d", rr.Code)
	}
}

func TestCampaignImage_NotFound(t *testing.T) {
	f := imageCampaigns()
	h, _ := newCampaignHandler(t, f)
	for _, path := range []string{
		PathCampaignImage + "?c=9&v=A&k=otra",
		PathCampaignImage + "?c=9&v=B&k=" + mailcampaign.ImageToken("uploads/a.jpg"),
		PathCampaignImage + "?c=abc&v=A&k=x",
		PathCampaignImage,
	} {
		if rr := get(h, path); rr.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, rr.Code)
		}
	}
}

func TestCampaignImage_OnlyGet(t *testing.T) {
	h, _ := newCampaignHandler(t, imageCampaigns())
	if rr := post(h, PathCampaignImage+"?c=9&v=A&k=x", nil, nil); rr.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST: %d", rr.Code)
	}
}

func TestCampaignImage_BucketFailureIs503(t *testing.T) {
	f := imageCampaigns()
	f.imageErr = errors.New("timeout")
	h, links := newCampaignHandler(t, f)
	link := links.CampaignImage(9, "A", mailcampaign.ImageToken("uploads/a.jpg"))
	if rr := get(h, strings.TrimPrefix(link, "https://mcp.example")); rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("falla del bucket: %d", rr.Code)
	}
}

func (f *fakeCampaigns) Image(_ context.Context, id int64, label, token string) (io.ReadCloser, creative.Object, error) {
	if f.imageErr != nil {
		return nil, creative.Object{}, domain.NewError(domain.KindUpstream, "fake", f.imageErr)
	}
	v, ok := f.c.Version(label)
	data, has := f.images[v.ImageKey]
	if id != f.c.ID || !ok || !has || token != mailcampaign.ImageToken(v.ImageKey) {
		return nil, creative.Object{}, domain.NewError(domain.KindNotFound, "fake", creative.ErrNotFound)
	}
	return io.NopCloser(strings.NewReader(data)), creative.Object{Key: v.ImageKey, Size: int64(len(data)), ContentType: "image/jpeg"}, nil
}
