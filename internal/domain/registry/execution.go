package registry

import (
	"encoding/json"
	"time"
)

// Execution es el registro de una llamada a una herramienta que escribe, con
// éxito o con error (tabla executions). RecommendationID es nil cuando la
// llamada no traía una recomendación (y por eso se rechazó).
type Execution struct {
	ID               int64
	RecommendationID *int64
	ExecutedAt       time.Time
	Tool             string
	Params           json.RawMessage
	Result           json.RawMessage
	Error            string
}
