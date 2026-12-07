package app

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// Env is the value of SCHULKERN_ENV. None of the values changes authentication.
type Env string

const (
	EnvProduction  Env = "production"  // a school's installation
	EnvTest        Env = "test"        // the test instance
	EnvDevelopment Env = "development" // a developer machine or a journey run
)

// Config is the environment of one installation (OPERATIONS-AND-DEPLOYMENT
// §2). There are no config files. Each slice adds the variables it first uses.
type Config struct {
	Env        Env
	BaseURL    *url.URL // canonical origin: scheme and host, no path
	ListenAddr string
	DBURL      string
}

// LoadConfig reads the configuration. It reports every problem at once, by
// variable name and never by value.
func LoadConfig(getenv func(string) string) (Config, error) {
	var cfg Config
	var problems []string

	switch env := Env(getenv("SCHULKERN_ENV")); env {
	case EnvProduction, EnvTest, EnvDevelopment:
		cfg.Env = env
	case "":
		problems = append(problems, "SCHULKERN_ENV is required (production, test or development)")
	default:
		problems = append(problems, "SCHULKERN_ENV must be production, test or development")
	}

	if raw := getenv("SCHULKERN_BASE_URL"); raw == "" {
		problems = append(problems, "SCHULKERN_BASE_URL is required")
	} else if u, err := parseOrigin(raw); err != nil {
		problems = append(problems, "SCHULKERN_BASE_URL "+err.Error())
	} else if u.Scheme == "http" && cfg.Env != EnvDevelopment {
		problems = append(problems, "SCHULKERN_BASE_URL must be https outside development")
	} else {
		cfg.BaseURL = u
	}

	cfg.ListenAddr = getenv("SCHULKERN_LISTEN_ADDR")
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = "127.0.0.1:8080"
	}

	cfg.DBURL = getenv("SCHULKERN_DB_URL")
	if cfg.DBURL == "" {
		problems = append(problems, "SCHULKERN_DB_URL is required")
	}

	if len(problems) > 0 {
		return Config{}, errors.New("configuration: " + strings.Join(problems, "; "))
	}
	return cfg, nil
}

// parseOrigin accepts "https://host[:port]" (http too; the caller decides) without path, query or user.
func parseOrigin(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errors.New("is not a URL")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return nil, errors.New("must start with https://")
	}
	if u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, fmt.Errorf("must be an origin like https://schule.example.ch")
	}
	u.Path = ""
	return u, nil
}
