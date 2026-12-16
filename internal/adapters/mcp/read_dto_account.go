package mcp

import (
	"time"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

// DTOs JSON del diagnóstico, el píxel, las recomendaciones de Meta, los
// públicos y la segmentación (DECISIONES.md #52).

var findingCodes = map[app.FindingKind]string{
	app.FindingAccountInactive:        "account_inactive",
	app.FindingAccountPayment:         "account_payment",
	app.FindingSpendCapReached:        "spend_cap_reached",
	app.FindingSpendCapNear:           "spend_cap_near",
	app.FindingNoActiveCampaigns:      "no_active_campaigns",
	app.FindingAdIssue:                "ad_issue",
	app.FindingLearningLimited:        "learning_limited",
	app.FindingDeliveryRecommendation: "delivery_recommendation",
}

type accountDTO struct {
	Name          string   `json:"name"`
	Status        int      `json:"status"` // account_status de Meta; 1 es activa
	StatusText    string   `json:"status_text"`
	DisableReason int      `json:"disable_reason"`
	SpendCap      *float64 `json:"spend_cap"`
	AmountSpent   float64  `json:"amount_spent"`
	Currency      string   `json:"currency"`
}

type findingDTO struct {
	Code     string   `json:"code"`
	Severity string   `json:"severity"` // blocker o warning
	Message  string   `json:"message"`
	AdID     string   `json:"ad_id,omitempty"`
	AdSets   []string `json:"adsets,omitempty"`
}

type activityDTO struct {
	Time        *time.Time `json:"time"`
	Type        string     `json:"type"`
	Description string     `json:"description"`
	ObjectName  string     `json:"object_name"`
	OldValue    string     `json:"old_value,omitempty"`
	NewValue    string     `json:"new_value,omitempty"`
}

type diagnosisDTO struct {
	Account accountDTO `json:"account"`
	// ActiveCampaigns y TotalCampaigns son null si no se pudieron leer.
	ActiveCampaigns *int         `json:"active_campaigns"`
	TotalCampaigns  *int         `json:"total_campaigns"`
	TotalTruncated  bool         `json:"total_truncated"`
	Findings        []findingDTO `json:"findings"`
	// AdIssuesOmitted son los anuncios con problemas que no entran en la lista.
	AdIssuesOmitted   int           `json:"ad_issues_omitted"`
	RecentChanges     []activityDTO `json:"recent_changes"`
	RecentChangesDays int           `json:"recent_changes_days"`
	Unavailable       []string      `json:"unavailable"`
}

func toDiagnosisDTO(d app.AccountDiagnosis) diagnosisDTO {
	a := d.Account
	out := diagnosisDTO{
		Account: accountDTO{Name: a.Name, Status: int(a.Status), StatusText: accountStatusText(a.Status), DisableReason: a.DisableReason,
			SpendCap: moneyPtr(a.SpendCap), AmountSpent: pesos(a.AmountSpent), Currency: a.Currency},
		ActiveCampaigns: countOrNil(d.ActiveCampaigns), TotalCampaigns: countOrNil(d.TotalCampaigns), TotalTruncated: d.TotalTruncated,
		RecentChangesDays: app.DiagnosisLookbackDays,
		Findings:          make([]findingDTO, 0, len(d.Findings)), RecentChanges: toActivityDTOs(d.RecentChanges),
		Unavailable: nonNil(d.Unavailable),
	}
	issues := 0
	for _, f := range d.Findings {
		if f.Kind == app.FindingAdIssue {
			issues++
			if issues > maxIssuesShown {
				out.AdIssuesOmitted++
				continue
			}
		}
		fd := findingDTO{Code: findingCodes[f.Kind], Severity: "warning", Message: findingText(f), AdSets: f.AdSets}
		if f.Severity == app.SeverityBlocker {
			fd.Severity = "blocker"
		}
		if f.AdIssue != nil {
			fd.AdID = f.AdIssue.AdID
		}
		out.Findings = append(out.Findings, fd)
	}
	return out
}

func toActivityDTOs(as []domain.Activity) []activityDTO {
	out := make([]activityDTO, 0, len(as))
	for _, a := range as {
		d := activityDTO{Type: a.Type, Description: a.Description, ObjectName: a.ObjectName,
			OldValue: a.OldValue, NewValue: a.NewValue}
		if !a.Time.IsZero() {
			t := a.Time
			d.Time = &t
		}
		out = append(out, d)
	}
	return out
}

type metaRecDTO struct {
	Type         string         `json:"type"`
	TypeText     string         `json:"type_text"`
	Stage        string         `json:"stage"`
	Body         string         `json:"body"`
	LiftEstimate string         `json:"lift_estimate,omitempty"`
	ScoreLift    string         `json:"score_lift,omitempty"`
	Targets      []targetRefDTO `json:"targets"`
	URL          string         `json:"url,omitempty"`
	CreatedAt    *time.Time     `json:"created_at"`
}

type targetRefDTO struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

type metaRecsDTO struct {
	OpportunityScore *float64     `json:"opportunity_score"`
	ScoreUnavailable bool         `json:"score_unavailable"`
	Recommendations  []metaRecDTO `json:"recommendations"`
}

func toMetaRecsDTO(rep app.RecommendationReport) metaRecsDTO {
	out := metaRecsDTO{OpportunityScore: rep.Score, ScoreUnavailable: rep.ScoreUnavailable,
		Recommendations: make([]metaRecDTO, 0, len(rep.Items))}
	for _, r := range rep.Items {
		d := metaRecDTO{Type: r.Type, TypeText: recommendationTypeES(r.Type), Stage: r.Stage, Body: r.Body, LiftEstimate: r.LiftEstimate,
			ScoreLift: r.ScoreLift, URL: r.URL, Targets: make([]targetRefDTO, 0, len(r.ObjectIDs))}
		for _, id := range r.ObjectIDs {
			d.Targets = append(d.Targets, targetRefDTO{ID: id, Name: rep.CampaignNames[id]})
		}
		if !r.CreatedAt.IsZero() {
			t := r.CreatedAt
			d.CreatedAt = &t
		}
		out.Recommendations = append(out.Recommendations, d)
	}
	return out
}

type pixelWindowDTO struct {
	Label     string `json:"label"`
	Hours     int    `json:"hours"`
	PageView  int    `json:"page_view"`
	AddToCart int    `json:"add_to_cart"`
	Purchase  int    `json:"purchase"`
}

type pixelDTO struct {
	PixelID   string           `json:"pixel_id"`
	Scope     string           `json:"scope"`
	Truncated bool             `json:"truncated"`
	Windows   []pixelWindowDTO `json:"windows"`
}

func toPixelDTO(s app.PixelStats) pixelDTO {
	out := pixelDTO{PixelID: s.PixelID, Scope: "todo el tráfico de la web, no sólo el de anuncios", Truncated: s.Truncated, Windows: make([]pixelWindowDTO, 0, len(s.Windows))}
	for _, w := range s.Windows {
		out.Windows = append(out.Windows, pixelWindowDTO{Label: w.Label, Hours: w.Hours,
			PageView: w.Counts.PageView, AddToCart: w.Counts.AddToCart, Purchase: w.Counts.Purchase})
	}
	return out
}

// sizeDTO es un tamaño aproximado; nil si Meta no lo informa.
func sizeDTO(low, high int64) map[string]int64 {
	if low < 0 {
		return nil
	}
	return map[string]int64{"low": low, "high": high}
}

type audienceDTO struct {
	ID      string           `json:"id"`
	Name    string           `json:"name"`
	Kind    string           `json:"kind"`
	Subtype string           `json:"subtype"`
	Size    map[string]int64 `json:"size"`
	// Under1000: Meta no da el número de los públicos chicos, sólo un piso.
	Under1000 bool   `json:"under_1000"`
	Ready     bool   `json:"ready"`
	Status    string `json:"status,omitempty"`
}

func toAudienceDTOs(as []domain.AudienceInfo) []audienceDTO {
	out := make([]audienceDTO, 0, len(as))
	for _, a := range as {
		d := audienceDTO{ID: a.ID, Name: a.Name, Kind: string(a.Kind), Subtype: a.Subtype,
			Ready: a.Ready, Status: a.Status}
		switch {
		case a.SizeKnown() && a.SizeHigh <= smallAudienceFloor:
			d.Under1000 = true
		case a.SizeKnown():
			d.Size = sizeDTO(a.SizeLow, a.SizeHigh)
		}
		out = append(out, d)
	}
	return out
}

type targetingDimDTO struct {
	Current string         `json:"current"`
	Items   []targetRefDTO `json:"items,omitempty"`
}

type adSetTargetingDTO struct {
	ID                string                     `json:"id"`
	Name              string                     `json:"name"`
	Status            string                     `json:"status"`
	CampaignID        string                     `json:"campaign_id"`
	Dimensions        map[string]targetingDimDTO `json:"dimensions"`
	OtherLocations    []string                   `json:"other_locations"`
	AdvantageAudience bool                       `json:"advantage_audience"`
}

func toAdSetTargetingDTO(set domain.AdSetTargeting) adSetTargetingDTO {
	t := set.Targeting
	dims := make(map[string]targetingDimDTO)
	for _, dim := range domain.TargetingDimensions() {
		d := targetingDimDTO{Current: t.Current(dim)}
		if dim != domain.DimAge && dim != domain.DimGender {
			for _, it := range t.Items(dim) {
				d.Items = append(d.Items, targetRefDTO{ID: it.ID, Name: it.Name})
			}
		}
		dims[string(dim)] = d
	}
	return adSetTargetingDTO{ID: set.ID, Name: set.Name, Status: string(set.Status), CampaignID: set.CampaignID,
		Dimensions: dims, OtherLocations: nonNil(t.OtherLocations()), AdvantageAudience: t.AdvantageAudience()}
}

type targetingOptionDTO struct {
	ID     string           `json:"id"`
	Name   string           `json:"name"`
	Detail string           `json:"detail,omitempty"`
	Size   map[string]int64 `json:"size"`
}

func toTargetingOptionDTOs(opts []domain.TargetingOption) []targetingOptionDTO {
	out := make([]targetingOptionDTO, 0, len(opts))
	for _, o := range opts {
		out = append(out, targetingOptionDTO{ID: o.ID, Name: o.Name, Detail: o.Detail, Size: sizeDTO(o.SizeLow, o.SizeHigh)})
	}
	return out
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func accountStatusText(s domain.AccountStatus) string {
	if s == domain.AccountActive {
		return "activa"
	}
	return accountStatusES(s)
}

// countOrNil: el diagnóstico usa -1 para "no se pudo contar".
func countOrNil(n int) *int {
	if n < 0 {
		return nil
	}
	return &n
}
