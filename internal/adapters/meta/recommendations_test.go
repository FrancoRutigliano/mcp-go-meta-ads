package meta

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestGetRecommendations_ParsesDocumentedShape(t *testing.T) {
	var gotPath string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Write([]byte(`{"data":[{"recommendations":[
			{"recommendation_signature":"sig1","recommendation_stage":"mid_flight_recommendation",
			 "recommendation_time":"2026-12-10T12:00:00+0000","type":"BUDGET_LIMITED",
			 "object_ids":["c1","as2"],
			 "recommendation_content":{"lift_estimate":"Hasta 12% más resultados","body":"Subí el presupuesto","opportunity_score_lift":"8"},
			 "url":"https://adsmanager.facebook.com/x"},
			{"type":"CREATIVE_FATIGUE","opportunity_score_lift":3,"recommendation_content":{"body":"Renová el creativo"}}
		]}]}`))
	})

	recs, err := client.GetRecommendations(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasSuffix(gotPath, "/act_331498724/recommendations") {
		t.Errorf("path = %q", gotPath)
	}
	if len(recs) != 2 {
		t.Fatalf("esperaba 2 recomendaciones, vinieron %d", len(recs))
	}
	r := recs[0]
	if r.Type != "BUDGET_LIMITED" || r.Body != "Subí el presupuesto" || r.LiftEstimate != "Hasta 12% más resultados" ||
		r.ScoreLift != "8" || r.URL == "" || len(r.ObjectIDs) != 2 || r.Stage != "mid_flight_recommendation" {
		t.Errorf("recomendación mal leída: %+v", r)
	}
	if !r.CreatedAt.Equal(time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)) {
		t.Errorf("CreatedAt = %v", r.CreatedAt)
	}
	// opportunity_score_lift fuera de recommendation_content y como número.
	if recs[1].ScoreLift != "3" {
		t.Errorf("ScoreLift = %q, want 3", recs[1].ScoreLift)
	}
}

// Una cuenta sin recomendaciones devuelve {"data":[]}: es una lista vacía, no un error.
func TestGetRecommendations_EmptyIsNotAnError(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[]}`))
	})

	recs, err := client.GetRecommendations(context.Background())
	if err != nil || len(recs) != 0 {
		t.Errorf("got %v, %v; want vacío sin error", recs, err)
	}
}

func TestGetOpportunityScore(t *testing.T) {
	cases := []struct {
		name string
		body string
		want *float64
	}{
		{"número", `{"id":"act_331498724","opportunity_score":72.5}`, ptrFloat(72.5)},
		{"string", `{"id":"act_331498724","opportunity_score":"64"}`, ptrFloat(64)},
		{"ausente", `{"id":"act_331498724"}`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotFields string
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				gotFields = r.URL.Query().Get("fields")
				w.Write([]byte(tc.body))
			})

			got, err := client.GetOpportunityScore(context.Background())
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if gotFields != "opportunity_score" {
				t.Errorf("fields = %q", gotFields)
			}
			if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
				t.Errorf("score = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestGetOpportunityScore_UnreadableIsError(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"opportunity_score":"alto"}`))
	})

	if _, err := client.GetOpportunityScore(context.Background()); err == nil {
		t.Error("un puntaje ilegible debe ser error, no un cero")
	}
}

func ptrFloat(v float64) *float64 { return &v }

func TestScoreLiftOf_OnlyNumbers(t *testing.T) {
	cases := map[string]string{
		`8`:      "8",
		`"8"`:    "8",
		`"12.5"`: "12.5",
		`0`:      "0",
		`null`:   "",
		`""`:     "",
		`{}`:     "",
		`[8]`:    "",
		`true`:   "",
		`"alto"`: "",
		``:       "",
	}
	for raw, want := range cases {
		if got := scoreLiftOf(json.RawMessage(raw)); got != want {
			t.Errorf("scoreLiftOf(%s) = %q, want %q", raw, got, want)
		}
	}
}

func TestParseRecommendationTime_Formats(t *testing.T) {
	want := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for _, s := range []string{"2026-12-10T12:00:00+0000", "2026-12-10T12:00:00Z", "2026-12-10T09:00:00-03:00"} {
		if got := parseRecommendationTime(s); !got.Equal(want) {
			t.Errorf("parseRecommendationTime(%q) = %v", s, got)
		}
	}
	if !parseRecommendationTime("ayer").IsZero() {
		t.Error("una fecha ilegible debe quedar sin fecha")
	}
}

// Las recomendaciones se leen paginadas, como el resto de las colecciones.
func TestGetRecommendations_FollowsPagination(t *testing.T) {
	calls := 0
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Query().Get("after") == "" {
			w.Write([]byte(`{"data":[{"recommendations":[{"type":"MUSIC"}]}],"paging":{"cursors":{"after":"p2"},"next":"https://graph.facebook.com/x"}}`))
			return
		}
		w.Write([]byte(`{"data":[{"recommendations":[]},{"recommendations":[{"type":"MULTI_TEXT"}]}]}`))
	})

	recs, err := client.GetRecommendations(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls != 2 || len(recs) != 2 || recs[1].Type != "MULTI_TEXT" {
		t.Errorf("calls=%d recs=%+v", calls, recs)
	}
}
