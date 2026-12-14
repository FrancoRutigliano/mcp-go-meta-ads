package mcp

import (
	"errors"
	"fmt"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// confirmErrorMessage explica por qué confirm_action no ejecutó. Los frenos
// muestran su código para que Duet sepa qué falta (aprobar, fijar tope, etc.).
func confirmErrorMessage(err error) string {
	var g *registry.GuardError
	if errors.As(err, &g) {
		return fmt.Sprintf("No se ejecutó nada (freno %s): %s", g.Code, err.Error())
	}
	for _, known := range []error{app.ErrRegistryOff, app.ErrUnknownDailyCost} {
		if errors.Is(err, known) {
			return "No se ejecutó nada: " + known.Error()
		}
	}
	// Una copia o una campaña a medias o incierta sí pudo escribir: su mensaje dice qué
	// quedó en Meta. Y sólo un rechazo explícito asegura que no se escribió.
	if errors.Is(err, domain.ErrCopyPartial) || errors.Is(err, domain.ErrCopyUncertain) ||
		errors.Is(err, domain.ErrCampaignPartial) || errors.Is(err, domain.ErrCampaignUncertain) {
		return messageForError(err)
	}
	if reason, ok := domain.MetaUserMessage(err); ok && domain.KindOf(err) == domain.KindInvalidInput {
		return "No se ejecutó nada: Meta lo rechazó. Motivo que dio Meta: " + reason
	}
	if errors.Is(err, registry.ErrConflict) {
		return "No se ejecutó nada: otra operación cambió la recomendación al mismo tiempo. Volvé a leerla."
	}
	return messageForError(err)
}
