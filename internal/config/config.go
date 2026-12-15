// Package config carga y valida la configuración del servidor desde el entorno.
//
// Constitución, Principio I: el token de Meta sólo se obtiene de variables de
// entorno y nunca debe filtrarse en logs ni en representaciones de la config.
// Principio (fail-fast): si falta una credencial obligatoria, el arranque debe
// fallar de forma explícita, nunca arrancar en estado degradado.
package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

const (
	defaultAPIVersion = "v25.0"
	defaultPort       = "8080"
	defaultEndpoint   = "/mcp"
)

// Errores de configuración. Son sentinelas para que el arranque (y los tests)
// puedan distinguir la causa con errors.Is.
var (
	ErrMissingToken   = errors.New("config: falta META_TOKEN")
	ErrMissingAccount = errors.New("config: falta META_AD_ACCOUNT_ID")
	ErrInvalidAccount = errors.New("config: META_AD_ACCOUNT_ID debe tener el prefijo 'act_'")
)

// Config contiene la configuración validada del servidor.
type Config struct {
	AccessToken string // secreto — no debe loguearse jamás
	AccountID   string
	APIVersion  string
	Port        string
	Endpoint    string
	AuthToken   string                   // bearer heredado del endpoint MCP; vacío = deshabilitado
	OAuth       OAuthConfig              // validación de access tokens OAuth; vacía = deshabilitada
	Thresholds  domain.Thresholds        // umbrales de negocio (Principio VIII)
	Sufficiency domain.SufficiencyPolicy // mínimos de muestra (Principio IX)
	Guardrails  domain.Guardrails        // límites de seguridad de escritura de presupuesto
	DatabaseURL string                   // secreto — registro compartido; vacío = registro apagado
	Timezone    *time.Location           // zona horaria de la cuenta: define el "día" del tope de gasto
	// ApprovalTOTPSecret es secreto: la clave del código de 6 dígitos con el que
	// Franco aprueba. Vacía = toda aprobación se rechaza (DECISIONES.md #24).
	ApprovalTOTPSecret string
	// Tiendanube es la conexión de sólo lectura con la tienda; apagada si falta.
	Tiendanube TiendanubeConfig
	// Recovery son los mails de recuperación de carritos; apagado si falta.
	Recovery RecoveryConfig
	// Storage es el bucket de los creativos; apagado si falta.
	Storage StorageConfig
	// Identity es la página y la cuenta de Instagram de los anuncios nuevos.
	Identity IdentityConfig
	// PublicURL es la URL pública del servidor (PUBLIC_URL), sin barra final.
	// Con ella se arman los links de la página de aprobación; vacía = apagada.
	PublicURL string
}

// Load lee la configuración usando la función getenv provista (normalmente
// os.Getenv), validando lo obligatorio y aplicando defaults. La inyección de
// getenv mantiene la función testeable sin tocar el entorno del proceso.
func Load(getenv func(string) string) (*Config, error) {
	token := strings.TrimSpace(getenv("META_TOKEN"))
	if token == "" {
		return nil, ErrMissingToken
	}

	account := strings.TrimSpace(getenv("META_AD_ACCOUNT_ID"))
	if account == "" {
		return nil, ErrMissingAccount
	}
	if !strings.HasPrefix(account, "act_") {
		return nil, fmt.Errorf("%w (recibido: %q)", ErrInvalidAccount, account)
	}

	apiVersion := strings.TrimSpace(getenv("META_API_VERSION"))
	if apiVersion == "" {
		apiVersion = defaultAPIVersion
	}

	port := strings.TrimSpace(getenv("PORT"))
	if port == "" {
		port = defaultPort
	}

	thresholds, sufficiency, err := loadBusinessRules(getenv)
	if err != nil {
		return nil, err
	}

	guardrails, err := loadGuardrails(getenv)
	if err != nil {
		return nil, err
	}

	oauthCfg, err := loadOAuth(getenv, defaultEndpoint)
	if err != nil {
		return nil, err
	}

	tz, err := loadTimezone(getenv)
	if err != nil {
		return nil, err
	}

	tn, err := loadTiendanube(getenv)
	if err != nil {
		return nil, err
	}

	publicURL, err := loadPublicURL(getenv)
	if err != nil {
		return nil, err
	}

	storageCfg, err := loadStorage(getenv)
	if err != nil {
		return nil, err
	}
	recoveryCfg, err := loadRecovery(getenv)
	if err != nil {
		return nil, err
	}
	identity, err := loadIdentity(getenv)
	if err != nil {
		return nil, err
	}

	return &Config{
		AccessToken: token,
		AccountID:   account,
		APIVersion:  apiVersion,
		Port:        port,
		Endpoint:    defaultEndpoint,
		AuthToken:   strings.TrimSpace(getenv("MCP_AUTH_TOKEN")),
		OAuth:       oauthCfg,
		Thresholds:  thresholds,
		Sufficiency: sufficiency,
		Guardrails:  guardrails,
		DatabaseURL: strings.TrimSpace(getenv("DATABASE_URL")),
		Timezone:    tz,

		ApprovalTOTPSecret: strings.TrimSpace(getenv("APPROVAL_TOTP_SECRET")),
		Tiendanube:         tn,
		PublicURL:          publicURL,
		Recovery:           recoveryCfg,
		Storage:            storageCfg,
		Identity:           identity,
	}, nil
}

// loadPublicURL lee PUBLIC_URL. Es opcional, pero si está tiene que ser HTTPS:
// por ahí viajan los links de aprobación.
func loadPublicURL(getenv func(string) string) (string, error) {
	raw := strings.TrimSpace(getenv("PUBLIC_URL"))
	if raw == "" {
		return "", nil
	}
	if err := requireHTTPS(raw, "PUBLIC_URL"); err != nil {
		return "", err
	}
	return strings.TrimSuffix(raw, "/"), nil
}

// defaultTimezone es la zona horaria de la cuenta de Meta (DECISIONES.md #9).
const defaultTimezone = "America/Argentina/Buenos_Aires"

// ErrInvalidTimezone: ACCOUNT_TIMEZONE no es una zona horaria IANA válida.
var ErrInvalidTimezone = errors.New("config: ACCOUNT_TIMEZONE no es una zona horaria válida")

func loadTimezone(getenv func(string) string) (*time.Location, error) {
	name := strings.TrimSpace(getenv("ACCOUNT_TIMEZONE"))
	if name == "" {
		name = defaultTimezone
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("%w (recibido: %q): %v", ErrInvalidTimezone, name, err)
	}
	return loc, nil
}

// loadGuardrails carga los límites de seguridad de escritura de presupuesto
// (feature 010). Un valor presente pero inválido es un error de arranque
// explícito: un guardrail mal configurado es peor que no tenerlo, porque da una
// falsa sensación de protección sobre gasto real.
func loadGuardrails(getenv func(string) string) (domain.Guardrails, error) {
	g := domain.DefaultGuardrails()

	factor, err := floatEnv(getenv, "BUDGET_MAX_INCREASE_FACTOR", g.MaxIncreaseFactor)
	if err != nil {
		return g, err
	}
	if factor < 1 {
		return g, fmt.Errorf("config: BUDGET_MAX_INCREASE_FACTOR debe ser >= 1 (recibido: %v)", factor)
	}
	g.MaxIncreaseFactor = factor

	techo, err := floatEnv(getenv, "BUDGET_MAX_DAILY_ARS", g.MaxDailyBudget.Pesos())
	if err != nil {
		return g, err
	}
	if techo <= 0 {
		return g, fmt.Errorf("config: BUDGET_MAX_DAILY_ARS debe ser mayor a cero (recibido: %v)", techo)
	}
	g.MaxDailyBudget = domain.MoneyFromPesos(techo)

	return g, nil
}

// loadBusinessRules parte de los defaults y aplica overrides numéricos del
// entorno (Principios VIII y IX). Un valor presente pero inválido es un error
// de arranque explícito (fail-fast), no se ignora en silencio.
func loadBusinessRules(getenv func(string) string) (domain.Thresholds, domain.SufficiencyPolicy, error) {
	th := domain.DefaultThresholds()
	su := domain.DefaultSufficiency()

	var err error
	if th.MinROAS, err = floatEnv(getenv, "ROAS_MIN", th.MinROAS); err != nil {
		return th, su, err
	}
	if th.LinkCTRMin, err = floatEnv(getenv, "LINK_CTR_MIN", th.LinkCTRMin); err != nil {
		return th, su, err
	}
	if th.MaxFrequency, err = floatEnv(getenv, "FREQUENCY_MAX", th.MaxFrequency); err != nil {
		return th, su, err
	}
	if th.AvgTicket, err = floatEnv(getenv, "AVG_TICKET", th.AvgTicket); err != nil {
		return th, su, err
	}
	if su.MinPurchases, err = intEnv(getenv, "MIN_PURCHASES", su.MinPurchases); err != nil {
		return th, su, err
	}
	if su.MinImpressions, err = intEnv(getenv, "MIN_IMPRESSIONS", su.MinImpressions); err != nil {
		return th, su, err
	}
	if su.MinLinkClicks, err = intEnv(getenv, "MIN_LINK_CLICKS", su.MinLinkClicks); err != nil {
		return th, su, err
	}
	var minDays int64
	if minDays, err = intEnv(getenv, "MIN_DAYS", int64(su.MinDays)); err != nil {
		return th, su, err
	}
	su.MinDays = int(minDays)

	return th, su, nil
}

// floatEnv devuelve el valor del entorno como float64, o el default si está
// vacío. Si está presente pero no es numérico, devuelve error.
func floatEnv(getenv func(string) string, key string, def float64) (float64, error) {
	raw := strings.TrimSpace(getenv(key))
	if raw == "" {
		return def, nil
	}
	v, parseErr := strconv.ParseFloat(raw, 64)
	if parseErr != nil {
		return 0, fmt.Errorf("config: %s debe ser numérico (recibido: %q)", key, raw)
	}
	return v, nil
}

// intEnv devuelve el valor del entorno como int64, o el default si está vacío.
func intEnv(getenv func(string) string, key string, def int64) (int64, error) {
	raw := strings.TrimSpace(getenv(key))
	if raw == "" {
		return def, nil
	}
	v, parseErr := strconv.ParseInt(raw, 10, 64)
	if parseErr != nil {
		return 0, fmt.Errorf("config: %s debe ser un entero (recibido: %q)", key, raw)
	}
	return v, nil
}

// String devuelve una representación segura de la config con el token redactado.
// Implementa fmt.Stringer para que cualquier log accidental nunca exponga el
// secreto (Constitución, Principio I).
func (c *Config) String() string {
	return fmt.Sprintf(
		"Config{AccountID:%s APIVersion:%s Port:%s Endpoint:%s AccessToken:%s Registry:%s Approvals:%s Tiendanube:%s Recovery:%s Storage:%s Identity:%s}",
		c.AccountID, c.APIVersion, c.Port, c.Endpoint, redact(c.AccessToken), registryState(c.DatabaseURL), approvalState(c.ApprovalTOTPSecret),
		c.Tiendanube.state(), c.Recovery.state(), c.Storage.state(), c.Identity.state(),
	)
}

// redact enmascara un secreto dejando sólo una pista mínima para diagnóstico.
func redact(secret string) string {
	if secret == "" {
		return "<vacío>"
	}
	if len(secret) <= 8 {
		return "***"
	}
	return secret[:4] + "…***"
}

// registryState dice si el registro está configurado sin mostrar la URL, que
// lleva la contraseña de la base.
func registryState(url string) string {
	if url == "" {
		return "apagado"
	}
	return "postgres"
}

// approvalState dice cómo se verifican las aprobaciones sin mostrar la clave.
func approvalState(secret string) string {
	if secret == "" {
		return "rechazar_todo"
	}
	return "codigo_6_digitos"
}
