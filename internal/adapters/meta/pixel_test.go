package meta

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestGetPixelHourly_FlattensHourlyBuckets(t *testing.T) {
	var gotPath string
	var gotQuery map[string]string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		q := formOf(r)
		gotQuery = map[string]string{"aggregation": q.Get("aggregation"), "start_time": q.Get("start_time"), "end_time": q.Get("end_time")}
		w.Write([]byte(`{"data":[
			{"start_time":"2026-12-13T15:00:00+0000","aggregation":"event","data":[{"value":"PageView","count":4},{"value":"AddToCart","count":1}]},
			{"start_time":"2026-12-13T16:00:00+0000","aggregation":"event","data":[{"value":"Purchase","count":2}]}
		]}`))
	})
	since := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)
	until := since.Add(7 * 24 * time.Hour)

	got, truncated, err := client.GetPixelHourly(context.Background(), "2168842219931692", since, until)

	if err != nil || truncated {
		t.Fatalf("err = %v, truncated = %v", err, truncated)
	}
	if !strings.HasSuffix(gotPath, "/2168842219931692/stats") {
		t.Errorf("path = %s", gotPath)
	}
	if gotQuery["aggregation"] != "event" || gotQuery["start_time"] != "1796655600" || gotQuery["end_time"] != "1797260400" {
		t.Errorf("query = %v", gotQuery)
	}
	if len(got) != 3 {
		t.Fatalf("filas = %d", len(got))
	}
	first := got[0]
	if first.Event != "PageView" || first.Count != 4 || !first.Start.Equal(time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)) {
		t.Errorf("primera fila = %+v", first)
	}
	if got[2].Event != "Purchase" || got[2].Count != 2 {
		t.Errorf("última fila = %+v", got[2])
	}
}

func TestGetPixelHourly_RejectsBadPixelID(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("no tiene que llamar a Meta")
	})
	if _, _, err := client.GetPixelHourly(context.Background(), "../act_1", time.Now().Add(-time.Hour), time.Now()); err == nil {
		t.Fatal("un id inválido tiene que fallar")
	}
}
