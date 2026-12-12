package app

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

const (
	// DiagnosisLookbackDays es cuánto historial de cambios se revisa.
	DiagnosisLookbackDays = 14
	// maxRecentChanges acota el historial que se muestra.
	maxRecentChanges = 10
	// billingEventPrefix marca los cobros de Meta, que no son cambios de configuración.
	billingEventPrefix = "ad_account_billing"
)

// AccountDiagnosis es la revisión de trabas de configuración de la cuenta.
type AccountDiagnosis struct {
	Account  domain.AccountInfo
	Findings []Finding // bloqueos primero
	// ActiveCampaigns son las campañas que Meta considera publicando (estado
	// efectivo); TotalCampaigns, todas. Valen -1 si no se pudieron leer.
	ActiveCampaigns int
	TotalCampaigns  int
	// TotalTruncated indica que la lista total llegó al tope: hay al menos esas.
	TotalTruncated bool
	RecentChanges  []domain.Activity // del más nuevo al más viejo, sin cobros
	// Unavailable lista lo que no se pudo revisar, en castellano.
	Unavailable []string
}

// GetAccountDiagnosis revisa la cuenta en busca de lo que limita la entrega.
type GetAccountDiagnosis struct {
	reader ports.MetaReader
	now    func() time.Time
}

// NewGetAccountDiagnosis construye el caso de uso con reloj real.
func NewGetAccountDiagnosis(reader ports.MetaReader) *GetAccountDiagnosis {
	return NewGetAccountDiagnosisWithClock(reader, time.Now)
}

// NewGetAccountDiagnosisWithClock permite inyectar un reloj (tests).
func NewGetAccountDiagnosisWithClock(reader ports.MetaReader, now func() time.Time) *GetAccountDiagnosis {
	return &GetAccountDiagnosis{reader: reader, now: now}
}

// diagnosisInputs son las lecturas secundarias; nil = no se pudo leer.
type diagnosisInputs struct {
	active     []domain.Campaign // campañas con estado efectivo activo
	campaigns  []domain.Campaign
	issues     []domain.AdIssue
	activities []domain.Activity
	adSets     []domain.AdSet
	recs       []domain.Recommendation
	missing    []string
}

// Execute arma el diagnóstico. Sólo el estado de la cuenta es obligatorio: si
// falla otra lectura, se dice qué no se pudo revisar.
func (uc *GetAccountDiagnosis) Execute(ctx context.Context) (AccountDiagnosis, error) {
	acc, err := uc.reader.GetAccountInfo(ctx)
	if err != nil {
		return AccountDiagnosis{}, err
	}
	in := uc.readInputs(ctx)

	var findings []Finding
	findings = append(findings, accountFindings(acc)...)
	findings = append(findings, deliveryFinding(in.active, in.activities)...)
	findings = append(findings, adIssueFindings(in.issues)...)
	findings = append(findings, learningFinding(in.adSets)...)
	findings = append(findings, deliveryRecommendationFindings(in.recs)...)

	return AccountDiagnosis{
		Account:         acc,
		Findings:        sortFindings(findings),
		ActiveCampaigns: lenOrUnknown(in.active),
		TotalCampaigns:  lenOrUnknown(in.campaigns),
		TotalTruncated:  len(in.campaigns) >= objectiveLookupLimit,
		RecentChanges:   recentChanges(in.activities),
		Unavailable:     in.missing,
	}, nil
}

func (uc *GetAccountDiagnosis) readInputs(ctx context.Context) diagnosisInputs {
	var in diagnosisInputs
	in.active = readOrNote(&in.missing, "campañas publicando", func() ([]domain.Campaign, error) {
		return uc.reader.ListCampaigns(ctx, domain.CampaignQuery{OnlyActive: true, Limit: objectiveLookupLimit})
	})
	in.campaigns = readOrNote(&in.missing, "total de campañas", func() ([]domain.Campaign, error) {
		return uc.reader.ListCampaigns(ctx, domain.CampaignQuery{Limit: objectiveLookupLimit})
	})
	in.issues = readOrNote(&in.missing, "anuncios con problemas", func() ([]domain.AdIssue, error) {
		return uc.reader.ListAdIssues(ctx)
	})
	in.activities = readOrNote(&in.missing, "historial de cambios", func() ([]domain.Activity, error) {
		return uc.reader.ListActivities(ctx, uc.now().UTC().AddDate(0, 0, -DiagnosisLookbackDays))
	})
	in.adSets = readOrNote(&in.missing, "fase de aprendizaje de los conjuntos", func() ([]domain.AdSet, error) {
		return uc.reader.ListAdSets(ctx, domain.AdSetQuery{})
	})
	in.recs = readOrNote(&in.missing, "recomendaciones de Meta", func() ([]domain.Recommendation, error) {
		return uc.reader.GetRecommendations(ctx)
	})
	return in
}

// readOrNote ejecuta una lectura secundaria. Si falla, la anota en missing y
// devuelve nil; una lectura exitosa sin filas devuelve un slice vacío.
func readOrNote[T any](missing *[]string, what string, read func() ([]T, error)) []T {
	rows, err := read()
	if err != nil {
		slog.Warn("diagnóstico: no se pudo leer", "op", "app.GetAccountDiagnosis", "que", what,
			"kind", domain.KindOf(err), "error", err.Error())
		*missing = append(*missing, what)
		return nil
	}
	if rows == nil {
		return []T{}
	}
	return rows
}

// lenOrUnknown devuelve la cantidad, o -1 si la lectura falló (nil).
func lenOrUnknown[T any](rows []T) int {
	if rows == nil {
		return -1
	}
	return len(rows)
}

// recentChanges devuelve los últimos cambios de configuración, sin cobros.
func recentChanges(acts []domain.Activity) []domain.Activity {
	out := make([]domain.Activity, 0, len(acts))
	for _, a := range acts {
		if !strings.HasPrefix(a.Type, billingEventPrefix) {
			out = append(out, a)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time.After(out[j].Time) })
	if len(out) > maxRecentChanges {
		out = out[:maxRecentChanges]
	}
	return out
}
