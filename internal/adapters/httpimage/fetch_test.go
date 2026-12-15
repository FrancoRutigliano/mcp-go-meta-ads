package httpimage

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func serve(t *testing.T, contentType, body string) (*Fetcher, string) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return New(srv.Client()), srv.URL + "/capelina.jpg"
}

func TestFetch(t *testing.T) {
	cases := []struct {
		name        string
		contentType string
		body        string
		max         int64
		wantErr     error
	}{
		{"imagen", "image/jpeg", "JPEG", 10, nil},
		{"html", "text/html", "<p>", 10, ErrNotImage},
		{"muy grande", "image/png", "12345678901", 10, ErrTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, url := serve(t, tc.contentType, tc.body)
			data, err := f.Fetch(context.Background(), url, tc.max)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v", err)
			}
			if tc.wantErr == nil && string(data) != tc.body {
				t.Fatalf("data = %q", data)
			}
		})
	}
}

func TestFetch_RejectsHTTP(t *testing.T) {
	if _, err := New(http.DefaultClient).Fetch(context.Background(), "http://cdn.example.com/a.jpg", 10); !errors.Is(err, ErrNotHTTPS) {
		t.Fatalf("err = %v", err)
	}
}
