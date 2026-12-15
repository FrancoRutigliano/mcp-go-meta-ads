package registry

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

var plainAmount = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,2})?$`)

// CanonicalMainValue lleva main_value a la forma con la que se calcula el
// fingerprint, para que la recomendación y el cambio ejecutado se comparen
// igual (DECISIONES.md #25):
//   - presupuesto: el monto nuevo en pesos, sin separadores de miles, con 2
//     decimales ("12000" → "12000.00");
//   - pausar o activar: vacío (el tipo ya dice qué cambia);
//   - cambio de segmentación: el cambio canónico ("age:25-45",
//     "countries:AR,UY"); uno inválido se rechaza;
//   - público nuevo: la especificación canónica ("add_to_cart:30d",
//     "lookalike:<origen>:AR:1%"); una inválida se rechaza;
//   - anuncio nuevo: el JSON que devuelve propose_new_ad;
//   - duplicar: el id del destino (el conjunto al que va el anuncio, o la
//     campaña a la que va el conjunto);
//   - el resto: tal cual.
func CanonicalMainValue(t Type, v string) (string, error) {
	v = strings.TrimSpace(v)
	switch t {
	case TypePause, TypeActivate:
		return "", nil
	case TypeNewCampaign:
		return newCampaignMainValue(v)
	case TypeBudgetUp, TypeBudgetDown:
		if !plainAmount.MatchString(v) {
			return "", fmt.Errorf("%w: para presupuesto, main_value es el monto nuevo en pesos sin separadores de miles (ej: 12000 o 12000.50), recibido %q", ErrInvalidRecommendation, v)
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f <= 0 {
			return "", fmt.Errorf("%w: el monto tiene que ser mayor a cero, recibido %q", ErrInvalidRecommendation, v)
		}
		return BudgetMainValue(domain.Money{Cents: int64(math.Round(f * 100))}), nil
	case TypeAudienceChange:
		c, err := domain.ParseTargetingChange(v)
		if err != nil {
			return "", fmt.Errorf("%w: %v", ErrInvalidRecommendation, err)
		}
		return c.Canonical(), nil
	case TypeNewAudience:
		spec, err := domain.ParseAudienceSpec(v)
		if err != nil {
			return "", fmt.Errorf("%w: %v", ErrInvalidRecommendation, err)
		}
		return spec.Canonical(), nil
	case TypeCopyChange:
		c, err := domain.ParseCopyChange(v)
		if err != nil {
			return "", fmt.Errorf("%w: %v", ErrInvalidRecommendation, err)
		}
		return c.MainValue(), nil
	case TypeNewAd:
		r, err := domain.ParseNewAdRequest(v)
		if err != nil {
			return "", fmt.Errorf("%w: %v", ErrInvalidRecommendation, err)
		}
		return r.MainValue(), nil
	case TypeDuplicate:
		if !domain.ValidMetaID(v) {
			return "", fmt.Errorf("%w: para duplicar, main_value es el id del destino (conjunto o campaña), recibido %q", ErrInvalidRecommendation, v)
		}
		return v, nil
	default:
		return v, nil
	}
}

// BudgetMainValue es el main_value canónico de un presupuesto nuevo.
func BudgetMainValue(m domain.Money) string {
	return fmt.Sprintf("%d.%02d", m.Cents/100, m.Cents%100)
}

// newCampaignMainValue: una campaña nueva se aprueba por presupuesto diario,
// nombre y segmentación, "5000|Ventas|age:25-45;gender:female" (DECISIONES.md
// #43).
func newCampaignMainValue(v string) (string, error) {
	parts := strings.SplitN(v, "|", 3)
	if len(parts) < 2 {
		return "", fmt.Errorf("%w: para new_campaign, main_value es presupuesto|nombre|segmentación, igual al que devuelve propose_new_campaign, recibido %q", ErrInvalidRecommendation, v)
	}
	amount, err := CanonicalMainValue(TypeBudgetUp, parts[0])
	if err != nil {
		return "", err
	}
	f, _ := strconv.ParseFloat(amount, 64)
	targeting := ""
	if len(parts) == 3 {
		targeting = parts[2]
	}
	out, err := domain.CanonicalCampaignValue(domain.Money{Cents: int64(math.Round(f * 100))}, parts[1], targeting)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidRecommendation, err)
	}
	return out, nil
}
