package creative

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestKeys_FollowTheBucketLayout(t *testing.T) {
	cases := map[string]string{
		VideoKey(13): "videos/13/raw.mp4",
		AudioKey(13): "audio/13/voice.mp3",
		FinalKey(13): "final/13/final.mp4",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("clave = %q, quiero %q", got, want)
		}
		if err := ValidateKey(got); err != nil {
			t.Errorf("ValidateKey(%q) = %v", got, err)
		}
	}
}

func TestValidateKey_RejectsUnknownFoldersAndTraversal(t *testing.T) {
	bad := []string{
		"", "otro/x.mp4", "/videos/1/raw.mp4", "videos/", "videos/../secret", "videos//x",
		"videos/./x", "videos/a\nb", `videos\x`, "videos/" + strings.Repeat("a", MaxKeyLength),
	}
	for _, k := range bad {
		if err := ValidateKey(k); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("ValidateKey(%q) = %v, quiero ErrInvalidKey", k, err)
		}
	}
	for _, k := range []string{"music/playa-01.mp3", "voice-ref/mariana.wav", "test/prueba.txt"} {
		if err := ValidateKey(k); err != nil {
			t.Errorf("ValidateKey(%q) = %v", k, err)
		}
	}
}

func TestValidatePrefix_AcceptsKnownFoldersWithOrWithoutSlash(t *testing.T) {
	for _, p := range []string{"", "videos", "videos/", "music"} {
		if err := ValidatePrefix(p); err != nil {
			t.Errorf("ValidatePrefix(%q) = %v", p, err)
		}
	}
	if err := ValidatePrefix("otra"); !errors.Is(err, ErrInvalidKey) {
		t.Errorf("carpeta desconocida: %v", err)
	}
	if NormalizePrefix("videos") != "videos/" || NormalizePrefix("") != "" {
		t.Error("NormalizePrefix no agrega la barra")
	}
}

func TestSizeText(t *testing.T) {
	cases := map[int64]string{0: "0 B", 532: "532 B", 12698: "12,4 KB", 3250585: "3,1 MB", 2147483648: "2,0 GB"}
	for in, want := range cases {
		if got := SizeText(in); got != want {
			t.Errorf("SizeText(%d) = %q, quiero %q", in, got, want)
		}
	}
}

func TestNewDeletion_NeedsAReasonAndAValidKey(t *testing.T) {
	at := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	obj := Object{Key: "final/9/final.mp4", Size: 100}
	d, err := NewDeletion(obj, "  no vendió en 10 días  ", at)
	if err != nil || d.Status != StatusPending || d.Reason != "no vendió en 10 días" || d.Size != 100 {
		t.Fatalf("NewDeletion = %+v, %v", d, err)
	}
	if _, err := NewDeletion(obj, " ", at); !errors.Is(err, ErrNoReason) {
		t.Errorf("sin motivo: %v", err)
	}
	if _, err := NewDeletion(Object{Key: "../x"}, "x", at); !errors.Is(err, ErrInvalidKey) {
		t.Errorf("clave mala: %v", err)
	}
}

func TestDeletionExpired_OnlyPendingAfter48Hours(t *testing.T) {
	at := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	d := Deletion{Status: StatusPending, ProposedAt: at}
	if d.Expired(at.Add(47 * time.Hour)) {
		t.Error("vence antes de las 48 horas")
	}
	if !d.Expired(at.Add(49 * time.Hour)) {
		t.Error("no vence después de las 48 horas")
	}
	if d.WithStatus(StatusDeleted, "").Expired(at.Add(100 * time.Hour)) {
		t.Error("un pedido resuelto no vence")
	}
}

func TestActiveAds(t *testing.T) {
	uses := []AdUse{{AdID: "1", Active: true}, {AdID: "2"}, {AdID: "3", Active: true}}
	if got := ActiveAds(uses); len(got) != 2 || got[0] != "1" || got[1] != "3" {
		t.Errorf("ActiveAds = %v", got)
	}
}
