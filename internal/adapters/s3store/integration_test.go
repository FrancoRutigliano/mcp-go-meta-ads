package s3store

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/creative"
)

// TestRealBucket prueba contra el bucket de verdad. Sólo corre con
// S3_INTEGRATION=1 y las variables S3_* cargadas; sube y borra test/.
func TestRealBucket(t *testing.T) {
	if os.Getenv("S3_INTEGRATION") != "1" {
		t.Skip("S3_INTEGRATION no es 1: prueba contra el bucket real salteada")
	}
	s := New(Config{Endpoint: os.Getenv("S3_ENDPOINT"), Bucket: os.Getenv("S3_BUCKET"), Region: os.Getenv("S3_REGION"),
		AccessKey: os.Getenv("S3_ACCESS_KEY"), SecretKey: os.Getenv("S3_SECRET_KEY")}, nil)
	ctx := context.Background()
	key := "test/integracion-" + time.Now().UTC().Format("20060102T150405") + ".txt"
	t.Cleanup(func() { _ = s.Delete(context.Background(), key) })

	if err := s.Put(ctx, key, strings.NewReader("prueba"), 6, "text/plain"); err != nil {
		t.Fatal(err)
	}
	listed, err := s.List(ctx, creative.PrefixTest)
	if err != nil || !containsKey(listed, key) {
		t.Fatalf("List = %v, %v", listed, err)
	}
	url, err := s.PresignGet(ctx, key, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "prueba" {
		t.Fatalf("URL firmada: %d %q", resp.StatusCode, body)
	}
	if err := s.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Stat(ctx, key); !errors.Is(err, creative.ErrNotFound) {
		t.Fatalf("después de borrar: %v", err)
	}
}

func containsKey(objs []creative.Object, key string) bool {
	for _, o := range objs {
		if o.Key == key {
			return true
		}
	}
	return false
}
