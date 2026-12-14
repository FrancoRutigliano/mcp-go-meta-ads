package meta

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// graphError modela el objeto "error" de la Graph API.
type graphError struct {
	Message      string `json:"message"`
	Type         string `json:"type"`
	Code         int    `json:"code"`
	ErrorSubcode int    `json:"error_subcode"`
	FBTraceID    string `json:"fbtrace_id"`
	// UserTitle y UserMsg son la explicación que Meta arma para mostrar al
	// usuario cuando rechaza un pedido por sus datos.
	UserTitle string `json:"error_user_title"`
	UserMsg   string `json:"error_user_msg"`
	// IsTransient: Meta avisa que el error es pasajero (puede reintentarse).
	IsTransient bool `json:"is_transient"`
}

// userMessage es el motivo para el usuario, con su título si lo hay.
func (ge *graphError) userMessage() string {
	if ge == nil || ge.UserMsg == "" {
		return ""
	}
	if ge.UserTitle == "" {
		return ge.UserMsg
	}
	return ge.UserTitle + ": " + ge.UserMsg
}

type errorEnvelope struct {
	Error *graphError `json:"error"`
}

// translateError convierte una respuesta de error de Meta en un error semántico
// del dominio. La causa conserva el detalle técnico (código, tipo, fbtrace) para
// loguear del lado del servidor; NUNCA incluye el token (Constitución I y V).
func translateError(status int, ge *graphError, op string) error {
	kind := domain.KindUpstream
	switch {
	case status == http.StatusTooManyRequests:
		kind = domain.KindRateLimited
	case ge != nil:
		kind = kindFromCode(ge.Code, ge.ErrorSubcode)
	}

	// Las combinaciones de breakdown inválidas vienen como código 100 genérico;
	// las reconocemos por el mensaje y las tratamos como pedido inválido del
	// usuario, no como fallo del sistema (Principio V + brief feature 002).
	if kind == domain.KindUpstream && ge != nil && mentionsBreakdown(ge.Message) {
		kind = domain.KindInvalidInput
	}

	// Presupuesto por debajo del mínimo que impone Meta. No tenemos confirmado el
	// par código/subcódigo exacto (ver research.md, R5), así que se detecta por el
	// texto del mensaje, la misma técnica que ya se usa para los breakdowns. Es
	// frágil ante cambios de redacción de Meta: cuando se observe el subcódigo real
	// en producción, reemplazar esto por el mapeo por código en kindFromCode.
	if ge != nil && mentionsBudgetMinimum(ge.Message) {
		return domain.NewError(domain.KindInvalidInput, op, domain.ErrBudgetBelowMinimum)
	}

	// Rechazos de Meta que ya vimos en producción y tienen un mensaje propio.
	if known, ok := knownRejections[subcodeOf(ge)]; ok {
		return domain.NewError(domain.KindInvalidInput, op, fmt.Errorf("%w (code=%d subcode=%d fbtrace=%s)",
			known, ge.Code, ge.ErrorSubcode, ge.FBTraceID))
	}

	var cause error
	if ge != nil {
		cause = fmt.Errorf("graph error: http=%d code=%d subcode=%d type=%s fbtrace=%s msg=%q",
			status, ge.Code, ge.ErrorSubcode, ge.Type, ge.FBTraceID, ge.Message)
	}
	if user := ge.userMessage(); user != "" {
		// El motivo llega siempre al usuario. Sólo un 4xx no transitorio es un
		// rechazo explícito por los datos (seguro no se aplicó); un 5xx o un
		// error pasajero sigue siendo ambiguo, aunque traiga motivo.
		if kind == domain.KindUpstream && status >= 400 && status < 500 && !ge.IsTransient {
			kind = domain.KindInvalidInput
		}
		cause = fmt.Errorf("%w (%v)", &domain.MetaRejection{Message: user}, cause)
	}
	if ge == nil {
		cause = fmt.Errorf("graph error: http=%d (sin cuerpo de error)", status)
	}
	return domain.NewError(kind, op, cause)
}

// knownRejections son rechazos explícitos de Meta (4xx) vistos en producción
// el 14/12/2026, por subcódigo:
//   - 2875138: el creativo de un post promocionado desde Instagram guarda el
//     id viejo del post y Meta no lo encuentra, aunque siga publicado.
//   - 1885183: la app de Meta del token está en modo desarrollo y no puede
//     crear anuncios.
var knownRejections = map[int]error{
	2875138: domain.ErrInstagramPostNotCopyable,
	1885183: domain.ErrAppInDevelopmentMode,
}

func subcodeOf(ge *graphError) int {
	if ge == nil {
		return 0
	}
	return ge.ErrorSubcode
}

// mentionsBreakdown detecta errores de combinación de segmentación inválida.
func mentionsBreakdown(msg string) bool {
	return strings.Contains(strings.ToLower(msg), "breakdown")
}

// mentionsBudgetMinimum detecta el rechazo por presupuesto menor al mínimo.
func mentionsBudgetMinimum(msg string) bool {
	low := strings.ToLower(msg)
	if !strings.Contains(low, "budget") {
		return false
	}
	return strings.Contains(low, "minimum") || strings.Contains(low, "at least") || strings.Contains(low, "too low")
}

// kindFromCode mapea los códigos de error de Meta a la semántica del dominio.
// Referencia: Graph API error codes / rate limiting.
func kindFromCode(code, subcode int) domain.Kind {
	switch code {
	case 190, 102, 104, 2500: // token inválido / sesión / autenticación
		return domain.KindUnauthorized
	case 10, 200, 294: // sin permiso para la acción (p. ej. token de sólo lectura)
		return domain.KindUnauthorized
	case 4, 17, 32, 613: // application/user/account rate limits
		return domain.KindRateLimited
	case 100:
		if subcode == 33 { // nodo inexistente o sin permiso de lectura
			return domain.KindNotFound
		}
		return domain.KindUpstream
	case 803: // alias/objeto inexistente
		return domain.KindNotFound
	}
	// Rango de "business use case" rate limiting.
	if code >= 80000 && code <= 80009 {
		return domain.KindRateLimited
	}
	return domain.KindUpstream
}
