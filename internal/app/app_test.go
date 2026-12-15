package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// fakeReader es un doble de ports.MetaReader que registra la query recibida y
// devuelve datos/errores predefinidos.
type fakeReader struct {
	campaigns      []domain.Campaign
	campaign       domain.Campaign
	insights       []domain.Insight
	breakdown      domain.AudienceBreakdown
	ads            []domain.AdInsight
	adSets         []domain.AdSet
	adSet          domain.AdSet
	ad             domain.Ad
	adCopy         domain.AdCopy
	adCopyErr      error
	adSetAds       []domain.Ad
	adSetAdsErr    error
	audiences      []domain.AudienceInfo
	audience       domain.AudienceInfo
	sources        domain.AudienceSources
	gotAudienceID  string
	targeting      domain.AdSetTargeting
	options        []domain.TargetingOption
	gotSearch      domain.TargetingSearch
	audienceByID   map[string]domain.AudienceInfo
	listedAdSets   []domain.AdSet
	listErr        error
	campaignsErr   error
	recs           []domain.Recommendation
	recsErr        error
	score          *float64
	scoreErr       error
	account        domain.AccountInfo
	accountErr     error
	adIssues       []domain.AdIssue
	adIssuesErr    error
	activities     []domain.Activity
	activitiesErr  error
	gotSince       time.Time
	adSetIns       []domain.AdSetInsight
	daily          []domain.DailyPoint
	dailyTruncated bool
	err            error
	gotAdSetQ      domain.AdSetQuery
	gotAdSetInsQ   domain.AdSetInsightQuery
	gotDailyQ      domain.DailyQuery
	gotCampaignQ   domain.CampaignQuery
	gotInsightQ    domain.InsightQuery
	gotAudienceQ   domain.AudienceQuery
	gotAdQ         domain.AdQuery
	called         bool
}

func (f *fakeReader) ListCampaigns(_ context.Context, q domain.CampaignQuery) ([]domain.Campaign, error) {
	f.called = true
	f.gotCampaignQ = q
	if f.campaignsErr != nil {
		return nil, f.campaignsErr
	}
	if q.OnlyActive {
		return activeOnly(f.campaigns), f.err
	}
	return f.campaigns, f.err
}

func (f *fakeReader) GetInsights(_ context.Context, q domain.InsightQuery) ([]domain.Insight, error) {
	f.called = true
	f.gotInsightQ = q
	return f.insights, f.err
}

func (f *fakeReader) GetAudienceBreakdown(_ context.Context, q domain.AudienceQuery) (domain.AudienceBreakdown, error) {
	f.called = true
	f.gotAudienceQ = q
	return f.breakdown, f.err
}

func (f *fakeReader) GetAdInsights(_ context.Context, q domain.AdQuery) ([]domain.AdInsight, error) {
	f.called = true
	f.gotAdQ = q
	return f.ads, f.err
}

func (f *fakeReader) GetAdSets(_ context.Context, _ string) ([]domain.AdSet, error) {
	f.called = true
	return f.adSets, f.err
}

func (f *fakeReader) GetAdSet(_ context.Context, _ string) (domain.AdSet, error) {
	f.called = true
	return f.adSet, f.err
}

func (f *fakeReader) GetAd(_ context.Context, _ string) (domain.Ad, error) {
	f.called = true
	return f.ad, f.err
}

func (f *fakeReader) GetAdCopy(_ context.Context, _ string) (domain.AdCopy, error) {
	f.called = true
	if f.adCopyErr != nil {
		return domain.AdCopy{}, f.adCopyErr
	}
	return f.adCopy, f.err
}

func (f *fakeReader) ListAdSetAds(context.Context, string) ([]domain.Ad, error) {
	f.called = true
	if f.adSetAdsErr != nil {
		return nil, f.adSetAdsErr
	}
	return f.adSetAds, f.err
}

func (f *fakeReader) ListAudiences(context.Context) ([]domain.AudienceInfo, error) {
	f.called = true
	return f.audiences, f.err
}

func (f *fakeReader) GetCustomAudience(_ context.Context, id string) (domain.AudienceInfo, error) {
	f.called = true
	f.gotAudienceID = id
	if a, ok := f.audienceByID[id]; ok {
		return a, f.err
	}
	return f.audience, f.err
}

func (f *fakeReader) GetAdSetTargeting(context.Context, string) (domain.AdSetTargeting, error) {
	f.called = true
	return f.targeting, f.err
}

func (f *fakeReader) SearchTargeting(_ context.Context, s domain.TargetingSearch) ([]domain.TargetingOption, error) {
	f.called = true
	f.gotSearch = s
	return f.options, f.err
}

func (f *fakeReader) GetAudienceSources(context.Context) (domain.AudienceSources, error) {
	f.called = true
	return f.sources, f.err
}

func (f *fakeReader) ListAdSets(_ context.Context, q domain.AdSetQuery) ([]domain.AdSet, error) {
	f.called = true
	f.gotAdSetQ = q
	return f.listedAdSets, f.listErr
}

func (f *fakeReader) GetAdSetInsights(_ context.Context, q domain.AdSetInsightQuery) ([]domain.AdSetInsight, error) {
	f.called = true
	f.gotAdSetInsQ = q
	return f.adSetIns, f.err
}

func (f *fakeReader) GetRecommendations(context.Context) ([]domain.Recommendation, error) {
	f.called = true
	return f.recs, f.recsErr
}

func (f *fakeReader) GetOpportunityScore(context.Context) (*float64, error) {
	f.called = true
	return f.score, f.scoreErr
}

func (f *fakeReader) GetAccountInfo(context.Context) (domain.AccountInfo, error) {
	f.called = true
	return f.account, f.accountErr
}

func (f *fakeReader) ListAdIssues(context.Context) ([]domain.AdIssue, error) {
	f.called = true
	return f.adIssues, f.adIssuesErr
}

func (f *fakeReader) ListActivities(_ context.Context, since time.Time) ([]domain.Activity, error) {
	f.called = true
	f.gotSince = since
	return f.activities, f.activitiesErr
}

func (f *fakeReader) GetDailyInsights(_ context.Context, q domain.DailyQuery) (domain.DailySeries, error) {
	f.called = true
	f.gotDailyQ = q
	return domain.DailySeries{Points: f.daily, Truncated: f.dailyTruncated}, f.err
}

func (f *fakeReader) GetCampaign(_ context.Context, id string) (domain.Campaign, error) {
	f.called = true
	return f.campaign, f.err
}

// helpers de umbrales/suficiencia por defecto para construir casos de uso.
func defThresholds() domain.Thresholds         { return domain.DefaultThresholds() }
func defSufficiency() domain.SufficiencyPolicy { return domain.DefaultSufficiency() }

func fixedClock(t time.Time) func() time.Time {
	return func() time.Time { return t }
}

func TestListCampaigns_AppliesDefaultLimit(t *testing.T) {
	fake := &fakeReader{}
	uc := NewListCampaigns(fake)

	_, err := uc.Execute(context.Background(), true, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if fake.gotCampaignQ.Limit != DefaultCampaignLimit {
		t.Errorf("Limit = %d, want default %d", fake.gotCampaignQ.Limit, DefaultCampaignLimit)
	}
	if !fake.gotCampaignQ.OnlyActive {
		t.Errorf("OnlyActive should pass through as true")
	}
}

func TestListCampaigns_RespectsExplicitLimit(t *testing.T) {
	fake := &fakeReader{}
	uc := NewListCampaigns(fake)

	if _, err := uc.Execute(context.Background(), false, 10); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if fake.gotCampaignQ.Limit != 10 {
		t.Errorf("Limit = %d, want 10", fake.gotCampaignQ.Limit)
	}
}

func TestListCampaigns_PropagatesError(t *testing.T) {
	sentinel := domain.NewError(domain.KindUpstream, "meta.ListCampaigns", errors.New("boom"))
	fake := &fakeReader{err: sentinel}
	uc := NewListCampaigns(fake)

	_, err := uc.Execute(context.Background(), false, 0)
	if domain.KindOf(err) != domain.KindUpstream {
		t.Errorf("expected upstream kind, got %v", err)
	}
}

func TestGetInsights_AppliesDefault30DayRange(t *testing.T) {
	now := time.Date(2026, 6, 23, 15, 0, 0, 0, time.UTC)
	fake := &fakeReader{}
	uc := NewGetInsightsWithClock(fake, defThresholds(), defSufficiency(), fixedClock(now))

	_, applied, err := uc.Execute(context.Background(), "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	wantUntil := time.Date(2026, 6, 23, 0, 0, 0, 0, time.UTC)
	wantSince := wantUntil.AddDate(0, 0, -defaultInsightDays)
	if !applied.Since.Equal(wantSince) || !applied.Until.Equal(wantUntil) {
		t.Errorf("applied range = [%v, %v], want [%v, %v]",
			applied.Since, applied.Until, wantSince, wantUntil)
	}
	// La query al reader debe llevar el mismo rango por defecto.
	if !fake.gotInsightQ.Range.Since.Equal(wantSince) {
		t.Errorf("reader range.Since = %v, want %v", fake.gotInsightQ.Range.Since, wantSince)
	}
}

func TestGetInsights_RejectsInvalidRangeWithoutCallingReader(t *testing.T) {
	fake := &fakeReader{}
	uc := NewGetInsights(fake, defThresholds(), defSufficiency())

	bad := &domain.DateRange{
		Since: time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC),
		Until: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), // invertido
	}
	_, _, err := uc.Execute(context.Background(), "123", bad)

	if domain.KindOf(err) != domain.KindInvalidInput {
		t.Errorf("expected invalid_input, got %v", err)
	}
	if fake.called {
		t.Errorf("reader must NOT be called on invalid input")
	}
}

func TestGetInsights_PassesThroughCampaignAndRange(t *testing.T) {
	fake := &fakeReader{}
	uc := NewGetInsights(fake, defThresholds(), defSufficiency())

	rng := &domain.DateRange{
		Since: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		Until: time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC),
	}
	if _, _, err := uc.Execute(context.Background(), "6960821349863", rng); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if fake.gotInsightQ.CampaignID != "6960821349863" {
		t.Errorf("campaignID not passed through: %q", fake.gotInsightQ.CampaignID)
	}
	if !fake.gotInsightQ.Range.Since.Equal(rng.Since) {
		t.Errorf("range not passed through")
	}
}
