package conf

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
)

func TestLoadExtensionsClientProfile(t *testing.T) {
	viper.Reset()
	AppConfig = Config{}
	t.Cleanup(func() {
		viper.Reset()
		AppConfig = Config{}
	})

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	content := `{
  "server": {"host": "127.0.0.1", "port": 8080},
  "database": {"type": "sqlite", "path": "data/test.db"},
  "log": {"level": "info"},
  "extensions": {
    "audit_retention_days": 30,
    "client_profile": {
      "exact_auto_user_texts": ["[compressed]"],
      "auto_user_wrapper_tags": ["system-reminder"],
      "trusted_source_keys": ["source", "origin"]
    }
  }
}`
	if err := os.WriteFile(cfgPath, []byte(content), 0644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	if err := Load(cfgPath); err != nil {
		t.Fatalf("Load: %v", err)
	}
	cp := AppConfig.Extensions.ClientProfile
	if len(cp.ExactAutoUserTexts) != 1 || cp.ExactAutoUserTexts[0] != "[compressed]" {
		t.Fatalf("unexpected ExactAutoUserTexts: %#v", cp.ExactAutoUserTexts)
	}
	if len(cp.AutoUserWrapperTags) != 1 || cp.AutoUserWrapperTags[0] != "system-reminder" {
		t.Fatalf("unexpected AutoUserWrapperTags: %#v", cp.AutoUserWrapperTags)
	}
	if len(cp.TrustedSourceKeys) != 2 || cp.TrustedSourceKeys[0] != "source" || cp.TrustedSourceKeys[1] != "origin" {
		t.Fatalf("unexpected TrustedSourceKeys: %#v", cp.TrustedSourceKeys)
	}
}
