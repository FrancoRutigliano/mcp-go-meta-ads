package domain

import "time"

// PixelHourCount es cuántas veces se disparó un evento del píxel en una hora.
// Meta devuelve las estadísticas del píxel por hora y por evento.
type PixelHourCount struct {
	Start time.Time // inicio de la hora (UTC)
	Event string    // nombre del evento: PageView, AddToCart, Purchase...
	Count int
}
