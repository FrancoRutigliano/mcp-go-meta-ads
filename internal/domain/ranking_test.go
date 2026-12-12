package domain

import "testing"

func TestAdRankings_HasData(t *testing.T) {
	cases := []struct {
		name string
		r    AdRankings
		want bool
	}{
		{"vacío", AdRankings{}, false},
		{"todo desconocido", AdRankings{Quality: RankingUnknown, Engagement: RankingUnknown, Conversion: RankingUnknown}, false},
		{"uno con dato", AdRankings{Quality: RankingAboveAverage, Engagement: RankingUnknown}, true},
	}
	for _, tc := range cases {
		if got := tc.r.HasData(); got != tc.want {
			t.Errorf("%s: HasData = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestRanking_IsBelowAverage(t *testing.T) {
	for _, r := range []Ranking{RankingBelowAverage35, RankingBelowAverage20, RankingBelowAverage10} {
		if !r.IsBelowAverage() {
			t.Errorf("%q debería ser bajo el promedio", r)
		}
	}
	for _, r := range []Ranking{RankingAboveAverage, RankingAverage, RankingUnknown, ""} {
		if r.IsBelowAverage() {
			t.Errorf("%q no debería ser bajo el promedio", r)
		}
	}
}
