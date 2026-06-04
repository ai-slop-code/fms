package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		wantErr []string // substrings expected in the error, empty => no error
		check   func(t *testing.T, c *Config)
	}{
		{
			name: "defaults in development",
			env:  map[string]string{},
			check: func(t *testing.T, c *Config) {
				if c.Env != EnvDevelopment {
					t.Fatalf("env: got %v want %v", c.Env, EnvDevelopment)
				}
				if c.HTTPAddr != ":8080" {
					t.Fatalf("http addr: got %v want %v", c.HTTPAddr, ":8080")
				}
				if c.DataDir != "./data" {
					t.Fatalf("data dir: got %v want %v", c.DataDir, "./data")
				}
				if c.IdleTimeout != 15*time.Minute {
					t.Fatalf("idle timeout: got %v want %v", c.IdleTimeout, 15*time.Minute)
				}
				if c.ImportMaxUploadBytes != 10485760 {
					t.Fatalf("import max upload bytes: got %v want %v", c.ImportMaxUploadBytes, int64(10485760))
				}
				if c.ImportFileRetention != 168*time.Hour {
					t.Fatalf("import file retention: got %v want %v", c.ImportFileRetention, 168*time.Hour)
				}
				if c.ImportHistoryRetention != 4320*time.Hour {
					t.Fatalf("import history retention: got %v want %v", c.ImportHistoryRetention, 4320*time.Hour)
				}
				if !c.MasterKeyIsDevDefault || c.MasterKey == "" {
					t.Fatalf("dev master key: got default=%v key=%q want default key", c.MasterKeyIsDevDefault, c.MasterKey)
				}
			},
		},
		{
			name:    "production missing master key lists key",
			env:     map[string]string{"FMS_ENV": "production"},
			wantErr: []string{"FMS_MASTER_KEY"},
		},
		{
			name: "production with master key",
			env: map[string]string{
				"FMS_ENV":        "production",
				"FMS_MASTER_KEY": "abc",
			},
			check: func(t *testing.T, c *Config) {
				if c.MasterKeyIsDevDefault {
					t.Fatalf("master key: got dev default, want provided key")
				}
				if c.MasterKey != "abc" {
					t.Fatalf("master key: got %q want %q", c.MasterKey, "abc")
				}
			},
		},
		{
			name:    "invalid env",
			env:     map[string]string{"FMS_ENV": "staging"},
			wantErr: []string{"invalid FMS_ENV"},
		},
		{
			name:    "invalid log level",
			env:     map[string]string{"FMS_LOG_LEVEL": "trace"},
			wantErr: []string{"invalid FMS_LOG_LEVEL"},
		},
		{
			name:    "invalid idle timeout",
			env:     map[string]string{"FMS_IDLE_TIMEOUT": "soon"},
			wantErr: []string{"invalid FMS_IDLE_TIMEOUT"},
		},
		{
			name: "custom idle timeout parsed",
			env:  map[string]string{"FMS_IDLE_TIMEOUT": "1h30m"},
			check: func(t *testing.T, c *Config) {
				if c.IdleTimeout != 90*time.Minute {
					t.Fatalf("idle timeout: got %v want %v", c.IdleTimeout, 90*time.Minute)
				}
			},
		},
		{
			name:    "invalid import max upload bytes",
			env:     map[string]string{"FMS_IMPORT_MAX_UPLOAD_BYTES": "0"},
			wantErr: []string{"invalid FMS_IMPORT_MAX_UPLOAD_BYTES"},
		},
		{
			name:    "invalid import file retention",
			env:     map[string]string{"FMS_IMPORT_FILE_RETENTION": "0h"},
			wantErr: []string{"invalid FMS_IMPORT_FILE_RETENTION"},
		},
		{
			name:    "history retention must cover file retention",
			env:     map[string]string{"FMS_IMPORT_FILE_RETENTION": "48h", "FMS_IMPORT_HISTORY_RETENTION": "24h"},
			wantErr: []string{"invalid FMS_IMPORT_HISTORY_RETENTION"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, k := range []string{
				"FMS_ENV", "FMS_HTTP_ADDR", "FMS_DATA_DIR", "FMS_MASTER_KEY",
				"FMS_LOG_LEVEL", "FMS_OTEL_EXPORTER_OTLP_ENDPOINT",
					"FMS_OTEL_SERVICE_NAME", "FMS_IDLE_TIMEOUT",
					"FMS_IMPORT_MAX_UPLOAD_BYTES", "FMS_IMPORT_FILE_RETENTION",
					"FMS_IMPORT_HISTORY_RETENTION",
			} {
				t.Setenv(k, "")
			}
			for k, v := range tt.env {
				t.Setenv(k, v)
			}

			cfg, err := Load()
			if len(tt.wantErr) > 0 {
				if err == nil {
					t.Fatalf("Load: got nil error, want error containing %v", tt.wantErr)
				}
				for _, want := range tt.wantErr {
					if !strings.Contains(err.Error(), want) {
						t.Fatalf("Load error: got %q want substring %q", err.Error(), want)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: unexpected error %v", err)
			}
			if tt.check != nil {
				tt.check(t, cfg)
			}
		})
	}
}
