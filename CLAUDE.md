# meta-ads-manager: contexto general

Servidor MCP en Go (arquitectura hexagonal) para la cuenta de Meta Ads de Más Hats.

## Arquitectura de trabajo (leer antes de actuar)

Todo el trabajo sigue **[docs/ORQUESTACION.md](docs/ORQUESTACION.md)**: el sistema de anuncios con
orquestación y autoaprendizaje. Ese documento manda sobre el roadmap viejo
([docs/ROADMAP.md](docs/ROADMAP.md)) cuando se contradicen.

Resumen de lo que no se negocia:

- **Ningún cambio que gaste plata se ejecuta sin la aprobación de Franco** (presupuesto, activar,
  generar en Higgsfield, publicar). Pausar también se propone con aprobación.
- **Una sola variable por prueba** (`variable_changed`): público, texto, creativo, voz o
  presupuesto. Una recomendación que cambia más de una se rechaza y se registra como error.
- **No repetir** recomendaciones con el mismo `fingerprint` que ya empeoraron o no cambiaron nada.
- **Nunca promocionar productos sin stock** (chequear Tiendanube antes).
- Tope de gasto diario y freno de emergencia en el servidor.
- Ninguna herramienta gasta plata ni cambia Meta sin un `recommendation_id` aprobado.
- Las decisiones se toman con las ventas reales de Tiendanube, no con las de Meta.
- Montos en **pesos argentinos**.

Fase actual: **Fase 1**, completar el MCP (secciones 5, 6, 11 y 14 del documento).

## Roles

- **Claude Duet**: el único agente. Decide, recomienda, ejecuta por el MCP lo que Franco aprobó, mide y aprende.
- **MCP (este repo)**: ejecuta con frenos en código (aprobación, tope diario, stock, una variable) y escribe en Postgres.
- **Trabajos fijos del servidor**: sin IA (voz + video con FFmpeg, seguimiento de videos, freno de emergencia).
- **Claude Code** (esta sesión): construye y mantiene el MCP. Decisiones de diseño no cubiertas por el documento van a `DECISIONES.md`.

Progreso de la implementación: [docs/PROGRESO.html](docs/PROGRESO.html).
