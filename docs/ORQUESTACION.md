# Sistema de anuncios Meta Ads: orquestación y autoaprendizaje (v2, un solo agente)

Documento de estrategia para **Claude Code** (quien construye el MCP) y **Claude Duet** (el único agente que decide). Los dos leen este archivo antes de actuar.

## 1. Contexto

- Marca de sombreros, gorros, boinas y gorras de sol, de ticket medianamente bajo. Temporada actual: verano.
- Tienda en **Tiendanube**, con el píxel de Meta conectado y recibiendo las compras.
- Las ventas vienen en caída. **El presupuesto es chico**: cada peso tiene que estar justificado. Arranque previsto: unos 300 dólares, alrededor de 10 dólares por día.
- La cuenta de Meta tiene más de 20 campañas pausadas, incluidas tres de ventas (frío, cálidos/mixtos y BADMKT_VENTAS). Ese historial es la primera fuente de aprendizaje.

## 2. Principio de diseño

**Claude Duet piensa y decide. El MCP ejecuta, con frenos en código. Unos pocos trabajos fijos corren en el servidor.**

No hay un segundo agente con IA. Eso elimina el canal entre agentes y el manejo de fallas cruzadas.

## 3. Roles

| Actor | Rol |
|---|---|
| Franco | Dueño y supervisor final. Aprueba todo lo que gaste plata. Define presupuesto y topes. |
| Claude Duet | Único agente. Lee datos, asigna estados, decide, recomienda, ejecuta por el MCP lo aprobado, mide resultados, aprende y le manda a Franco un resumen al celular. |
| MCP (servidor) | Expone las herramientas y valida todo en código: aprobaciones, topes de gasto, stock y una variable por cambio. Escribe en Postgres. |
| Trabajos fijos del servidor | Tareas sin IA: unir voz y video con FFmpeg, freno de emergencia, seguimiento de videos en generación. |
| Claude Code | Construye y mantiene el MCP según este documento. |

## 4. Fases

1. **Fase 1: MCP completo.** Todas las herramientas de la sección 5 y la base de la sección 6.
2. **Fase 2: primera campaña.** Claude Duet analiza el historial de Meta y las ventas de Tiendanube, y propone una sola campaña de ventas con 2 o 3 anuncios de los productos más vendidos. Franco aprueba y Claude Duet la crea por el MCP.
3. **Fase 3: operación.** Revisiones programadas de Claude Duet a las 9 y a las 18.

## 5. Herramientas del MCP (especificación)

Convenciones para todas:
- Respuestas en JSON, con `ok`, `data` y `error` (todas, también las viejas: decisión 52). Cada `propose_*` trae `detail.approve_as` con la recomendación exacta a registrar y aprobar, y `summary` con el texto para mostrarle a Franco.
- Montos en la moneda de la cuenta, en números (no texto).
- Fechas en `AAAA-MM-DD`. Si no se pasan, últimos 30 días.
- Toda herramienta que escribe registra en `executions` quién la llamó, cuándo y con qué parámetros.
- **Freno general:** toda herramienta que gasta plata o cambia algo en Meta exige un `recommendation_id` con `status = approved`. Si falta, devuelve `error: "not_approved"` y no hace nada.

### 5.1 Meta Ads: lectura (ya existen)

| Herramienta | Parámetros | Devuelve |
|---|---|---|
| `get_campaigns` | `status` (active/all), `limit` | id, nombre, estado, objetivo |
| `get_campaigns_insights` | `campaign_id?`, `since?`, `until?` | gasto, impresiones, clics, alcance, CTR, CPC, ROAS, CPA |
| `get_adset_performance` | `campaign_id?`, `since?`, `until?` | rendimiento por conjunto, fase de aprendizaje, puja |
| `get_ad_performance` | `campaign_id?`, `since?`, `until?`, `limit?` | rendimiento por anuncio, ordenado por ROAS, con diagnósticos de relevancia |
| `get_audience_breakdown` | `dimension` (age, gender, region, publisher_platform, platform_position), `campaign_id?`, `since?`, `until?` | métricas por segmento |
| `get_budgets` | `campaign_id` | dónde vive el presupuesto y cuánto tiene cada nivel |
| `get_recommendations` | — | recomendaciones oficiales de Meta y puntaje de oportunidad |
| `get_conversion_funnel` | según implementación actual | embudo de conversión |
| `get_daily_trend` | según implementación actual | tendencia diaria |
| `get_pixel_stats` | hecho | — (usa el id del píxel configurado) | PageView, AddToCart y Purchase de todo el tráfico de la web en las últimas 24 h, 3 y 7 días; `GET /{pixel_id}/stats` con `aggregation=event`; sólo lectura |

### 5.2 Meta Ads: escritura (existen y a construir)

| Herramienta | Estado | Parámetros | Freno |
|---|---|---|---|
| `propose_budget` | existe | `campaign_id`, `adset_id?`, `amount` o `percent_change` | sin efecto; devuelve `proposal_id` |
| `propose_campaign_status` | existe | `campaign_id`, `action` (pause/activate) | sin efecto; devuelve `proposal_id`; activar reserva el presupuesto diario (el de la campaña o el de sus conjuntos activos), una vez por día |
| `confirm_action` | existe, **modificar** | `proposal_id`, **`recommendation_id`** | ejecuta solo si la recomendación está aprobada y el cambio no supera el tope diario |
| `propose_adset_status` | existe | `adset_id`, `action` (pause/activate) | sin efecto; devuelve `proposal_id`; activar reserva el presupuesto diario, una vez por día por conjunto o campaña |
| `propose_ad_status` | existe | `ad_id`, `action` (pause/activate) | sin efecto; devuelve `proposal_id`; activar reserva el presupuesto diario, una vez por día por conjunto o campaña |
| `propose_new_campaign` | hecho | `name`, `daily_budget` (pesos, del conjunto), `targeting?` (lista de partes con la forma de `propose_audience_change`, sobre la base AR 18-65) | sin efecto; campaña de ventas y conjunto nacen pausados y sin anuncios, optimizados por compras del píxel; recomendación `target_type=account`, `type=new_campaign`, `variable_changed=budget`, `main_value` = `presupuesto|nombre|segmentación` (DECISIONES.md #43) |
| `propose_new_ad` | hecho | `adset_id`, `product_id` (Tiendanube), `creative_key` (bucket; vacío = foto del producto), `primary_text`, `headline`, `cta`, `link_url` (vacío = link del producto) | sin efecto; verifica stock del producto; el anuncio nace pausado; devuelve `proposal_id` (DECISIONES.md #49) |
| `get_adset_targeting` | existe | `adset_id` | segmentación del conjunto con el valor exacto de cada parte |
| `search_targeting` | existe | `kind` (interest, region, city), `query`, `country` | ids de intereses y claves de lugares |
| `propose_audience_change` | existe | `adset_id`, `change` (una sola parte: `age:25-45`, `gender:female`, `countries:AR`, `regions:…`, `cities:<clave>@<km>`, `interests:…`, `include_audiences:…`, `exclude_audiences:…`) | sin efecto; devuelve `proposal_id` y la recomendación a aprobar (`target_type=adset`, `type=audience_change`) |
| `propose_duplicate` | existe | `level` (`ad` o `adset`), `source_id`, `destination_id?` (conjunto destino para un anuncio; campaña destino para un conjunto, por defecto la misma) | sin efecto; la copia nace pausada; recomendación a aprobar `type=duplicate` (`ad` + `audience` o `adset` + `budget`, `main_value` = destino) |
| `propose_copy_change` | hecho | `ad_id`, `primary_text?`, `headline?` | sin efecto; devuelve `proposal_id`. Se aprueba con `type=copy_change`, `variable_changed=copy` y `main_value` = JSON con los textos nuevos (`{"primary_text":"...","headline":"..."}`) |
| `get_audiences` | existe | — | lista públicos personalizados, similares y guardados, con tamaño |
| `propose_audience` | existe | `kind` (visitors, add_to_cart, checkout, purchasers, ig_engaged, ig_followers, lookalike), `days` o `origin_audience_id` + `country` + `percent` | sin efecto; devuelve `proposal_id` y la recomendación a aprobar (`target_type=account`, `type=new_audience`) |

Reglas de `confirm_action`:
1. El `recommendation_id` existe y está `approved`.
2. El cambio corresponde a esa recomendación (mismo objeto y tipo).
3. Cambia **una sola variable** (comparación con la `variable_changed` de la recomendación).
4. No supera el tope de gasto diario (`spend_guard`).
5. Si es un anuncio nuevo o una activación, el producto tiene stock.
6. Si todo pasa, ejecuta en Meta, registra en `executions` y marca la recomendación como `executed`.

### 5.3 Tiendanube (solo lectura)

| Herramienta | Parámetros | Devuelve |
|---|---|---|
| `tn_get_products` | `category?`, `in_stock_only?` | id, nombre, categoría, precio, precio promocional, stock por variante, URL de imagen, URL del producto |
| `tn_get_product` | `product_id` | detalle completo de un producto |
| `tn_get_orders` | `since`, `until`, `status?` | pedidos con productos, cantidades, montos, envío, medio de pago, UTM u origen si existe |
| `tn_get_sales_summary` | `since`, `until` | facturación, pedidos, ticket promedio, top 10 productos por unidades y por facturación |
| `tn_get_product_costs` | — | costo por producto (de Tiendanube o de un archivo de costos que carga Franco) |
| `tn_get_abandoned_checkouts` | `days?` (1 a 30, por defecto 7) | resumen (cantidad, total y promedio en pesos, productos más abandonados) y por carrito: id, contacto, productos, total en pesos, link para volver, fechas; sin completados ni carritos sin mail |
| `propose_checkout_recovery_email` | `checkout_id`, `subject`, `body`, `coupon_percent?` (0 o 10; 10 sólo en carritos de más de 100.000 pesos) | no manda nada: guarda el mail pendiente y devuelve el link donde Franco lo aprueba con su código; recién ahí sale con Resend (decisión 46). El servidor lo arma con la plantilla de la tienda: Duet escribe sólo asunto y texto (decisión 47). Con cupón, al aprobar crea en Tiendanube uno único de un solo uso con el nombre (MARIA10), lo aplica al carrito y lo muestra en el mail (decisión 55) |
| `get_recovery_batch_link` | — | arma un lote con los mails de recuperación pendientes y devuelve el link donde Franco aprueba los que deje tildados con un solo código (decisión 54) |
| `list_creatives` | `folder?` | sólo lectura: archivos del bucket privado con tamaño, fecha, link firmado de 15 minutos y estado del anuncio que lo usa (decisión 48) |
| `propose_delete_creative` | `key`, `reason` | no borra nada: guarda el pedido y devuelve el link donde Franco lo aprueba con su código; rechaza si lo usa un anuncio activo (decisión 48) |
| `get_upload_link` | — | link de la página `/subir` donde Franco sube fotos y videos (`uploads/`) o música (`music/`) con su código (decisión 53) |
| `get_creative_frames` | `key`, `every_seconds?` | sólo lectura: hasta 8 cuadros JPEG de un video del bucket como imágenes, con duración, tamaño como se ve, cuadros por segundo y si tiene sonido (decisión 56) |
| `mix_creative_audio` | `recommendation_id`, `mode` (music/voice), `music_key?` | une con FFmpeg el video crudo con música de `music/` o con la voz en off (y música de fondo); deja `final/{id}/final.mp4` para `propose_new_ad`. No gasta ni toca Meta (decisión 50) |
| `tn_get_store_analytics` | `since`, `until` | visitas, tasa de conversión y carritos abandonados, si la API los expone |

### 5.4 Higgsfield (con freno)

El conector de Higgsfield no se usa directo, porque nada en código frenaría una generación sin aprobación. Va dentro del MCP:

| Herramienta | Parámetros | Freno |
|---|---|---|
| `generate_video` | `recommendation_id`, `prompt`, `reference_image_url?`, `duration?` | solo si la recomendación está aprobada y es `new_variant` sobre un anuncio en estado ganador; devuelve `job_id` |
| `get_video_status` | `job_id` | devuelve estado y URL del video final (con voz, si corresponde) |
| `generate_voiceover` | `recommendation_id`, `script` | solo con recomendación aprobada; usa Higgsfield si clona voces, si no ElevenLabs; devuelve `audio_url` |

### 5.5 Registro (Postgres)

Claude Duet nunca escribe SQL. El MCP escribe en Postgres con consultas fijas y validadas.

| Herramienta | Parámetros | Qué hace |
|---|---|---|
| `log_recommendation` | `target` (ad/adset/campaign + id), `type`, `variable_changed`, `hypothesis`, `expected_effect`, `baseline_metrics`, `cost_estimate` | guarda la recomendación como `proposed`; calcula el `fingerprint` y avisa si ya existe uno igual que falló |
| `get_recommendations_log` | `status?`, `target_id?`, `since?`, `variable?` | lista recomendaciones con su resultado |
| `get_approval_link` | `for` (recommendation/daily_cap), `recommendation_id?` | devuelve el link donde Franco aprueba con su código; el agente no aprueba (DECISIONES.md #35) |
| `reject_recommendation` | `id`, `reason` | marca `rejected` |
| `log_outcome` | `recommendation_id`, `window_days`, `metrics_after` | calcula `delta_pct` contra la línea base y guarda el veredicto |
| `get_learnings` | `variable?`, `min_confidence?` | lecciones activas |
| `upsert_learning` | `variable`, `statement`, `evidence_ids`, `effect_pct_avg`, `n_tests`, `confidence` | crea o actualiza una lección |
| `set_ad_state` | `ad_id`, `state`, `reason` | cambia el estado y guarda el historial; `paused` sólo si Meta confirma que el anuncio no entrega |
| `get_ad_states` | — | estado actual de cada anuncio y gasto desde el último cambio de estado |
| `get_spend_guard` | — | gasto del día, tope y si el freno está activo |

## 6. Base de datos (Postgres)

### recommendations
| campo | descripción |
|---|---|
| id | identificador |
| created_at | fecha y hora |
| target_type / target_id | anuncio, conjunto o campaña |
| type | `pause`, `activate`, `budget_up`, `budget_down`, `new_campaign`, `new_ad`, `new_variant`, `audience_change`, `copy_change`, `keep`, `new_audience`, `duplicate` |
| variable_changed | la única variable que cambia: `audience`, `copy`, `creative`, `voice`, `budget`, `status` |
| hypothesis | por qué se cree que va a funcionar |
| expected_effect | métrica y mejora esperada (ej. CPA −20 %) |
| baseline_metrics | métricas antes del cambio (JSON) |
| cost_estimate | gasto estimado |
| status | `proposed`, `approved`, `rejected`, `executed`, `measured`, `failed` |
| approved_by / approved_at | quién y cuándo aprobó |
| fingerprint | hash de (tipo + objeto + parámetro principal), para no repetir |

### executions
`id, recommendation_id, executed_at, tool, params (JSON), result (JSON), error`

### outcomes
`id, recommendation_id, measured_at, window_days, metrics_after (JSON), delta_pct (JSON por métrica), verdict (mejoró / igual / empeoró), confidence`

### learnings
`id, variable, statement, evidence_ids, effect_pct_avg, n_tests, confidence (0–1), last_updated, status (activa / descartada)`

Ejemplo: variable `creative`: "En público frío, los videos de playa tienen un CTR 35 % mayor que los de estudio (n=3, confianza 0,6)."

### ad_states
`ad_id, state, since, reason, spend_since_state` (más una tabla de historial con cada cambio)

### video_jobs
`job_id, recommendation_id, status, video_key, audio_key, final_key, audio_mode (music/voice), prompt, product_id, created_at, updated_at`

Guarda claves del bucket privado, no URL: las URL se firman al leer (decisión 48).

### spend_guard
`date, spent_today, daily_cap, brake_triggered, brake_reason`

## 7. Estados de cada anuncio

1. **En aprendizaje:** los primeros 3 o 4 días, o hasta que Meta lo saque de aprendizaje. No se toca.
2. **En evaluación:** ya tiene datos; se compara contra el promedio de la cuenta.
3. **Ganador:** cumple el costo por venta objetivo. Candidato a subir presupuesto y base para variantes.
4. **En ajuste:** rinde por debajo del promedio. Se prueba un solo cambio.
5. **A reemplazar:** sigue mal después del ajuste. Se pausa y se genera en Higgsfield una variante de un ganador.

Criterio de corte: además de los días, se mira el gasto. Si un anuncio gastó **2 a 3 veces el costo por venta objetivo sin vender**, pasa a "a reemplazar" aunque no hayan pasado los días.

Costo por venta objetivo, por producto: `CPA máximo = precio − costo − envío y comisiones`. Hasta tener los costos, se usa el promedio histórico de la cuenta.

## 8. Ciclo de autoaprendizaje

1. **Medir:** para cada recomendación ejecutada que cumplió su ventana (mínimo 3 días), llamar a `log_outcome`. La variación es `delta_pct = (después − antes) / antes × 100`.
2. **Evaluar:** el veredicto (mejoró / igual / empeoró) queda en `outcomes`.
3. **Preguntarse por qué:** comparar con pruebas parecidas y buscar la variable que explica la diferencia.
4. **Actualizar lecciones:** `upsert_learning` con el efecto promedio y la confianza según la cantidad de pruebas. Si una lección se contradice dos veces, se descarta.
5. **Decidir distinto:** antes de recomendar, consultar `get_learnings` y `get_recommendations_log`.
   - **No repetir** una recomendación con el mismo `fingerprint` que empeoró o no cambió nada.
   - Preferir cambios que se apoyen en lecciones de confianza alta.
   - Si se repite una idea, que sea con una variación chica y explícita.
6. **Regla de oro: una sola variable por vez.** Cada prueba cambia una sola cosa. El MCP la valida en código.

Con presupuesto chico, cada cambio reinicia el aprendizaje de Meta: pocos cambios, espaciados y medidos.

## 9. Un día normal

**Revisión de la mañana, 9:00 (Claude Duet)**
1. Lee Meta (últimos 7 días y el día anterior), ventas y stock de Tiendanube, el registro y el freno de gasto.
2. Mide las recomendaciones que cumplieron su ventana y actualiza las lecciones.
3. Ejecuta por el MCP lo que Franco aprobó desde la revisión anterior.
4. Asigna el estado de cada anuncio.
5. Registra las recomendaciones nuevas, con hipótesis, efecto esperado y costo.
6. Le manda a Franco un resumen corto al celular, con lo que pide aprobación.

**Aprobación (Franco)**
Claude Duet le manda a Franco el link de `get_approval_link`. Franco abre la página, revisa el cambio y pone el código de Google Authenticator. Claude Duet ve la recomendación en `approved` con `get_recommendations_log` y recién ahí ejecuta por el MCP.

**Revisión de la tarde, 18:00 (Claude Duet)**
1. Ejecuta lo aprobado durante el día.
2. Controla que lo ejecutado se haya aplicado bien y consulta los videos pendientes.
3. Revisa los números del día y manda el segundo resumen, más corto.

## 10. Higgsfield y guía creativa

- Solo se generan **variantes de lo que ya funciona** (ganadores), siempre con aprobación.
- Franco ya tiene un prompt base que dio un resultado muy bueno, incluso con el modelo gratuito: es el punto de partida. Guardarlo en el repositorio.
- La suscripción todavía no está pagada.

### Guía de marca para los videos
- **Estética:** minimalista, de alta gama, limpia y pulcra. Look cinematográfico. Nunca un video que se note mal hecho con IA.
- **Sin personas, sin manos, sin primeros planos humanos.** Solo producto y entorno: un sombrero girando, un sombrero de fieltro apoyándose sobre una tela blanca, un haz de luz que refracta sobre el sombrero, cambios de escena suaves.
- **Temas:** viajes, verano y calor, y el cuidado del sol y de la piel, mostrado de forma elegante, nunca grotesca.
- **Formato:** videos cortos para Reels e historias, en serie, con la misma estética y la misma voz.
- **Voz en off clonada:** si Higgsfield no clona voces, se usa ElevenLabs. Unir voz y video es un trabajo fijo del servidor.

## 11. Trabajos fijos del servidor (sin IA)

- **Unión de voz y video:** cuando un `video_job` y su audio terminan, baja ambos, los une con FFmpeg, sube el resultado y guarda `final_url`. La mezcla ya existe como `mix_creative_audio` (decisión 50); el seguimiento de Higgsfield la va a llamar.
- **Seguimiento de videos:** consulta periódicamente los jobs pendientes de Higgsfield y actualiza `video_jobs`.
- **Freno de emergencia:** cada hora compara el gasto del día con el tope. Si lo supera, o un anuncio gasta mucho sin vender, activa `brake_triggered` y `confirm_action` rechaza toda ejecución nueva hasta que Franco lo libere.

## 12. Reglas de seguridad y control de gasto (en código)

- **Nunca promocionar productos sin stock.** `propose_new_ad` y las activaciones verifican stock en Tiendanube.
- **Nada que gaste plata sin aprobación:** crear, activar, subir presupuesto y generar videos requieren un `recommendation_id` aprobado.
- **Tope de gasto diario:** lo define Franco en la página `/tope` con su código (link de `get_approval_link`).
- **Cruce de ventas Meta–Tiendanube:** en cada revisión se comparan las dos fuentes. Las decisiones se toman con las ventas reales de Tiendanube y la diferencia queda registrada.

## 13. Pendientes para Claude Code

- [ ] Modificar `confirm_action` para exigir `recommendation_id` aprobado y aplicar las reglas de la sección 5.2.
- [ ] Herramientas de escritura nuevas de Meta (5.2).
- [ ] Herramientas de Tiendanube (5.3).
- [ ] Herramientas de Higgsfield con freno (5.4) y confirmar si clona voces; si no, ElevenLabs.
- [ ] Postgres con las tablas de la sección 6 y las herramientas de 5.5.
- [ ] Trabajos fijos de la sección 11.
- [ ] Prompt base de Higgsfield guardado en el repositorio.

Pendientes de Franco: costo de cada producto, tope de gasto diario y subir sus skills de análisis de anuncios a Claude Duet.

---

## 14. Instrucciones de implementación para Claude Code

Este apartado está escrito para un agente de IA que implementa el sistema. Seguí los pasos en orden. No avances al siguiente hasta cumplir el criterio de aceptación del actual.

### Paso 1. Base de datos Postgres

Crear la base y aplicar este esquema como migración versionada (no ejecutar SQL suelto a mano):

```sql
CREATE TYPE rec_status AS ENUM ('proposed','approved','rejected','executed','measured','failed');
CREATE TYPE rec_variable AS ENUM ('audience','copy','creative','voice','budget','status');
CREATE TYPE ad_state AS ENUM ('learning','evaluating','winner','adjusting','replace','paused');

CREATE TABLE recommendations (
  id               BIGSERIAL PRIMARY KEY,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  target_type      TEXT NOT NULL CHECK (target_type IN ('campaign','adset','ad')),
  target_id        TEXT NOT NULL,
  type             TEXT NOT NULL,
  variable_changed rec_variable NOT NULL,
  hypothesis       TEXT NOT NULL,
  expected_effect  TEXT NOT NULL,
  baseline_metrics JSONB NOT NULL,
  cost_estimate    NUMERIC(14,2),
  status           rec_status NOT NULL DEFAULT 'proposed',
  approved_by      TEXT,
  approved_at      TIMESTAMPTZ,
  rejected_reason  TEXT,
  fingerprint      TEXT NOT NULL
);
CREATE INDEX ON recommendations (fingerprint);
CREATE INDEX ON recommendations (status);
CREATE INDEX ON recommendations (target_id);

CREATE TABLE executions (
  id                BIGSERIAL PRIMARY KEY,
  recommendation_id BIGINT REFERENCES recommendations(id),
  executed_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  tool              TEXT NOT NULL,
  params            JSONB NOT NULL,
  result            JSONB,
  error             TEXT
);

CREATE TABLE outcomes (
  id                BIGSERIAL PRIMARY KEY,
  recommendation_id BIGINT NOT NULL REFERENCES recommendations(id),
  measured_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  window_days       INT NOT NULL CHECK (window_days >= 3),
  metrics_after     JSONB NOT NULL,
  delta_pct         JSONB NOT NULL,
  verdict           TEXT NOT NULL CHECK (verdict IN ('improved','same','worse')),
  confidence        NUMERIC(3,2) NOT NULL CHECK (confidence BETWEEN 0 AND 1)
);

CREATE TABLE learnings (
  id              BIGSERIAL PRIMARY KEY,
  variable        rec_variable NOT NULL,
  statement       TEXT NOT NULL,
  evidence_ids    BIGINT[] NOT NULL,
  effect_pct_avg  NUMERIC(8,2),
  n_tests         INT NOT NULL DEFAULT 1,
  confidence      NUMERIC(3,2) NOT NULL CHECK (confidence BETWEEN 0 AND 1),
  contradictions  INT NOT NULL DEFAULT 0,
  status          TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','discarded')),
  last_updated    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE ad_states (
  ad_id             TEXT PRIMARY KEY,
  state             ad_state NOT NULL,
  since             TIMESTAMPTZ NOT NULL DEFAULT now(),
  reason            TEXT NOT NULL,
  spend_since_state NUMERIC(14,2) NOT NULL DEFAULT 0
);

CREATE TABLE ad_state_history (
  id         BIGSERIAL PRIMARY KEY,
  ad_id      TEXT NOT NULL,
  from_state ad_state,
  to_state   ad_state NOT NULL,
  reason     TEXT NOT NULL,
  changed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE video_jobs (
  job_id            TEXT PRIMARY KEY,
  recommendation_id BIGINT NOT NULL REFERENCES recommendations(id),
  status            TEXT NOT NULL,
  video_url         TEXT,
  audio_url         TEXT,
  final_url         TEXT,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE spend_guard (
  date            DATE PRIMARY KEY,
  spent_today     NUMERIC(14,2) NOT NULL DEFAULT 0,
  daily_cap       NUMERIC(14,2) NOT NULL,
  brake_triggered BOOLEAN NOT NULL DEFAULT false,
  brake_reason    TEXT
);
```

Notas:
- `fingerprint = sha256(type + ':' + target_id + ':' + valor_principal)`, donde `valor_principal` es el parámetro que cambia (ej. el nuevo presupuesto redondeado, el id del público, el hash del texto).
- Todas las escrituras van por el MCP con consultas parametrizadas. Ninguna herramienta expone SQL libre.

**Criterio de aceptación:** la migración corre desde cero en una base vacía y es reversible.

### Paso 2. Capa de frenos (módulo compartido)

Implementar un módulo `guards` que usen todas las herramientas de escritura:

1. `require_approved(recommendation_id)`: falla con `not_approved` si el estado no es `approved`.
2. `require_single_variable(recommendation, change)`: compara los campos modificados del cambio con `variable_changed`; falla con `multiple_variables` si cambia más de uno.
3. `require_under_cap(cost)`: lee `spend_guard` del día; falla con `daily_cap_exceeded` o `brake_active`.
4. `require_stock(product_id)`: consulta Tiendanube; falla con `out_of_stock`.
5. `log_execution(...)`: se llama siempre, con éxito o con error.

**Criterio de aceptación:** tests unitarios que prueban cada freno rechazando el caso inválido y aceptando el válido.

### Paso 3. Herramientas de Meta

1. Modificar `confirm_action` para recibir `recommendation_id` y aplicar, en orden: `require_approved`, coincidencia del cambio con la recomendación, `require_single_variable`, `require_under_cap`, `require_stock` si corresponde. Recién ahí ejecutar en Meta y pasar la recomendación a `executed`.
2. Implementar las herramientas nuevas de la sección 5.2. Todas son de tipo propose (sin efecto) y devuelven `proposal_id`.

**Criterio de aceptación:** en modo de prueba (sin llamar a Meta), un `confirm_action` sin aprobación no ejecuta y queda registrado en `executions` con error.

### Paso 4. Herramientas de Tiendanube

Implementar las herramientas de la sección 5.3 con la API pública de Tiendanube, solo lectura. Paginar los pedidos. Cachear productos hasta 15 minutos para no exceder el límite de la API.

**Criterio de aceptación:** `tn_get_sales_summary` de los últimos 90 días devuelve facturación, pedidos, ticket promedio y top productos.

### Paso 5. Herramientas de registro

Implementar las herramientas de la sección 5.5.
- `log_recommendation` calcula el `fingerprint` y, si existe uno igual con resultado `same` o `worse`, devuelve una advertencia `repeated_failed_fingerprint` junto con el id guardado.
- `log_outcome` calcula `delta_pct` por métrica contra `baseline_metrics` y asigna el veredicto: `improved` si la métrica principal mejora más de 10 %, `worse` si empeora más de 10 %, `same` en otro caso.
- `upsert_learning` suma `n_tests`, recalcula `effect_pct_avg` y, si la nueva evidencia contradice la lección, incrementa `contradictions`; con 2 contradicciones pasa a `discarded`.

**Criterio de aceptación:** flujo completo de prueba proposed → approved → executed → measured, con una lección creada.

### Paso 6. Higgsfield y voz

1. Implementar `generate_video`, `get_video_status` y `generate_voiceover` (sección 5.4) con los frenos del paso 2. `generate_video` exige además que la recomendación sea `new_variant` sobre un anuncio en estado `winner`.
2. Verificar si Higgsfield ofrece clonación de voz. Si no, integrar ElevenLabs en `generate_voiceover`.
3. Guardar el prompt base de Franco en el repositorio (`prompts/higgsfield_base.md`) y usarlo como plantilla, respetando la guía de marca de la sección 10.

**Criterio de aceptación:** una generación sin aprobación es rechazada; con aprobación devuelve `job_id`.

### Paso 7. Trabajos fijos

Implementar los tres trabajos de la sección 11 como procesos programados (cron o worker), sin IA:
- Seguimiento de `video_jobs` cada 5 minutos.
- Unión de voz y video con FFmpeg cuando ambos están listos; guardar `final_url`.
- Freno de emergencia cada hora: actualizar `spent_today` desde Meta, activar `brake_triggered` si supera el tope o si un anuncio gastó 3 veces el CPA objetivo sin ventas.

**Criterio de aceptación:** con un gasto simulado por encima del tope, `confirm_action` rechaza toda ejecución nueva.

### Paso 8. Despliegue y conexión

1. Desplegar el MCP en un servidor con HTTPS y autenticación.
2. Franco lo conecta en Claude Duet como conector personalizado.
3. Avisarle a Franco que el MCP está listo, con la lista de herramientas disponibles, para que Claude Duet arranque la Fase 2.

### Reglas para el agente implementador
- No relajar ningún freno para "facilitar" pruebas en producción; usar un modo de prueba explícito.
- Ninguna herramienta puede gastar plata ni cambiar Meta sin `recommendation_id` aprobado.
- Si una decisión de diseño no está en este documento, elegir la opción más segura y anotarla en `DECISIONES.md` en el repositorio.
