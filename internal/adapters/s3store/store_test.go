package s3store

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
)

// fakeS3 es un bucket en memoria con la parte de la API que usa Store.
type fakeS3 struct {
	mu      sync.Mutex
	objects map[string][]byte
	types   map[string]string
	when    time.Time
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 2)
	if parts[0] != "creatives" {
		http.Error(w, "bucket desconocido", http.StatusNotFound)
		return
	}
	if len(parts) == 1 || parts[1] == "" {
		f.list(w, r.URL.Query().Get("prefix"))
		return
	}
	key, _ := url.PathUnescape(parts[1])
	body, ok := f.objects[key]
	switch r.Method {
	case http.MethodPut:
		b, _ := io.ReadAll(r.Body)
		f.objects[key], f.types[key] = b, r.Header.Get("Content-Type")
	case http.MethodDelete:
		delete(f.objects, key)
		w.WriteHeader(http.StatusNoContent)
	case http.MethodHead, http.MethodGet:
		if !ok {
			if r.Method == http.MethodHead {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `<Error><Code>NoSuchKey</Code><Message>no</Message></Error>`)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.Header().Set("Content-Type", f.types[key])
		w.Header().Set("Last-Modified", f.when.Format(http.TimeFormat))
		if r.Method == http.MethodGet {
			_, _ = w.Write(body)
		}
	}
}

func (f *fakeS3) list(w http.ResponseWriter, prefix string) {
	type content struct {
		Key          string
		Size         int
		LastModified string
	}
	var out struct {
		XMLName  xml.Name `xml:"ListBucketResult"`
		Contents []content
	}
	keys := make([]string, 0, len(f.objects))
	for k := range f.objects {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		out.Contents = append(out.Contents, content{Key: k, Size: len(f.objects[k]), LastModified: f.when.Format(time.RFC3339)})
	}
	_ = xml.NewEncoder(w).Encode(out)
}

func newTestStore(t *testing.T) (*Store, *fakeS3) {
	t.Helper()
	fake := &fakeS3{objects: map[string][]byte{}, types: map[string]string{}, when: time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	return New(Config{Endpoint: srv.URL, Bucket: "creatives", Region: "iad", AccessKey: "k", SecretKey: "s", PathStyle: true}, srv.Client()), fake
}

func TestStore_PutStatGetListDelete(t *testing.T) {
	s, _ := newTestStore(t)
	ctx := context.Background()
	key := "test/prueba.txt"

	if err := s.Put(ctx, key, strings.NewReader("hola"), 4, "text/plain"); err != nil {
		t.Fatal(err)
	}
	obj, err := s.Stat(ctx, key)
	if err != nil || obj.Size != 4 || obj.ContentType != "text/plain" || obj.LastModified.IsZero() {
		t.Fatalf("Stat = %+v, %v", obj, err)
	}
	body, _, err := s.Get(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(body)
	_ = body.Close()
	if string(got) != "hola" {
		t.Fatalf("Get = %q", got)
	}
	_ = s.Put(ctx, "videos/1/raw.mp4", strings.NewReader("v"), 1, "video/mp4")
	listed, err := s.List(ctx, "test/")
	if err != nil || len(listed) != 1 || listed[0].Key != key || listed[0].Size != 4 {
		t.Fatalf("List(test/) = %+v, %v", listed, err)
	}
	if all, _ := s.List(ctx, ""); len(all) != 2 {
		t.Fatalf("List() = %d archivos, quiero 2", len(all))
	}
	if err := s.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Stat(ctx, key); !errors.Is(err, creative.ErrNotFound) || domain.KindOf(err) != domain.KindNotFound {
		t.Fatalf("Stat después de borrar = %v", err)
	}
}

func TestStore_GetMissingIsNotFound(t *testing.T) {
	s, _ := newTestStore(t)
	if _, _, err := s.Get(context.Background(), "videos/9/raw.mp4"); !errors.Is(err, creative.ErrNotFound) {
		t.Fatalf("Get de algo que no existe = %v", err)
	}
}

func TestStore_RejectsBadKeysBeforeCallingTheBucket(t *testing.T) {
	s, fake := newTestStore(t)
	ctx := context.Background()
	if err := s.Put(ctx, "../x", strings.NewReader("x"), 1, "text/plain"); domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("Put con clave mala = %v", err)
	}
	if err := s.Delete(ctx, "otra/x"); domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("Delete con clave mala = %v", err)
	}
	if len(fake.objects) != 0 {
		t.Fatal("algo llegó al bucket")
	}
}

func TestStore_PresignGetSignsAndCapsTheTTL(t *testing.T) {
	s, _ := newTestStore(t)
	ctx := context.Background()
	u, err := s.PresignGet(ctx, "final/3/final.mp4", 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	q, _ := url.Parse(u)
	if q.Query().Get("X-Amz-Signature") == "" || q.Query().Get("X-Amz-Expires") != "900" ||
		!strings.HasSuffix(q.Path, "/creatives/final/3/final.mp4") {
		t.Fatalf("URL firmada = %s", u)
	}
	if strings.Contains(u, "X-Amz-Credential=s") {
		t.Fatal("la URL lleva la clave secreta")
	}
	if _, err := s.PresignGet(ctx, "final/3/final.mp4", 2*time.Hour); domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("ttl de 2 horas = %v", err)
	}
}
