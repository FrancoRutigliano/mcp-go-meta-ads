package config

import (
	"errors"
	"testing"
)

func TestLoadIdentity(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		enabled bool
		wantErr bool
	}{
		{"apagado", map[string]string{}, false, false},
		{"página e instagram", map[string]string{"META_PAGE_ID": "105233628432336", "META_INSTAGRAM_USER_ID": "17841405909592685"}, true, false},
		{"sólo página", map[string]string{"META_PAGE_ID": "105233628432336"}, true, false},
		{"instagram sin página", map[string]string{"META_INSTAGRAM_USER_ID": "17841405909592685"}, false, true},
		{"no numérico", map[string]string{"META_PAGE_ID": "mashats"}, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := loadIdentity(func(k string) string { return tc.env[k] })
			if tc.wantErr != (err != nil) || (err != nil && !errors.Is(err, ErrInvalidIdentity)) {
				t.Fatalf("err = %v", err)
			}
			if c.Enabled() != tc.enabled {
				t.Fatalf("Enabled = %v", c.Enabled())
			}
		})
	}
}
