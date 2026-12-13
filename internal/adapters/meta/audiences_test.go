package meta

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

const customAudiencesJSON = `{"data":[
 {"id":"52524540392467","name":"COMPRADORES 730","subtype":"WEBSITE","account_id":"331498724",
  "approximate_count_lower_bound":1000,"approximate_count_upper_bound":1200,
  "delivery_status":{"code":200,"description":"La audiencia ya se puede usar."},
  "operation_status":{"code":450,"description":"Está desactualizada."}},
 {"id":"6998622956863","name":"Similar 3%","subtype":"LOOKALIKE","account_id":"331498724",
  "approximate_count_lower_bound":-1,"approximate_count_upper_bound":-1,
  "delivery_status":{"code":200,"description":"ok"},"operation_status":{"code":200,"description":"Normal"}}]}`

const savedAudiencesJSON = `{"data":[{"id":"6116927467263","name":"Promo sombrero",
 "approximate_count_lower_bound":10600000,"approximate_count_upper_bound":12500000}]}`

func TestListAudiences_CustomLookalikeAndSaved(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/act_331498724/customaudiences"):
			w.Write([]byte(customAudiencesJSON))
		case strings.HasSuffix(r.URL.Path, "/act_331498724/saved_audiences"):
			w.Write([]byte(savedAudiencesJSON))
		default:
			t.Errorf("ruta inesperada %s", r.URL.Path)
		}
	})

	got, err := client.ListAudiences(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d públicos: %+v", len(got), got)
	}
	web, similar, saved := got[0], got[1], got[2]
	if web.Kind != domain.AudienceListCustom || web.SizeLow != 1000 || web.SizeHigh != 1200 || !web.Ready || web.Status != "Está desactualizada." {
		t.Errorf("personalizado mal leído: %+v", web)
	}
	if similar.Kind != domain.AudienceListLookalike || similar.SizeKnown() || similar.Status != "" {
		t.Errorf("similar mal leído: %+v", similar)
	}
	if saved.Kind != domain.AudienceListSaved || saved.SizeLow != 10600000 || !saved.Ready {
		t.Errorf("guardado mal leído: %+v", saved)
	}
}

func TestGetCustomAudience_ValidatesIDAndResponse(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"id":"52524540392467","name":"COMPRADORES","subtype":"WEBSITE","account_id":"331498724",
		 "approximate_count_lower_bound":20,"approximate_count_upper_bound":20,"delivery_status":{"code":200}}`))
	})
	a, err := client.GetCustomAudience(context.Background(), "52524540392467")
	if err != nil || a.Name != "COMPRADORES" || a.AccountID != "331498724" || a.Kind != domain.AudienceListCustom {
		t.Fatalf("a = %+v, err = %v", a, err)
	}
	if _, err := client.GetCustomAudience(context.Background(), "1/../x"); domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("id inválido: kind = %q", domain.KindOf(err))
	}
	if _, err := client.GetCustomAudience(context.Background(), "999"); domain.KindOf(err) != domain.KindNotFound {
		t.Errorf("Meta devolvió otro id: kind = %q", domain.KindOf(err))
	}
}

func TestGetAudienceSources_SkipsUnavailablePixels(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/adspixels"):
			w.Write([]byte(`{"data":[{"id":"2168842219931692","is_unavailable":false},{"id":"111","is_unavailable":true}]}`))
		case strings.HasSuffix(r.URL.Path, "/instagram_accounts"):
			w.Write([]byte(`{"data":[{"id":"17841405909592685","username":"mas.hats"}]}`))
		}
	})
	s, err := client.GetAudienceSources(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(s.PixelIDs, ",") != "2168842219931692" || strings.Join(s.InstagramIDs, ",") != "17841405909592685" {
		t.Errorf("fuentes = %+v", s)
	}
}

// captureCreate devuelve un cliente que guarda lo que se manda al crear.
func captureCreate(t *testing.T, reply string) (*Client, *http.Request) {
	t.Helper()
	got := &http.Request{}
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		form := formOf(r)
		*got = *r.Clone(context.Background())
		got.Form = form
		w.Write([]byte(reply))
	})
	return client, got
}

type sentRule struct {
	Inclusions struct {
		Rules []struct {
			EventSources []struct {
				Type string `json:"type"`
				ID   string `json:"id"`
			} `json:"event_sources"`
			RetentionSeconds int `json:"retention_seconds"`
			Filter           struct {
				Filters []struct {
					Field string `json:"field"`
					Value string `json:"value"`
				} `json:"filters"`
			} `json:"filter"`
		} `json:"rules"`
	} `json:"inclusions"`
}

func TestCreateCustomAudience_Rules(t *testing.T) {
	cases := []struct {
		name       string
		in         domain.NewAudience
		sourceType string
		event      string
		seconds    int
	}{
		{"carrito del píxel", domain.NewAudience{Spec: domain.AudienceSpec{Kind: domain.AudienceAddToCart, Days: 30},
			Name: "MCP · carrito", SourceID: "2168842219931692"}, "pixel", "AddToCart", 30 * 86400},
		{"interacción en Instagram", domain.NewAudience{Spec: domain.AudienceSpec{Kind: domain.AudienceIGEngaged, Days: 365},
			Name: "MCP · ig", SourceID: "17841405909592685"}, "ig_business", "ig_business_profile_all", 365 * 86400},
		{"seguidores de Instagram", domain.NewAudience{Spec: domain.AudienceSpec{Kind: domain.AudienceIGFollowers},
			Name: "MCP · seguidores", SourceID: "17841405909592685"}, "ig_business", "INSTAGRAM_PROFILE_FOLLOW", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, got := captureCreate(t, `{"id":"120000000000001"}`)
			id, err := client.CreateCustomAudience(context.Background(), tc.in)
			if err != nil || id != "120000000000001" {
				t.Fatalf("id = %q, err = %v", id, err)
			}
			q := got.Form
			if got.Method != http.MethodPost || !strings.HasSuffix(got.URL.Path, "/act_331498724/customaudiences") || q.Get("name") != tc.in.Name {
				t.Fatalf("%s %s name=%q", got.Method, got.URL.Path, q.Get("name"))
			}
			var rule sentRule
			if err := json.Unmarshal([]byte(q.Get("rule")), &rule); err != nil || len(rule.Inclusions.Rules) != 1 {
				t.Fatalf("rule = %q, err = %v", q.Get("rule"), err)
			}
			r := rule.Inclusions.Rules[0]
			if r.EventSources[0].Type != tc.sourceType || r.EventSources[0].ID != tc.in.SourceID ||
				r.RetentionSeconds != tc.seconds || r.Filter.Filters[0].Value != tc.event {
				t.Errorf("regla mal armada: %+v", r)
			}
			if q.Get("prefill") != "true" {
				t.Error("tiene que llenarse con lo que ya pasó (prefill)")
			}
		})
	}
}

func TestCreateCustomAudience_Lookalike(t *testing.T) {
	client, got := captureCreate(t, `{"id":"120000000000002"}`)
	in := domain.NewAudience{Spec: domain.AudienceSpec{Kind: domain.AudienceLookalike, OriginID: "52524540392467", Country: "AR", Percent: 2},
		Name: "MCP · similar", SourceID: "52524540392467"}
	if _, err := client.CreateCustomAudience(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	q := got.Form
	var spec struct {
		Ratio   float64 `json:"ratio"`
		Country string  `json:"country"`
	}
	if err := json.Unmarshal([]byte(q.Get("lookalike_spec")), &spec); err != nil {
		t.Fatalf("lookalike_spec = %q", q.Get("lookalike_spec"))
	}
	if q.Get("subtype") != "LOOKALIKE" || q.Get("origin_audience_id") != "52524540392467" || spec.Ratio != 0.02 || spec.Country != "AR" {
		t.Errorf("subtype=%q origen=%q spec=%+v", q.Get("subtype"), q.Get("origin_audience_id"), spec)
	}
}

func TestCreateCustomAudience_RejectsBadInput(t *testing.T) {
	client := newTestClient(t, func(http.ResponseWriter, *http.Request) {
		t.Error("no tiene que llamar a Meta")
	})
	for _, in := range []domain.NewAudience{
		{Spec: domain.AudienceSpec{Kind: domain.AudienceVisitors, Days: 999}, Name: "x", SourceID: "1"},
		{Spec: domain.AudienceSpec{Kind: domain.AudienceVisitors, Days: 30}, Name: "", SourceID: "1"},
		{Spec: domain.AudienceSpec{Kind: domain.AudienceVisitors, Days: 30}, Name: "x", SourceID: "1/x"},
		{Spec: domain.AudienceSpec{Kind: domain.AudienceLookalike, OriginID: "1", Country: "AR", Percent: 1}, Name: "x", SourceID: "2"},
	} {
		if _, err := client.CreateCustomAudience(context.Background(), in); domain.KindOf(err) != domain.KindInvalidInput {
			t.Errorf("%+v: kind = %q", in, domain.KindOf(err))
		}
	}
}

func TestCreateCustomAudience_RequiresIDInReply(t *testing.T) {
	client, _ := captureCreate(t, `{"success":true}`)
	in := domain.NewAudience{Spec: domain.AudienceSpec{Kind: domain.AudienceVisitors, Days: 30}, Name: "x", SourceID: "1"}
	if _, err := client.CreateCustomAudience(context.Background(), in); domain.KindOf(err) != domain.KindUpstream {
		t.Errorf("kind = %q", domain.KindOf(err))
	}
}

func TestCreateCustomAudience_KeepsMetasReasonForTheUser(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"message":"Invalid parameter","type":"OAuthException","code":100,"error_subcode":1713007,
		 "error_user_title":"Público de origen muy pequeño","error_user_msg":"El público de origen debe tener al menos 100 personas de un mismo país."}}`))
	})
	in := domain.NewAudience{Spec: domain.AudienceSpec{Kind: domain.AudienceLookalike, OriginID: "5", Country: "AR", Percent: 1}, Name: "x", SourceID: "5"}

	_, err := client.CreateCustomAudience(context.Background(), in)

	msg, ok := domain.MetaUserMessage(err)
	if !ok || msg != "Público de origen muy pequeño: El público de origen debe tener al menos 100 personas de un mismo país." {
		t.Errorf("mensaje = %q, ok = %v (err %v)", msg, ok, err)
	}
	if domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("kind = %q", domain.KindOf(err))
	}
}

func TestMetaUserMessage_AbsentWithoutUserMsg(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"error":{"message":"boom","type":"OAuthException","code":1}}`))
	})
	_, err := client.GetCustomAudience(context.Background(), "5")
	if _, ok := domain.MetaUserMessage(err); ok {
		t.Error("sin error_user_msg no hay mensaje para el usuario")
	}
}

// Un error de Meta con motivo para el usuario cuenta como rechazo explícito
// sólo si es 4xx y no transitorio; si no, puede haberse aplicado.
func TestTranslateError_UserMessageOnlyReclassifiesClearRejections(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		body     string
		wantKind domain.Kind
	}{
		{"400 con motivo", 400, `{"error":{"message":"x","code":100,"error_user_msg":"motivo"}}`, domain.KindInvalidInput},
		{"500 con motivo", 500, `{"error":{"message":"x","code":1,"error_user_msg":"motivo"}}`, domain.KindUpstream},
		{"400 transitorio", 400, `{"error":{"message":"x","code":2,"is_transient":true,"error_user_msg":"motivo"}}`, domain.KindUpstream},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				w.Write([]byte(tc.body))
			})
			in := domain.NewAudience{Spec: domain.AudienceSpec{Kind: domain.AudienceVisitors, Days: 30}, Name: "x", SourceID: "1"}
			_, err := client.CreateCustomAudience(context.Background(), in)
			if domain.KindOf(err) != tc.wantKind {
				t.Errorf("kind = %q, want %q (%v)", domain.KindOf(err), tc.wantKind, err)
			}
			if msg, ok := domain.MetaUserMessage(err); !ok || msg != "motivo" {
				t.Errorf("el motivo tiene que llegar igual: %q %v", msg, ok)
			}
		})
	}
}

func TestListAudiences_MissingSizeIsUnknown(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/customaudiences") {
			w.Write([]byte(`{"data":[{"id":"1","name":"sin datos","subtype":"CUSTOM"}]}`))
			return
		}
		w.Write([]byte(`{"data":[]}`))
	})
	got, err := client.ListAudiences(context.Background())
	if err != nil || len(got) != 1 {
		t.Fatalf("got %+v, err %v", got, err)
	}
	if got[0].SizeKnown() || got[0].Status == "" {
		t.Errorf("sin tamaño ni estado no se puede inventar: %+v", got[0])
	}
}
