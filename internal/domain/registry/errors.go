package registry

import "errors"

var (
	// ErrInvalidRecommendation: faltan datos o son incoherentes.
	ErrInvalidRecommendation = errors.New("recomendación inválida")
	// ErrInvalidTransition: el cambio de estado no está permitido.
	ErrInvalidTransition = errors.New("cambio de estado no permitido")
	// ErrInvalidOutcome: la medición no se puede calcular.
	ErrInvalidOutcome = errors.New("medición inválida")
	// ErrInvalidLearning: la lección no es válida.
	ErrInvalidLearning = errors.New("lección inválida")
	// ErrInvalidAdState: el estado de anuncio no es válido.
	ErrInvalidAdState = errors.New("estado de anuncio inválido")
	// ErrConflict: el registro cambió entre la lectura y la escritura.
	ErrConflict = errors.New("el registro cambió mientras se actualizaba; volvé a leerlo y reintentá")
)

// ErrInvalidCap: el tope diario tiene que ser mayor a cero.
var ErrInvalidCap = errors.New("el tope diario tiene que ser mayor a cero")

// GuardError es el rechazo de un freno. Code es el código estable que ve Duet
// en la respuesta JSON (sección 5 y paso 2 de la sección 14).
type GuardError struct {
	Code    string
	Message string
}

func (e *GuardError) Error() string { return e.Code + ": " + e.Message }

// Frenos. Se comparan con errors.Is y el código se lee con errors.As.
var (
	ErrNotApproved       = &GuardError{"not_approved", "la recomendación no está aprobada"}
	ErrChangeMismatch    = &GuardError{"change_mismatch", "el cambio no corresponde a la recomendación aprobada"}
	ErrMultipleVariables = &GuardError{"multiple_variables", "el cambio modifica más de una variable"}
	ErrDailyCapExceeded  = &GuardError{"daily_cap_exceeded", "el cambio supera el tope de gasto diario"}
	ErrBrakeActive       = &GuardError{"brake_active", "el freno de emergencia está activo"}
	ErrDailyCapMissing   = &GuardError{"daily_cap_missing", "no hay un tope de gasto diario fijado"}
	ErrOutOfStock        = &GuardError{"out_of_stock", "el producto no tiene stock"}
	ErrApprovalExpired   = &GuardError{"approval_expired", "la aprobación venció; hay que volver a aprobar"}
	ErrAlreadyExecuted   = &GuardError{"already_executed", "la recomendación ya se ejecutó o se está ejecutando"}
	ErrInvalidCost       = &GuardError{"invalid_cost", "el costo del cambio no puede ser negativo"}
)
