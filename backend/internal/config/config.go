package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

// Environment names.
const (
	EnvDevelopment = "development"
	EnvProduction  = "production"
)

// devInsecureMasterKey is a fixed, well-known key used only in development when
// FMS_MASTER_KEY is absent. It must never be used in production.
const devInsecureMasterKey = "ZGV2LWluc2VjdXJlLW1hc3Rlci1rZXktMzJieXRlcyEhMTI="

// Config holds all runtime configuration, parsed once at startup.
type Config struct {
	Env             string
	HTTPAddr        string
	DataDir         string
	MasterKey       string
	LogLevel        string
	OTLPEndpoint    string
	OTelServiceName string
	IdleTimeout     time.Duration
	ImportMaxUploadBytes int64
	ImportFileRetention  time.Duration
	ImportHistoryRetention time.Duration

	SessionTTL          time.Duration
	Argon2MemoryKiB     uint32
	Argon2Iterations    uint32
	Argon2Parallelism   uint8
	FirstUserIsOperator bool
	PasswordMinLength   int

	// MasterKeyIsDevDefault is true when the insecure development master key was
	// substituted because FMS_MASTER_KEY was not set. The caller should log a
	// warning when this is true.
	MasterKeyIsDevDefault bool
}

// Load reads configuration from environment variables, applying defaults and
// validating required values. In production it refuses to boot when a required
// secret is missing, returning a single error that lists every missing key.
func Load() (*Config, error) {
	cfg := &Config{
		Env:             getenv("FMS_ENV", EnvDevelopment),
		HTTPAddr:        getenv("FMS_HTTP_ADDR", ":8080"),
		DataDir:         getenv("FMS_DATA_DIR", "./data"),
		MasterKey:       os.Getenv("FMS_MASTER_KEY"),
		LogLevel:        getenv("FMS_LOG_LEVEL", "info"),
		OTLPEndpoint:    os.Getenv("FMS_OTEL_EXPORTER_OTLP_ENDPOINT"),
		OTelServiceName: getenv("FMS_OTEL_SERVICE_NAME", "fms"),
	}

	switch cfg.Env {
	case EnvDevelopment, EnvProduction:
	default:
		return nil, fmt.Errorf("invalid FMS_ENV %q: must be %q or %q", cfg.Env, EnvDevelopment, EnvProduction)
	}

	switch cfg.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return nil, fmt.Errorf("invalid FMS_LOG_LEVEL %q: must be debug|info|warn|error", cfg.LogLevel)
	}

	idle, err := time.ParseDuration(getenv("FMS_IDLE_TIMEOUT", "15m"))
	if err != nil {
		return nil, fmt.Errorf("invalid FMS_IDLE_TIMEOUT: %w", err)
	}
	cfg.IdleTimeout = idle

	uploadBytes, err := getuint("FMS_IMPORT_MAX_UPLOAD_BYTES", 10485760)
	if err != nil {
		return nil, err
	}
	if uploadBytes == 0 {
		return nil, fmt.Errorf("invalid FMS_IMPORT_MAX_UPLOAD_BYTES: must be greater than 0")
	}
	cfg.ImportMaxUploadBytes = int64(uploadBytes)

	fileRetention, err := time.ParseDuration(getenv("FMS_IMPORT_FILE_RETENTION", "168h"))
	if err != nil {
		return nil, fmt.Errorf("invalid FMS_IMPORT_FILE_RETENTION: %w", err)
	}
	if fileRetention <= 0 {
		return nil, fmt.Errorf("invalid FMS_IMPORT_FILE_RETENTION: must be greater than 0")
	}
	cfg.ImportFileRetention = fileRetention

	historyRetention, err := time.ParseDuration(getenv("FMS_IMPORT_HISTORY_RETENTION", "4320h"))
	if err != nil {
		return nil, fmt.Errorf("invalid FMS_IMPORT_HISTORY_RETENTION: %w", err)
	}
	if historyRetention <= 0 {
		return nil, fmt.Errorf("invalid FMS_IMPORT_HISTORY_RETENTION: must be greater than 0")
	}
	if historyRetention < fileRetention {
		return nil, fmt.Errorf("invalid FMS_IMPORT_HISTORY_RETENTION: must be greater than or equal to FMS_IMPORT_FILE_RETENTION")
	}
	cfg.ImportHistoryRetention = historyRetention

	ttl, err := time.ParseDuration(getenv("FMS_SESSION_TTL", "720h"))
	if err != nil {
		return nil, fmt.Errorf("invalid FMS_SESSION_TTL: %w", err)
	}
	cfg.SessionTTL = ttl

	mem, err := getuint("FMS_ARGON2_MEMORY_KIB", 65536)
	if err != nil {
		return nil, err
	}
	cfg.Argon2MemoryKiB = uint32(mem)

	iter, err := getuint("FMS_ARGON2_ITERATIONS", 3)
	if err != nil {
		return nil, err
	}
	cfg.Argon2Iterations = uint32(iter)

	par, err := getuint("FMS_ARGON2_PARALLELISM", 2)
	if err != nil {
		return nil, err
	}
	cfg.Argon2Parallelism = uint8(par)

	pwMin, err := getuint("FMS_PASSWORD_MIN_LENGTH", 10)
	if err != nil {
		return nil, err
	}
	cfg.PasswordMinLength = int(pwMin)

	cfg.FirstUserIsOperator = getbool("FMS_FIRST_USER_IS_OPERATOR", true)

	var missing []string
	if cfg.MasterKey == "" {
		if cfg.Env == EnvProduction {
			missing = append(missing, "FMS_MASTER_KEY")
		} else {
			cfg.MasterKey = devInsecureMasterKey
			cfg.MasterKeyIsDevDefault = true
		}
	}

	if len(missing) > 0 {
		return nil, fmt.Errorf("missing required configuration: %s", strings.Join(missing, ", "))
	}

	return cfg, nil
}

// SlogLevel maps the configured log level string to a slog.Level.
func (c *Config) SlogLevel() slog.Level {
	switch c.LogLevel {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func getuint(key string, def uint64) (uint64, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	n, err := strconv.ParseUint(v, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", key, err)
	}
	return n, nil
}

func getbool(key string, def bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}
