// Package config loads twelve-factor configuration from environment variables
// into a typed struct, validated once at start-up (LLD Application Bootstrap §3).
//
// Supported struct tags:
//
//	env:"NAME"          variable to read
//	default:"value"     used when the variable is empty
//	required:"true"     missing value is an error
//	secret:"true"       value is masked by Redacted()
//	validate:"oneof=a b" value must be one of the listed words
package config

import "time"

type Config struct {
	Env       string `env:"APP_ENV" default:"local" validate:"oneof=local test staging production"`
	Version   string `env:"APP_VERSION" default:"dev"`
	HTTP      HTTPConfig
	DB        DBConfig
	Storage   StorageConfig
	OIDC      OIDCConfig
	Telemetry TelemetryConfig
	Worker    WorkerConfig
	Crypto    CryptoConfig
	Keycloak  KeycloakConfig
	Payment   PaymentConfig
}

type HTTPConfig struct {
	Addr              string        `env:"HTTP_ADDR" default:":8080"`
	PublicBaseDomain  string        `env:"PUBLIC_BASE_DOMAIN" default:"localhost"` // unisys.cm → tenants are <slug>.unisys.cm
	ReadHeaderTimeout time.Duration `env:"HTTP_READ_HEADER_TIMEOUT" default:"5s"`
	ReadTimeout       time.Duration `env:"HTTP_READ_TIMEOUT" default:"30s"` // uploads go direct to storage
	WriteTimeout      time.Duration `env:"HTTP_WRITE_TIMEOUT" default:"30s"`
	IdleTimeout       time.Duration `env:"HTTP_IDLE_TIMEOUT" default:"120s"`
	ShutdownGrace     time.Duration `env:"HTTP_SHUTDOWN_GRACE" default:"25s"` // < orchestrator's 30 s kill
	DrainDelay        time.Duration `env:"HTTP_DRAIN_DELAY" default:"5s"`     // /readyz is 503 this long before Shutdown
	TrustedProxies    []string      `env:"HTTP_TRUSTED_PROXIES"`
}

type DBConfig struct {
	URL                 string        `env:"DATABASE_URL" required:"true" secret:"true"` // unisys_app
	OwnerURL            string        `env:"DATABASE_OWNER_URL" secret:"true"`           // unisys_owner, migrate/devtool only
	PlatformURL         string        `env:"DATABASE_PLATFORM_URL" secret:"true"`        // unisys_platform, tenant lookup + dispatcher reads
	MaxConns            int32         `env:"DB_MAX_CONNS" default:"20"`
	StatementTimeout    time.Duration `env:"DB_STATEMENT_TIMEOUT" default:"5s"`
	JobStatementTimeout time.Duration `env:"DB_JOB_STATEMENT_TIMEOUT" default:"60s"`
}

type StorageConfig struct {
	// AuditHotMonths is how many months the audit log keeps in the database before the worker
	// archives them to the bucket (migration 00037); `migrate audit-prune` takes the same number.
	AuditHotMonths int    `env:"AUDIT_HOT_MONTHS" default:"24" validate:"min=1,max=120"`
	Endpoint       string `env:"S3_ENDPOINT"`
	Region         string `env:"S3_REGION" default:"us-east-1"`
	Bucket         string `env:"S3_BUCKET" default:"unisys"`
	AccessKey      string `env:"S3_ACCESS_KEY" secret:"true"`
	SecretKey      string `env:"S3_SECRET_KEY" secret:"true"`
}

// PaymentConfig is the mobile-money aggregator (ADR-007). With no URL, MoMo payments are refused
// as provider_unavailable; with no secret, every callback is refused.
type PaymentConfig struct {
	AggregatorURL  string `env:"PAYMENT_AGGREGATOR_URL"`
	CallbackSecret string `env:"PAYMENT_CALLBACK_SECRET" secret:"true"`
	CallbackURL    string `env:"PAYMENT_CALLBACK_URL"`
}

type OIDCConfig struct {
	IssuerTemplate string `env:"OIDC_ISSUER_TEMPLATE" required:"true"` // https://auth.unisys.cm/realms/{tenant}
	Audience       string `env:"OIDC_AUDIENCE" default:"unisys-api"`
	// The web app's sign-in client in each realm. No secret: a public client with PKCE, as
	// locally; staging and production use a confidential client.
	WebClientID     string `env:"OIDC_WEB_CLIENT_ID" default:"unisys-web"`
	WebClientSecret string `env:"OIDC_WEB_CLIENT_SECRET" secret:"true"`
}

type TelemetryConfig struct {
	MetricsAddr string `env:"METRICS_ADDR"` // the api's internal /metrics listener; empty: off. Never publish this port
	LogLevel    string `env:"LOG_LEVEL" default:"info" validate:"oneof=debug info warn error"`
}

type WorkerConfig struct {
	Queues      string        `env:"WORKER_QUEUES" default:"default=20,payments=10,notify=20,pdf=4"`
	OutboxBatch int           `env:"OUTBOX_BATCH" default:"100"`
	OutboxPoll  time.Duration `env:"OUTBOX_POLL" default:"2s"`
	StopGrace   time.Duration `env:"WORKER_STOP_GRACE" default:"25s"`
	HealthAddr  string        `env:"WORKER_HEALTH_ADDR" default:":8090"` // /healthz + /readyz for the orchestrator
}

type CryptoConfig struct {
	KMSKeyID       string `env:"KMS_KEY_ID"`
	LocalMasterKey string `env:"LOCAL_MASTER_KEY" secret:"true"` // local only
}

// KeycloakConfig reaches the Keycloak admin REST API (staff invitations).
// Empty AdminURL means not configured. Production authenticates with a
// confidential client (client-credentials grant); the admin username/password
// grant (client admin-cli) is for local and test only.
type KeycloakConfig struct {
	AdminURL     string `env:"KEYCLOAK_ADMIN_URL"`                    // http://localhost:8081
	AdminRealm   string `env:"KEYCLOAK_ADMIN_REALM" default:"master"` // realm the admin credentials live in
	ClientID     string `env:"KEYCLOAK_ADMIN_CLIENT_ID"`
	ClientSecret string `env:"KEYCLOAK_ADMIN_CLIENT_SECRET" secret:"true"`
	Username     string `env:"KEYCLOAK_ADMIN_USERNAME"`               // local/test only
	Password     string `env:"KEYCLOAK_ADMIN_PASSWORD" secret:"true"` // local/test only
}

// Configured reports whether the admin API URL is set.
func (k KeycloakConfig) Configured() bool { return k.AdminURL != "" }

// IsLocal reports whether the app runs on a developer machine.
func (c Config) IsLocal() bool { return c.Env == "local" }
