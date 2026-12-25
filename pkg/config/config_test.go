package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadConfig(t *testing.T) {
	tests := []struct {
		name, content string
		wantErr       bool
	}{
		{"valid", `{"loggerConfig": {"filePath": "/log/test.log"}, "featureFlag": {"port": 8000}, "database": {"url": "127.0.0.1:3306"}}`, false},
		{"no database", `{"loggerConfig": {"filePath": "/log/test.log"}}`, true},
		{"invalid JSON", `{`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			GlobalConfig = &Config{}
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(tt.content), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := LoadConfig(dir, "config.json"); (err != nil) != tt.wantErr {
				t.Errorf("LoadConfig() = %v, want error: %t", err, tt.wantErr)
			}
		})
	}
	t.Run("missing file", func(t *testing.T) {
		if err := LoadConfig(t.TempDir(), "config.json"); err == nil {
			t.Error("LoadConfig() = nil, want an error")
		}
	})
}
