package approvalweb

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// pesosPattern acepta montos escritos como en Argentina: 6000, 6.000,
// 6.000,50. Un punto sólo separa miles, así "6.5" se rechaza por ambiguo.
var pesosPattern = regexp.MustCompile(`^(\d{1,3}(\.\d{3})+|\d+)(,\d{1,2})?$`)

// MaxCapPesos es el tope diario más alto que acepta la página: frena un cero
// de más y montos que no entran en un int64.
const MaxCapPesos = 1_000_000

// maxWholeDigits corta los números enormes antes de convertirlos.
const maxWholeDigits = 7

var (
	errBadAmount = errors.New("escribí el monto en pesos, por ejemplo 6000 o 6.000")
	errTooHigh   = fmt.Errorf("el tope no puede pasar de %s por día", pesosLabel(domain.Money{Cents: MaxCapPesos * 100}))
)

// parsePesos convierte lo que escribe Franco en un monto positivo.
func parsePesos(raw string) (domain.Money, error) {
	s := strings.ReplaceAll(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "$")), " ", "")
	if !pesosPattern.MatchString(s) {
		return domain.Money{}, errBadAmount
	}
	whole, frac, _ := strings.Cut(strings.ReplaceAll(s, ".", ""), ",")
	whole = strings.TrimLeft(whole, "0")
	if len(whole) > maxWholeDigits {
		return domain.Money{}, errTooHigh
	}
	pesos, err := strconv.ParseInt("0"+whole, 10, 64)
	if err != nil {
		return domain.Money{}, errBadAmount
	}
	cents := int64(0)
	if frac != "" {
		frac += strings.Repeat("0", 2-len(frac))
		if cents, err = strconv.ParseInt(frac, 10, 64); err != nil {
			return domain.Money{}, errBadAmount
		}
	}
	m := domain.Money{Cents: pesos*100 + cents}
	switch {
	case m.Cents <= 0:
		return domain.Money{}, errBadAmount
	case m.Cents > MaxCapPesos*100:
		return domain.Money{}, errTooHigh
	}
	return m, nil
}

// pesosLabel muestra un monto como $8.000 o $8.000,50.
func pesosLabel(m domain.Money) string {
	sign := ""
	cents := m.Cents
	if cents < 0 {
		sign, cents = "-", -cents
	}
	out := "$" + sign + thousands(cents/100)
	if rest := cents % 100; rest != 0 {
		out += fmt.Sprintf(",%02d", rest)
	}
	return out
}

func thousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// typeLabels nombra cada tipo de cambio como lo diría Franco.
var typeLabels = map[registry.Type]string{
	registry.TypePause:          "Pausar",
	registry.TypeActivate:       "Activar",
	registry.TypeBudgetUp:       "Subir presupuesto",
	registry.TypeBudgetDown:     "Bajar presupuesto",
	registry.TypeNewCampaign:    "Crear campaña",
	registry.TypeNewAd:          "Crear anuncio",
	registry.TypeNewVariant:     "Crear variante",
	registry.TypeAudienceChange: "Cambiar público",
	registry.TypeCopyChange:     "Cambiar texto",
	registry.TypeKeep:           "Dejar como está",
	registry.TypeNewAudience:    "Crear público",
	registry.TypeDuplicate:      "Duplicar (nace pausado)",
}

var targetLabels = map[registry.TargetType]string{
	registry.TargetCampaign: "Campaña",
	registry.TargetAdSet:    "Conjunto de anuncios",
	registry.TargetAd:       "Anuncio",
	registry.TargetAccount:  "Cuenta publicitaria",
}

var statusLabels = map[registry.Status]string{
	registry.StatusApproved: "ya está aprobada",
	registry.StatusRejected: "fue rechazada",
	registry.StatusExecuted: "ya se ejecutó",
	registry.StatusMeasured: "ya se ejecutó y se midió",
	registry.StatusFailed:   "falló al ejecutarse",
}

func labelOr[K comparable](m map[K]string, k K, fallback string) string {
	if v, ok := m[k]; ok {
		return v
	}
	return fallback
}

// mainValueLabel muestra el valor que cambia; los presupuestos, en pesos.
func mainValueLabel(r registry.Recommendation) string {
	if r.MainValue == "" {
		return ""
	}
	if r.Type == registry.TypeBudgetUp || r.Type == registry.TypeBudgetDown {
		if f, err := strconv.ParseFloat(r.MainValue, 64); err == nil {
			return pesosLabel(domain.MoneyFromPesos(f)) + " por día"
		}
	}
	return r.MainValue
}
