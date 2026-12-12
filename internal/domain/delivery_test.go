package domain

import (
	"testing"
	"time"
)

func TestAdSet_ConclusionsArePreliminaryWhileLearning(t *testing.T) {
	cases := []struct {
		status LearningStatus
		want   bool
	}{
		{LearningInProgress, true},
		{LearningLimited, true},
		{LearningSuccess, false},
		{LearningUnknown, false},
	}
	for _, c := range cases {
		set := AdSet{Learning: LearningInfo{Status: c.status}}
		if got := set.ConclusionsArePreliminary(); got != c.want {
			t.Errorf("status %q: ConclusionsArePreliminary = %v, want %v", c.status, got, c.want)
		}
	}
}

func TestInsightLevel_Valid(t *testing.T) {
	for _, l := range []InsightLevel{LevelCampaignInsights, LevelAdSetInsights, LevelAdInsights} {
		if !l.Valid() {
			t.Errorf("%q debería ser válido", l)
		}
	}
	if InsightLevel("account").Valid() {
		t.Error("account no es un nivel soportado")
	}
}

func TestDailyQuery_Validate(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 5, d, 0, 0, 0, 0, time.UTC) }
	ok := DailyQuery{Level: LevelAdSetInsights, Range: DateRange{Since: day(1), Until: day(30)}}

	if err := ok.Validate(); err != nil {
		t.Fatalf("query válida rechazada: %v", err)
	}

	badLevel := ok
	badLevel.Level = "account"
	if KindOf(badLevel.Validate()) != KindInvalidInput {
		t.Error("un nivel inválido debe ser invalid_input")
	}

	badRange := ok
	badRange.Range = DateRange{Since: day(30), Until: day(1)}
	if KindOf(badRange.Validate()) != KindInvalidInput {
		t.Error("un rango invertido debe ser invalid_input")
	}

	tooLong := ok
	tooLong.Range = DateRange{Since: day(1), Until: day(1).AddDate(0, 0, MaxDailyRangeDays)}
	if KindOf(tooLong.Validate()) != KindInvalidInput {
		t.Errorf("más de %d días debe ser invalid_input", MaxDailyRangeDays)
	}
}
