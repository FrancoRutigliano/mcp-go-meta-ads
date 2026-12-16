package creative

import (
	"errors"
	"testing"
	"time"
)

func TestMixRequest_ValidateAcceptsMusicAndVoice(t *testing.T) {
	ok := []MixRequest{
		{RecommendationID: 13, Mode: AudioMusic, MusicKey: "music/playa-01.mp3"},
		{RecommendationID: 13, Mode: AudioVoice},
		{RecommendationID: 13, Mode: AudioVoice, MusicKey: "music/suave.mp3"},
		MixRequest{RecommendationID: 13, Mode: " Music ", MusicKey: " music/a.mp3 "}.Normalize(),
	}
	for _, r := range ok {
		if err := r.Validate(); err != nil {
			t.Errorf("%+v: %v", r, err)
		}
	}
}

func TestMixRequest_ValidateRejectsBadRequests(t *testing.T) {
	bad := []MixRequest{
		{RecommendationID: 0, Mode: AudioMusic, MusicKey: "music/a.mp3"},
		{RecommendationID: 13, Mode: AudioMusic},
		{RecommendationID: 13, Mode: "karaoke", MusicKey: "music/a.mp3"},
		{RecommendationID: 13, Mode: AudioMusic, MusicKey: "audio/13/voice.mp3"},
		{RecommendationID: 13, Mode: AudioVoice, MusicKey: "test/a.mp3"},
	}
	for _, r := range bad {
		if err := r.Validate(); !errors.Is(err, ErrInvalidMix) {
			t.Errorf("%+v: err = %v, quiero ErrInvalidMix", r, err)
		}
	}
	if err := (MixRequest{RecommendationID: 1, Mode: AudioMusic, MusicKey: "music/../x"}).Validate(); !errors.Is(err, ErrInvalidKey) {
		t.Errorf("ruta relativa: err = %v, quiero ErrInvalidKey", err)
	}
}

func TestMixRequest_TracksPutVoiceFirstAndMusicUnder(t *testing.T) {
	voice := MixRequest{RecommendationID: 7, Mode: AudioVoice, MusicKey: "music/a.mp3"}.Tracks()
	if len(voice) != 2 || voice[0].Key != "audio/7/voice.mp3" || !voice[0].Voice || voice[0].Loop {
		t.Fatalf("voz = %+v", voice)
	}
	if voice[1].Key != "music/a.mp3" || voice[1].Volume != BedVolume || !voice[1].Loop {
		t.Fatalf("música de fondo = %+v", voice[1])
	}
	music := MixRequest{RecommendationID: 7, Mode: AudioMusic, MusicKey: "music/a.mp3"}.Tracks()
	if len(music) != 1 || music[0].Volume != MusicVolume || !music[0].Loop || music[0].Voice {
		t.Fatalf("música = %+v", music)
	}
	if only := (MixRequest{RecommendationID: 7, Mode: AudioVoice}).Tracks(); len(only) != 1 {
		t.Fatalf("voz sola = %+v", only)
	}
}

func TestMixSpec_FadeNeverPassesHalfTheVideo(t *testing.T) {
	start, length := MixSpec{Duration: 15 * time.Second}.Fade()
	if start != 14*time.Second || length != FadeOut {
		t.Errorf("15 s: start=%s length=%s", start, length)
	}
	start, length = MixSpec{Duration: 1200 * time.Millisecond}.Fade()
	if start != 600*time.Millisecond || length != 600*time.Millisecond {
		t.Errorf("1,2 s: start=%s length=%s", start, length)
	}
}

func TestMixSpec_Validate(t *testing.T) {
	good := MixSpec{VideoPath: "v.mp4", OutPath: "o.mp4", Duration: 10 * time.Second,
		Tracks: []MixTrack{{Path: "a.mp3", Volume: 1}}}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, s := range []MixSpec{
		{OutPath: "o", Duration: time.Second, Tracks: good.Tracks},
		{VideoPath: "v", OutPath: "o", Duration: time.Second},
		{VideoPath: "v", OutPath: "o", Duration: 0, Tracks: good.Tracks},
		{VideoPath: "v", OutPath: "o", Duration: time.Hour, Tracks: good.Tracks},
		{VideoPath: "v", OutPath: "o", Duration: time.Second, Tracks: []MixTrack{{Path: "a", Volume: 3}}},
	} {
		if err := s.Validate(); !errors.Is(err, ErrInvalidMix) {
			t.Errorf("%+v: err = %v", s, err)
		}
	}
}

func TestCheckVideoAndTrack(t *testing.T) {
	if err := CheckVideo(MediaInfo{Duration: 10 * time.Second, HasVideo: true}); err != nil {
		t.Fatal(err)
	}
	if err := CheckVideo(MediaInfo{Duration: 10 * time.Second, HasAudio: true}); !errors.Is(err, ErrNoVideoStream) {
		t.Errorf("sin imagen: %v", err)
	}
	if err := CheckVideo(MediaInfo{Duration: 4 * time.Minute, HasVideo: true}); !errors.Is(err, ErrMediaTooLong) {
		t.Errorf("largo: %v", err)
	}
	voice := TrackSource{Key: "audio/1/voice.mp3", Voice: true}
	if err := CheckTrack(voice, MediaInfo{Duration: 10400 * time.Millisecond, HasAudio: true}, 10*time.Second); err != nil {
		t.Errorf("voz dentro del margen: %v", err)
	}
	if err := CheckTrack(voice, MediaInfo{Duration: 12 * time.Second, HasAudio: true}, 10*time.Second); !errors.Is(err, ErrVoiceTooLong) {
		t.Errorf("voz larga: %v", err)
	}
	music := TrackSource{Key: "music/a.mp3", Loop: true}
	if err := CheckTrack(music, MediaInfo{Duration: time.Minute, HasAudio: true}, 10*time.Second); err != nil {
		t.Errorf("música larga se corta, no falla: %v", err)
	}
	if err := CheckTrack(music, MediaInfo{Duration: time.Minute}, 10*time.Second); !errors.Is(err, ErrNoAudioStream) {
		t.Errorf("sin audio: %v", err)
	}
}
