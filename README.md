# meta-ads-manager

![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)
![MCP](https://img.shields.io/badge/MCP-streamable%20HTTP-6E56CF)
![Postgres](https://img.shields.io/badge/Postgres-16-4169E1?logo=postgresql&logoColor=white)
![Deploy](https://img.shields.io/badge/deploy-Railway-0B0D0E?logo=railway&logoColor=white)

Servidor **MCP** en Go que le da a un agente de IA acceso controlado a una cuenta de
**Meta Ads**. Cruza los datos con las ventas reales de **Tiendanube**.

El agente puede leer, analizar y proponer cambios. Pero **no puede gastar plata ni tocar
Meta por su cuenta**. Cada cambio necesita la aprobación de una persona, y los frenos están
escritos en el código: no son instrucciones para el agente.

---

## Cómo funciona un cambio

```text
 Agente                    Servidor MCP                       Persona
 ──────                    ────────────                       ───────
 propose_*  ───────────▶  arma la propuesta (sin tocar Meta)
 log_recommendation ───▶  la registra en Postgres
                          link firmado de aprobación ──────▶  aprueba en /aprobar
                                                              con un código de 6 dígitos
 confirm_action ───────▶  frenos, en orden:
                            1. recomendación aprobada y sin usar
                            2. una sola variable por prueba
                            3. tope de gasto diario y freno de emergencia
                            4. stock real en Tiendanube
                          ejecuta en Meta y registra el resultado
```

Lo que no se negocia:

- **Ninguna escritura sin aprobación.** Cada aprobación es de un solo uso y vence.
- **Una variable por prueba:** público, texto, creativo, voz o presupuesto.
- **No repetir lo que falló.** Antes de proponer algo se compara su huella con los
  intentos anteriores.
- **Tope de gasto diario** en pesos argentinos, con un freno de emergencia que corre cada hora.
- **Nada de promocionar productos sin stock.**
- **El token de Meta no sale nunca del servidor.**

## Herramientas

| Grupo | Herramientas |
|-------|--------------|
| **Lectura de Meta** | `get_campaigns`, `get_campaigns_insights`, `get_adset_performance`, `get_ad_performance`, `get_daily_trend`, `get_conversion_funnel`, `get_audience_breakdown`, `get_budgets`, `get_account_diagnosis`, `get_recommendations` |
| **Segmentación y públicos** | `get_adset_targeting`, `search_targeting`, `get_audiences` |
| **Propuestas** (no escriben) | `propose_budget`, `propose_campaign_status`, `propose_adset_status`, `propose_ad_status`, `propose_audience`, `propose_audience_change` |
| **Ejecución** | `confirm_action`: lo único que escribe en Meta |
| **Registro y aprendizaje** | `log_recommendation`, `get_recommendations_log`, `reject_recommendation`, `get_approval_link`, `log_outcome`, `get_learnings`, `upsert_learning` |
| **Gasto y estado** | `get_spend_guard`, `set_daily_cap`, `get_ad_states`, `set_ad_state` |
| **Tiendanube** (sólo lectura) | `tn_get_products`, `tn_get_product`, `tn_get_orders`, `tn_get_sales_summary`, `tn_get_product_costs` |

## Arquitectura

Hexagonal. El dominio no depende de Meta, de Postgres ni del protocolo MCP.

```text
cmd/
  server        arranque, cableado y transporte HTTP
  migrate       migraciones de la base (goose)
  totp-setup    genera la clave del código de aprobación y muestra el QR
internal/
  domain        entidades, reglas y frenos (sin dependencias externas)
  ports         interfaces hacia Meta, Tiendanube y el registro
  app           casos de uso
  config        carga y valida el entorno; si algo falta, no arranca
  adapters/
    mcp         herramientas MCP y respuestas en español
    meta        cliente de la Graph API (el único que conoce el token)
    tiendanube  cliente de sólo lectura con caché
    postgres    registro de recomendaciones, ejecuciones y aprendizajes
    approvalweb páginas /aprobar y /tope
    totp        verificación del código de 6 dígitos
    oauth       servidor de recursos OAuth 2.1 para el conector de Claude
```

## Puesta en marcha

Requisitos: Go 1.26, y Docker si vas a correr los tests contra Postgres.

```bash
cp .env.example .env    # completar con tus valores
make run                # levanta el servidor en :8080, endpoint /mcp
```

| Comando | Qué hace |
|---------|----------|
| `make test` | Tests unitarios |
| `make test-db` | Tests de integración contra un Postgres efímero en Docker |
| `make cover` | Cobertura total |
| `make vet` | Análisis estático |
| `make docker` | Imagen distroless, sin shell y con usuario sin privilegios |
| `go run ./cmd/totp-setup` | Genera la clave de aprobación y muestra el QR para la app de autenticación |

## Configuración

Todas las variables están en [`.env.example`](.env.example). Las principales:

| Variable | Para qué |
|----------|----------|
| `META_TOKEN`, `META_AD_ACCOUNT_ID` | Acceso a la cuenta de anuncios. **Obligatorias.** |
| `DATABASE_URL` | Registro en Postgres. Sin ella, las herramientas del registro no se publican. |
| `APPROVAL_TOTP_SECRET` | Clave del código de aprobación. Sin ella se rechaza toda aprobación. |
| `PUBLIC_URL` | URL pública en HTTPS. La usan los links de aprobación y OAuth. |
| `OAUTH_ISSUER` | Authorization server, por ejemplo WorkOS AuthKit. Es el modo en que se conecta Claude. |
| `TIENDANUBE_ACCESS_TOKEN`, `TIENDANUBE_STORE_ID` | Ventas y stock reales. Sin ellas, el freno de stock rechaza todo. |
| `BUDGET_MAX_DAILY_ARS`, `BUDGET_MAX_INCREASE_FACTOR` | Techo de presupuesto diario y salto máximo en un solo cambio. |

Una configuración inválida corta el arranque con un mensaje claro: un freno mal configurado
es peor que no tener ninguno.

## Despliegue

Corre en **Railway**, con Postgres por red privada. Cada push a `main` despliega solo, y las
migraciones se aplican al arrancar.

## Documentación

- [`docs/ORQUESTACION.md`](docs/ORQUESTACION.md): el sistema completo, con roles, flujo y aprendizaje.
- [`DECISIONES.md`](DECISIONES.md): decisiones de diseño y sus motivos.
- [`docs/PROGRESO.html`](docs/PROGRESO.html): tablero de avance.
