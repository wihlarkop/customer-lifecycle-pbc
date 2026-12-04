package cli

import (
	"errors"
	"io/fs"
	"net/url"
	"strings"

	"github.com/spf13/viper"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"
)

type config struct {
	databaseURL string
	scope       ports.Scope
}

func loadConfig() (config, error) {
	settings := viper.New()
	settings.SetConfigFile(".env")
	settings.SetConfigType("env")
	settings.AllowEmptyEnv(true)
	settings.SetDefault("salesforce_org", "salesforce-demo-org")
	settings.SetDefault("hubspot_portal", "hubspot-demo-portal")
	for _, key := range []string{"DATABASE_URL", "SALESFORCE_ORG", "HUBSPOT_PORTAL"} {
		if err := settings.BindEnv(strings.ToLower(key), key); err != nil {
			return config{}, errors.New("bind lifecycle configuration")
		}
	}
	if err := settings.ReadInConfig(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return config{}, errors.New("could not read .env configuration")
	}

	cfg := config{
		databaseURL: strings.TrimSpace(settings.GetString("database_url")),
		scope: ports.Scope{
			SourceAccount: strings.TrimSpace(settings.GetString("salesforce_org")),
			TargetAccount: strings.TrimSpace(settings.GetString("hubspot_portal")),
		},
	}
	parsed, err := url.Parse(cfg.databaseURL)
	if err != nil || (parsed.Scheme != "postgresql" && parsed.Scheme != "postgres") ||
		parsed.Hostname() == "" || strings.Trim(parsed.Path, "/") == "" || parsed.Fragment != "" {
		return config{}, errors.New("DATABASE_URL must be a direct PostgreSQL URL with a database name")
	}
	if !cfg.scope.Valid() {
		return config{}, errors.New("SALESFORCE_ORG and HUBSPOT_PORTAL must identify the fixture scope")
	}
	return cfg, nil
}
