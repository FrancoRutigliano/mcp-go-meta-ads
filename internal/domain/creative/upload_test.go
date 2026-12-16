package creative

import (
	"errors"
	"strings"
	"testing"
	"time"
)

var uploadAt = time.Date(2026, 12, 16, 18, 30, 5, 0, time.UTC)

func TestParseUploadFolder_AcceptsOnlyAdsAndMusic(t *testing.T) {
	for in, want := range map[string]UploadFolder{"ads": UploadAds, " Music ": UploadMusic} {
		got, err := ParseUploadFolder(in)
		if err != nil || got != want {
			t.Errorf("ParseUploadFolder(%q) = %q, %v; quiero %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "videos", "final", "test"} {
		if _, err := ParseUploadFolder(in); !errors.Is(err, ErrInvalidUpload) {
			t.Errorf("ParseUploadFolder(%q) = %v, quiero ErrInvalidUpload", in, err)
		}
	}
}

func TestUploadKey_SanitizesTheNameAndStampsArgentineTime(t *testing.T) {
	cases := []struct {
		folder UploadFolder
		name   string
		want   string
	}{
		{UploadAds, "IMG_2034.JPG", "uploads/20261216-153005-img-2034.jpg"},
		{UploadAds, "Gorra Pescador Ñandú (1).mov", "uploads/20261216-153005-gorra-pescador-nandu-1.mov"},
		{UploadMusic, "../../Playa Verano.MP3", "music/20261216-153005-playa-verano.mp3"},
		{UploadAds, "....png", "uploads/20261216-153005-archivo.png"},
		{UploadAds, `C:\fotos\gorra.jpeg`, "uploads/20261216-153005-gorra.jpeg"},
	}
	for _, c := range cases {
		got, err := UploadKey(c.folder, c.name, uploadAt)
		if err != nil || got != c.want {
			t.Errorf("UploadKey(%q, %q) = %q, %v; quiero %q", c.folder, c.name, got, err, c.want)
			continue
		}
		if err := ValidateKey(got); err != nil {
			t.Errorf("la clave %q no pasa ValidateKey: %v", got, err)
		}
	}
}

func TestUploadKey_CapsLongNames(t *testing.T) {
	got, err := UploadKey(UploadAds, strings.Repeat("a", 300)+".mp4", uploadAt)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) > len("uploads/20261216-153005-")+maxUploadBaseName+len(".mp4") {
		t.Errorf("clave demasiado larga: %d", len(got))
	}
}

func TestUploadKey_RejectsExtensionsThatDoNotBelongToTheFolder(t *testing.T) {
	bad := map[UploadFolder][]string{
		UploadAds:   {"cancion.mp3", "video.avi", "sin-extension", "foto.heic", "doc.pdf"},
		UploadMusic: {"foto.jpg", "video.mp4", "tema.flac"},
	}
	for folder, names := range bad {
		for _, n := range names {
			if _, err := UploadKey(folder, n, uploadAt); !errors.Is(err, ErrInvalidUpload) {
				t.Errorf("UploadKey(%q, %q) = %v, quiero ErrInvalidUpload", folder, n, err)
			}
		}
	}
}

func TestCheckUploadContent_MatchesTheExtensionWithTheBytes(t *testing.T) {
	ok := map[string]string{
		"uploads/a.jpg": "image/jpeg",
		"uploads/a.png": "image/png",
		"uploads/a.mp4": "video/mp4",
		"music/a.mp3":   "audio/mpeg",
		"music/a.m4a":   "video/mp4", // ftyp M4A se detecta como mp4
		"music/a.wav":   "audio/wave",
	}
	for key, sniffed := range ok {
		if _, err := CheckUploadContent(key, sniffed, nil); err != nil {
			t.Errorf("CheckUploadContent(%q, %q) = %v", key, sniffed, err)
		}
	}
	bad := map[string]string{
		"uploads/a.jpg": "text/html; charset=utf-8",
		"uploads/a.png": "image/jpeg",
		"uploads/a.mp4": "application/pdf",
		"music/a.mp3":   "image/png",
	}
	for key, sniffed := range bad {
		if _, err := CheckUploadContent(key, sniffed, nil); !errors.Is(err, ErrInvalidUpload) {
			t.Errorf("CheckUploadContent(%q, %q) = %v, quiero ErrInvalidUpload", key, sniffed, err)
		}
	}
}

func TestCheckUploadContent_RecognizesQuickTimeAndBareMP3ByTheirBytes(t *testing.T) {
	const unknown = "application/octet-stream"
	mov := []byte("\x00\x00\x00\x14ftypqt  ")
	if got, err := CheckUploadContent("uploads/a.mov", unknown, mov); err != nil || got != "video/quicktime" {
		t.Errorf(".mov de iPhone = %q, %v", got, err)
	}
	if got, err := CheckUploadContent("music/a.mp3", unknown, []byte{0xFF, 0xFB, 0x90, 0x00}); err != nil || got != "audio/mpeg" {
		t.Errorf("mp3 sin ID3 = %q, %v", got, err)
	}
	for key, head := range map[string][]byte{
		"uploads/a.mov": []byte("PK\x03\x04zipzipzip"),
		"music/a.mp3":   []byte("\x7fELF\x02\x01"),
	} {
		if _, err := CheckUploadContent(key, unknown, head); !errors.Is(err, ErrInvalidUpload) {
			t.Errorf("%s con bytes ajenos: %v", key, err)
		}
	}
}

func TestCheckUploadContent_AcceptsIPhoneMP4WithQuickTimeBrand(t *testing.T) {
	// Primeros bytes de un .MP4 exportado por el iPhone: caja ftyp con marca "qt  ".
	head := []byte("\x00\x00\x00\x14ftypqt  \x00\x00\x00\x00qt  \x00\x00\x13\xf9moov")
	got, err := CheckUploadContent("uploads/a.mp4", "application/octet-stream", head)
	if err != nil || got != "video/mp4" {
		t.Errorf(".mp4 del iPhone = %q, %v", got, err)
	}
}

func TestTooLargeForUpload_LeavesRoomForTheForm(t *testing.T) {
	if TooLargeForUpload("uploads/a.jpg", maxImageBytes) || TooLargeForUpload("uploads/a.jpg", 0) {
		t.Error("rechaza una foto en el tope o sin tamaño declarado")
	}
	if !TooLargeForUpload("uploads/a.jpg", maxImageBytes+1<<20) {
		t.Error("deja pasar una foto 1 MB arriba del tope")
	}
}

func TestMaxUploadBytes_DependsOnTheKind(t *testing.T) {
	if MaxUploadBytes("uploads/a.jpg") != maxImageBytes || MaxUploadBytes("uploads/a.mov") != maxVideoBytes ||
		MaxUploadBytes("music/a.mp3") != maxAudioBytes {
		t.Error("límites por tipo mal asignados")
	}
}
