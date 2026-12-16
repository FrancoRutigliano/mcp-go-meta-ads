package mailevent

import (
	"testing"
	"time"
)

func TestParseKind(t *testing.T) {
	cases := map[string]struct {
		kind  Kind
		known bool
	}{
		"email.delivered":      {Delivered, true},
		"email.opened":         {Opened, true},
		"email.clicked":        {Clicked, true},
		"email.bounced":        {Bounced, true},
		"email.complained":     {Complained, true},
		"email.received":       {"", false},
		"contact.created":      {"", false},
		"domain.updated":       {"", false},
		"email.delivered.raro": {"", false},
	}
	for raw, want := range cases {
		k, ok := ParseKind(raw)
		if k != want.kind || ok != want.known {
			t.Errorf("%s = %q, %v; quería %q, %v", raw, k, ok, want.kind, want.known)
		}
	}
}

func TestEventValidate(t *testing.T) {
	at := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	ok := Event{ID: "msg_1", EmailID: "4ef9a417", Kind: Opened, At: at}
	if err := ok.Validate(); err != nil {
		t.Fatalf("válido: %v", err)
	}
	bad := map[string]Event{
		"sin id":       {EmailID: "x", Kind: Opened, At: at},
		"sin mail":     {ID: "x", Kind: Opened, At: at},
		"sin tipo":     {ID: "x", EmailID: "x", At: at},
		"sin fecha":    {ID: "x", EmailID: "x", Kind: Opened},
		"id muy largo": {ID: string(make([]byte, 300)), EmailID: "x", Kind: Opened, At: at},
	}
	for name, e := range bad {
		if e.Validate() == nil {
			t.Errorf("%s: tendría que fallar", name)
		}
	}
}

// Una queja o un rebote permanente da de baja la dirección; un rebote
// temporal o una apertura no.
func TestStopsMailing(t *testing.T) {
	cases := []struct {
		e    Event
		want bool
	}{
		{Event{Kind: Complained}, true},
		{Event{Kind: Bounced, BounceType: "Permanent"}, true},
		{Event{Kind: Bounced, BounceType: "permanent"}, true},
		{Event{Kind: Bounced, BounceType: "Temporary"}, false},
		{Event{Kind: Bounced}, false},
		{Event{Kind: Opened}, false},
		{Event{Kind: Delivered}, false},
	}
	for _, c := range cases {
		if got := c.e.StopsMailing(); got != c.want {
			t.Errorf("%+v = %v, quería %v", c.e, got, c.want)
		}
	}
}
