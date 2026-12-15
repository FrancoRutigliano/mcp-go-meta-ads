package meta

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// recordPosts guarda cada POST y responde según el final de la ruta.
func recordPosts(t *testing.T, replies map[string]string) (*Client, *[]url.Values, *[]string) {
	t.Helper()
	var (
		mu    sync.Mutex
		forms []url.Values
		paths []string
	)
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		forms = append(forms, formOf(r))
		paths = append(paths, r.Method+" "+r.URL.Path)
		for suffix, reply := range replies {
			if strings.HasSuffix(r.URL.Path, suffix) {
				_, _ = w.Write([]byte(reply))
				return
			}
		}
		http.Error(w, `{"error":{"message":"ruta inesperada"}}`, http.StatusBadRequest)
	})
	return client, &forms, &paths
}

func sampleNewAd() domain.NewAd {
	return domain.NewAd{AdSetID: "120000000000200", Name: "Capelina · image · MCP 77", PageID: "105233628432336",
		InstagramUserID: "17841405909592685", PrimaryText: "Sol sin drama", Headline: "Capelina Riviera", CTA: "SHOP_NOW",
		Link: "https://www.mashats.com.ar/productos/capelina", ImageHash: "abc123"}
}

func TestCreateAd_ImageCreativeThenPausedAd(t *testing.T) {
	client, forms, paths := recordPosts(t, map[string]string{
		"/adcreatives": `{"id":"120000000000300"}`, "/ads": `{"id":"120000000000400"}`,
	})

	id, err := client.CreateAd(context.Background(), sampleNewAd())

	if err != nil || id != "120000000000400" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	if len(*paths) != 2 || !strings.HasSuffix((*paths)[0], "/act_331498724/adcreatives") || !strings.HasSuffix((*paths)[1], "/act_331498724/ads") {
		t.Fatalf("pedidos = %v", *paths)
	}
	var spec struct {
		PageID    string         `json:"page_id"`
		Instagram string         `json:"instagram_user_id"`
		Link      map[string]any `json:"link_data"`
		Video     map[string]any `json:"video_data"`
	}
	if err := json.Unmarshal([]byte((*forms)[0].Get("object_story_spec")), &spec); err != nil {
		t.Fatal(err)
	}
	if spec.PageID != "105233628432336" || spec.Instagram != "17841405909592685" || spec.Video != nil ||
		spec.Link["image_hash"] != "abc123" || spec.Link["message"] != "Sol sin drama" || spec.Link["name"] != "Capelina Riviera" ||
		spec.Link["link"] != "https://www.mashats.com.ar/productos/capelina" {
		t.Fatalf("object_story_spec = %+v", spec)
	}
	cta := spec.Link["call_to_action"].(map[string]any)
	if cta["type"] != "SHOP_NOW" || cta["value"].(map[string]any)["link"] != "https://www.mashats.com.ar/productos/capelina" {
		t.Fatalf("call_to_action = %+v", cta)
	}
	ad := (*forms)[1]
	if ad.Get("status") != "PAUSED" || ad.Get("adset_id") != "120000000000200" || ad.Get("creative") != `{"creative_id":"120000000000300"}` {
		t.Fatalf("anuncio = %v", ad)
	}
}

func TestCreateAd_VideoUsesVideoDataWithThumbnail(t *testing.T) {
	client, forms, _ := recordPosts(t, map[string]string{
		"/adcreatives": `{"id":"120000000000300"}`, "/ads": `{"id":"120000000000400"}`,
	})
	ad := sampleNewAd()
	ad.VideoID = "990000000000001"

	if _, err := client.CreateAd(context.Background(), ad); err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Link  map[string]any `json:"link_data"`
		Video map[string]any `json:"video_data"`
	}
	_ = json.Unmarshal([]byte((*forms)[0].Get("object_story_spec")), &spec)
	if spec.Link != nil || spec.Video["video_id"] != "990000000000001" || spec.Video["image_hash"] != "abc123" || spec.Video["title"] != "Capelina Riviera" {
		t.Fatalf("video_data = %+v", spec.Video)
	}
}

func TestUploadAdImage_SendsBase64AndReturnsHash(t *testing.T) {
	client, forms, _ := recordPosts(t, map[string]string{"/adimages": `{"images":{"capelina.jpg":{"hash":"h1","url":"x"}}}`})

	hash, err := client.UploadAdImage(context.Background(), "capelina.jpg", []byte("JPEG"))

	if err != nil || hash != "h1" {
		t.Fatalf("hash = %q, err = %v", hash, err)
	}
	if (*forms)[0].Get("bytes") != base64.StdEncoding.EncodeToString([]byte("JPEG")) {
		t.Fatalf("bytes = %q", (*forms)[0].Get("bytes"))
	}
}

func TestUploadAdVideoAndStatus(t *testing.T) {
	client, forms, _ := recordPosts(t, map[string]string{"/advideos": `{"id":"990000000000001"}`})
	id, err := client.UploadAdVideo(context.Background(), "final", "https://bucket/final.mp4?sig")
	if err != nil || id != "990000000000001" || (*forms)[0].Get("file_url") != "https://bucket/final.mp4?sig" {
		t.Fatalf("id = %q, err = %v, form = %v", id, err, (*forms)[0])
	}

	status := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":{"video_status":"processing"},"id":"990000000000001"}`))
	})
	if st, err := status.VideoStatus(context.Background(), "990000000000001"); err != nil || st != "processing" {
		t.Fatalf("status = %q, err = %v", st, err)
	}
}
