package domain

// AdSetTargeting es un conjunto con su segmentación completa.
type AdSetTargeting struct {
	ID         string
	Name       string
	Status     CampaignStatus
	CampaignID string
	Targeting  Targeting
}

// TargetingSearchKind es qué se busca para segmentar.
type TargetingSearchKind string

const (
	SearchInterest TargetingSearchKind = "interest"
	SearchRegion   TargetingSearchKind = "region"
	SearchCity     TargetingSearchKind = "city"
)

// Valid indica si el tipo de búsqueda existe.
func (k TargetingSearchKind) Valid() bool {
	return k == SearchInterest || k == SearchRegion || k == SearchCity
}

// TargetingSearch es una búsqueda de intereses o lugares.
type TargetingSearch struct {
	Kind    TargetingSearchKind
	Query   string
	Country string // regiones y ciudades: país en 2 letras
}

// TargetingOption es un resultado: el id (o clave) que pide la segmentación.
type TargetingOption struct {
	ID       string
	Name     string
	Detail   string // región y país de un lugar, o la categoría de un interés
	SizeLow  int64  // intereses: tamaño aproximado; -1 si Meta no lo informa
	SizeHigh int64
}
