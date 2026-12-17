package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// Respuesta JSON de las herramientas nuevas (sección 5 y DECISIONES.md #2).
type jsonError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type jsonEnvelope struct {
	OK      bool       `json:"ok"`
	Data    any        `json:"data"`
	Error   *jsonError `json:"error"`
	Warning string     `json:"warning,omitempty"`
}

// errInvalidArg marca un argumento mal formado.
var errInvalidArg = errors.New("argumento inválido")

func invalidArg(format string, a ...any) error {
	return fmt.Errorf("%w: %s", errInvalidArg, fmt.Sprintf(format, a...))
}

func jsonOK(data any, warning string) *mcp.CallToolResult {
	return encode(jsonEnvelope{OK: true, Data: data, Warning: warning}, false)
}

// jsonFail arma la respuesta de error y deja el detalle en el log del servidor.
// Los errores internos no exponen su causa técnica.
func jsonFail(tool string, err error) *mcp.CallToolResult {
	_, msg := classify(err)
	return jsonFailMsg(tool, err, msg)
}

var invalidInputErrors = []error{
	errInvalidArg, registry.ErrInvalidRecommendation, registry.ErrInvalidTransition,
	registry.ErrInvalidOutcome, registry.ErrInvalidLearning, registry.ErrInvalidAdState, registry.ErrInvalidCap,
}

// Una escritura a medias o incierta puede haber creado algo en Meta: no es un
// error para reintentar, porque repetirla puede duplicarlo.
var writeOutcomeErrors = []struct {
	err  error
	code string
}{
	{domain.ErrCopyPartial, "partial_write"},
	{domain.ErrCampaignPartial, "partial_write"},
	{domain.ErrCopyUncertain, "outcome_uncertain"},
	{domain.ErrCampaignUncertain, "outcome_uncertain"},
}

func classify(err error) (code, message string) {
	for _, w := range writeOutcomeErrors {
		if errors.Is(err, w.err) {
			return w.code, "la escritura pudo quedar hecha en parte en Meta; revisar antes de repetirla"
		}
	}
	var ge *registry.GuardError
	if errors.As(err, &ge) {
		return ge.Code, err.Error()
	}
	if errors.Is(err, registry.ErrConflict) {
		return "conflict", err.Error()
	}
	for _, target := range invalidInputErrors {
		if errors.Is(err, target) {
			return "invalid_input", err.Error()
		}
	}
	switch domain.KindOf(err) {
	case domain.KindNotFound:
		return "not_found", err.Error()
	case domain.KindInvalidInput:
		return "invalid_input", err.Error()
	case domain.KindUpstream:
		return "upstream_error", "la fuente externa falló o no respondió; reintentar más tarde"
	case domain.KindRateLimited:
		return "rate_limited", "la fuente externa pidió bajar el ritmo; reintentar en un minuto"
	case domain.KindUnauthorized:
		return "unauthorized", "la credencial de la fuente externa no es válida o le faltan permisos"
	}
	return "internal_error", "error interno del registro; el detalle quedó en el log del servidor"
}

func encode(env jsonEnvelope, isError bool) *mcp.CallToolResult {
	b, err := json.Marshal(env)
	if err != nil {
		slog.Error("no se pudo serializar la respuesta", "error", err)
		b = []byte(`{"ok":false,"data":null,"error":{"code":"internal_error","message":"respuesta ilegible"}}`)
		isError = true
	}
	res := mcp.NewToolResultText(string(b))
	res.IsError = isError
	return res
}

// --- lectura de argumentos ---

func argID(req mcp.CallToolRequest, key string, required bool) (int64, error) {
	raw, ok := req.GetArguments()[key]
	if !ok || raw == nil {
		if required {
			return 0, invalidArg("falta %s", key)
		}
		return 0, nil
	}
	f, ok := raw.(float64)
	if !ok || f <= 0 || f != math.Trunc(f) {
		return 0, invalidArg("%s tiene que ser un entero positivo", key)
	}
	return int64(f), nil
}

// argNumber lee un número obligatorio: falta o no es número = error, en vez
// de tomar un valor por defecto que se guardaría como si fuera real.
func argNumber(req mcp.CallToolRequest, key string) (float64, error) {
	f, ok := req.GetArguments()[key].(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, invalidArg("falta %s o no es un número", key)
	}
	return f, nil
}

func argMetrics(req mcp.CallToolRequest, key string) (registry.Metrics, error) {
	raw, ok := req.GetArguments()[key].(map[string]any)
	if !ok {
		return nil, invalidArg("%s tiene que ser un objeto de métricas numéricas", key)
	}
	out := make(registry.Metrics, len(raw))
	for k, v := range raw {
		f, ok := v.(float64)
		if !ok {
			return nil, invalidArg("la métrica %q de %s no es un número", k, key)
		}
		out[k] = f
	}
	return out, nil
}

func argIDs(req mcp.CallToolRequest, key string) ([]int64, error) {
	raw, ok := req.GetArguments()[key].([]any)
	if !ok {
		return nil, invalidArg("%s tiene que ser una lista de ids", key)
	}
	out := make([]int64, 0, len(raw))
	for _, v := range raw {
		f, ok := v.(float64)
		if !ok || f <= 0 || f != math.Trunc(f) {
			return nil, invalidArg("%s sólo admite ids enteros positivos", key)
		}
		out = append(out, int64(f))
	}
	return out, nil
}

// argOptionalIDs es argIDs, pero sin la lista devuelve nil.
func argOptionalIDs(req mcp.CallToolRequest, key string) ([]int64, error) {
	if raw, ok := req.GetArguments()[key]; !ok || raw == nil {
		return nil, nil
	}
	return argIDs(req, key)
}

// argMoney lee un monto opcional en la moneda de la cuenta.
func argMoney(req mcp.CallToolRequest, key string) (*domain.Money, error) {
	raw, ok := req.GetArguments()[key]
	if !ok || raw == nil {
		return nil, nil
	}
	f, ok := raw.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, invalidArg("%s tiene que ser un número", key)
	}
	if f < 0 {
		return nil, invalidArg("%s no puede ser negativo", key)
	}
	m := domain.MoneyFromPesos(f)
	return &m, nil
}
