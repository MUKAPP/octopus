package conf

import (
	"fmt"
	"os"
	"strings"

	"github.com/bestruirui/octopus/internal/utils/log"
	"github.com/spf13/viper"
)

type Server struct {
	Host string `mapstructure:"host"`
	Port int    `mapstructure:"port"`
}

type Log struct {
	Level string `mapstructure:"level"`
}

type Database struct {
	Type string `mapstructure:"type"`
	Path string `mapstructure:"path"`
}

const DefaultExtensionAuditRetentionDays = 30

type ExtensionClientProfile struct {
	ExactAutoUserTexts  []string `mapstructure:"exact_auto_user_texts" json:"exactAutoUserTexts,omitempty"`
	AutoUserWrapperTags []string `mapstructure:"auto_user_wrapper_tags" json:"autoUserWrapperTags,omitempty"`
	TrustedSourceKeys   []string `mapstructure:"trusted_source_keys" json:"trustedSourceKeys,omitempty"`
}

type Extensions struct {
	AuditRetentionDays int                    `mapstructure:"audit_retention_days"`
	ClientProfile      ExtensionClientProfile `mapstructure:"client_profile"`
}

type Config struct {
	Server     Server     `mapstructure:"server"`
	Log        Log        `mapstructure:"log"`
	Database   Database   `mapstructure:"database"`
	Extensions Extensions `mapstructure:"extensions"`
}

var AppConfig Config

func Load(path string) error {
	if path != "" {
		viper.SetConfigFile(path)
	} else {
		viper.SetConfigName("config")
		viper.SetConfigType("json")
		viper.AddConfigPath("data")
	}

	viper.AutomaticEnv()
	viper.SetEnvPrefix(APP_NAME)
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))

	setDefaults()

	if err := viper.ReadInConfig(); err == nil {
		log.Infof("Using config file: %s", viper.ConfigFileUsed())
	} else {
		if _, ok := err.(viper.ConfigFileNotFoundError); ok {
			log.Infof("Config file not found, creating default config")
			if err := os.MkdirAll("data", 0755); err != nil {
				log.Errorf("Failed to create data directory: %v", err)
			}
			if err := viper.SafeWriteConfigAs("data/config.json"); err != nil {
				log.Errorf("Failed to create default config: %v", err)
			}
		} else {
			return fmt.Errorf("error reading config file: %w", err)
		}
	}

	if err := viper.Unmarshal(&AppConfig); err != nil {
		return fmt.Errorf("unable to decode config into struct: %w", err)
	}
	if AppConfig.Extensions.AuditRetentionDays < 1 || AppConfig.Extensions.AuditRetentionDays > 3650 {
		return fmt.Errorf("extensions.audit_retention_days must be between 1 and 3650")
	}
	return nil
}

func setDefaults() {
	viper.SetDefault("server.host", "0.0.0.0")
	viper.SetDefault("server.port", 8080)
	viper.SetDefault("database.type", "sqlite")
	viper.SetDefault("database.path", "data/data.db")
	viper.SetDefault("log.level", "info")
	viper.SetDefault("extensions.audit_retention_days", DefaultExtensionAuditRetentionDays)
	viper.SetDefault("extensions.client_profile.exact_auto_user_texts", []string{})
	viper.SetDefault("extensions.client_profile.auto_user_wrapper_tags", []string{})
	viper.SetDefault("extensions.client_profile.trusted_source_keys", []string{})
}
