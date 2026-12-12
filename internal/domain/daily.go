package domain

import (
	"fmt"
	"time"
)

// MaxDailyRangeDays acota la serie diaria. Meta admite time_increment de hasta 90
// días, y más filas que eso por entidad no se pueden leer en una conversación.
const MaxDailyRangeDays = 90

// InsightLevel es el nivel de agregación del rendimiento.
type InsightLevel string

const (
	LevelCampaignInsights InsightLevel = "campaign"
	LevelAdSetInsights    InsightLevel = "adset"
	LevelAdInsights       InsightLevel = "ad"
)

// Valid indica si el nivel está soportado.
func (l InsightLevel) Valid() bool {
	return l == LevelCampaignInsights || l == LevelAdSetInsights || l == LevelAdInsights
}

// DailyQuery pide el rendimiento día por día. EntityID vacío trae todas las
// entidades del nivel en la cuenta; si no, el nodo consultado es esa entidad
// (campaña, conjunto o anuncio).
type DailyQuery struct {
	Level    InsightLevel
	EntityID string
	Range    DateRange
}

// Validate verifica nivel y rango antes de ir a Meta.
func (q DailyQuery) Validate() error {
	const op = "domain.DailyQuery.Validate"
	if !q.Level.Valid() {
		return NewError(KindInvalidInput, op, fmt.Errorf("nivel no soportado: %q", q.Level))
	}
	if err := q.Range.Valid(); err != nil {
		return NewError(KindInvalidInput, op, err)
	}
	if q.Range.Days() > MaxDailyRangeDays {
		return NewError(KindInvalidInput, op,
			fmt.Errorf("la serie diaria admite hasta %d días", MaxDailyRangeDays))
	}
	return nil
}

// DailySeries es la serie diaria leída de Meta. Truncated indica que se cortó
// la paginación antes del final: los totales y la referencia salen de datos
// incompletos y hay que decirlo.
type DailySeries struct {
	Points    []DailyPoint
	Truncated bool
}

// DailyPoint es el rendimiento de una entidad en un día.
type DailyPoint struct {
	EntityID   string
	EntityName string
	Date       time.Time
	Metrics    Metrics
}
