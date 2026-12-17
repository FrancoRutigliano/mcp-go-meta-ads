// Package maillearning son las lecciones de los mails: qué asunto, oferta,
// segmento, imagen, texto u horario funciona, medido con los mails que
// salieron (DECISIONES.md #59). Funciona como las lecciones de anuncios: una
// variable por lección y dos contradicciones la descartan.
package maillearning

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

// Variable es lo que cambia entre un mail y otro.
type Variable string

const (
	Subject Variable = "subject" // asunto
	Offer   Variable = "offer"   // cupón u oferta
	Segment Variable = "segment" // a quién va
	Image   Variable = "image"   // foto o diseño
	Body    Variable = "body"    // texto
	Timing  Variable = "timing"  // cuándo sale
)

// Variables son las válidas, en orden.
var Variables = []Variable{Subject, Offer, Segment, Image, Body, Timing}

// Metric es lo que se midió.
type Metric string

const (
	OpenRate  Metric = "open_rate"  // aperturas sobre enviados
	ClickRate Metric = "click_rate" // clics sobre enviados
	Sales     Metric = "sales"      // compras en Tiendanube después del mail
)

// Metrics son las válidas, en orden.
var Metrics = []Metric{OpenRate, ClickRate, Sales}

// Status dice si la lección sigue vigente.
type Status string

const (
	Active    Status = "active"
	Discarded Status = "discarded"
)

// Las mismas reglas que las lecciones de anuncios (registry.Learning): si se
// cambia el promedio o las contradicciones de una, revisar la otra.
const (
	maxContradictions = 2
	maxStatementRunes = 500
	// maxEvidence es cuántos mails respaldan una lección como mucho.
	maxEvidence = 500
	// maxEffectPct acota el efecto: entra en la columna y uno mayor es un error.
	maxEffectPct = 100000
)

// ErrInvalidLearning es una lección que no se puede guardar.
var ErrInvalidLearning = errors.New("lección de mails inválida")

// Evidence son los mails y las campañas que respaldan una lección. Cada mail
// de carrito cuenta como una prueba y cada campaña A/B también.
type Evidence struct {
	EmailIDs    []int64 // mails de recuperación (get_email_results)
	CampaignIDs []int64 // campañas de mail (get_mail_campaigns)
}

// Emails es evidencia sólo de mails de recuperación.
func Emails(ids ...int64) Evidence { return Evidence{EmailIDs: ids} }

func (e Evidence) size() int { return len(e.EmailIDs) + len(e.CampaignIDs) }

// Learning es una lección de mails.
type Learning struct {
	ID               int64
	Variable         Variable
	Metric           Metric
	Statement        string
	EvidenceEmailIDs    []int64 // mails de recuperación que la respaldan
	EvidenceCampaignIDs []int64 // campañas de mail que la respaldan
	EffectPctAvg     float64
	NTests           int
	Confidence       float64
	Contradictions   int
	Status           Status
	LastUpdated      time.Time
}

// New crea una lección con los mails que la respaldan.
func New(v Variable, m Metric, statement string, evidence Evidence, effectPct, confidence float64, now time.Time) (Learning, error) {
	statement = strings.TrimSpace(statement)
	switch {
	case !contains(Variables, v):
		return Learning{}, invalid("variable desconocida %q (va una de %v)", v, Variables)
	case !contains(Metrics, m):
		return Learning{}, invalid("métrica desconocida %q (va una de %v)", m, Metrics)
	case statement == "":
		return Learning{}, invalid("falta el enunciado")
	case utf8.RuneCountInString(statement) > maxStatementRunes:
		return Learning{}, invalid("el enunciado pasa de %d caracteres", maxStatementRunes)
	}
	if err := validEvidence(evidence, effectPct, confidence); err != nil {
		return Learning{}, err
	}
	emails, campaigns := fresh(nil, evidence.EmailIDs), fresh(nil, evidence.CampaignIDs)
	return Learning{
		Variable: v, Metric: m, Statement: statement, EvidenceEmailIDs: emails, EvidenceCampaignIDs: campaigns,
		EffectPctAvg: round2(effectPct), NTests: len(emails) + len(campaigns), Confidence: round2(confidence),
		Status: Active, LastUpdated: now,
	}, nil
}

// AddEvidence suma mails nuevos: recalcula el promedio y cuenta una
// contradicción si el efecto nuevo va en sentido contrario.
func (l Learning) AddEvidence(evidence Evidence, effectPct, confidence float64, now time.Time) (Learning, error) {
	if l.Status == Discarded {
		return Learning{}, invalid("la lección está descartada")
	}
	if err := validEvidence(evidence, effectPct, confidence); err != nil {
		return Learning{}, err
	}
	add := Evidence{EmailIDs: fresh(l.EvidenceEmailIDs, evidence.EmailIDs), CampaignIDs: fresh(l.EvidenceCampaignIDs, evidence.CampaignIDs)}
	if add.size() == 0 {
		return Learning{}, invalid("esos mails y campañas ya estaban en la evidencia")
	}
	if len(l.EvidenceEmailIDs)+len(l.EvidenceCampaignIDs)+add.size() > maxEvidence {
		return Learning{}, invalid("una lección admite hasta %d pruebas de evidencia", maxEvidence)
	}
	out := l
	out.EvidenceEmailIDs = append(append([]int64{}, l.EvidenceEmailIDs...), add.EmailIDs...)
	out.EvidenceCampaignIDs = append(append([]int64{}, l.EvidenceCampaignIDs...), add.CampaignIDs...)
	n, k := float64(l.NTests), float64(add.size())
	out.EffectPctAvg = round2((l.EffectPctAvg*n + effectPct*k) / (n + k))
	out.NTests = l.NTests + add.size()
	out.Confidence = round2(confidence)
	out.LastUpdated = now
	if (l.EffectPctAvg > 0 && effectPct < 0) || (l.EffectPctAvg < 0 && effectPct > 0) {
		out.Contradictions++
	}
	if out.Contradictions >= maxContradictions {
		out.Status = Discarded
	}
	return out, nil
}

func validEvidence(ev Evidence, effectPct, confidence float64) error {
	if ev.size() == 0 {
		return invalid("falta la evidencia: ids de mails (get_email_results) o de campañas (get_mail_campaigns)")
	}
	if ev.size() > maxEvidence {
		return invalid("una lección admite hasta %d pruebas de evidencia", maxEvidence)
	}
	if math.IsNaN(effectPct) || math.IsInf(effectPct, 0) || math.Abs(effectPct) > maxEffectPct {
		return invalid("effect_pct va de -%d a %d", maxEffectPct, maxEffectPct)
	}
	for _, id := range append(append([]int64{}, ev.EmailIDs...), ev.CampaignIDs...) {
		if id < 1 {
			return invalid("id inválido %d", id)
		}
	}
	if !(confidence >= 0 && confidence <= 1) {
		return invalid("la confianza va de 0 a 1")
	}
	return nil
}

// fresh son los ids de add que no están en have, sin repetir.
func fresh(have, add []int64) []int64 {
	seen := make(map[int64]bool, len(have)+len(add))
	for _, id := range have {
		seen[id] = true
	}
	var out []int64
	for _, id := range add {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func contains[T comparable](list []T, v T) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidLearning, fmt.Sprintf(format, args...))
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }
