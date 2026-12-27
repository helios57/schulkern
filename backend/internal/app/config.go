package app

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/crypto"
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
	SMTP       SMTP
	// BlobDir is the file store's directory (SCHULKERN_BLOB_DIR, REQ-TECH-DB-006).
	BlobDir string
	// FeedbackToken is the bearer token of the feedback export (SCHULKERN_FEEDBACK_TOKEN): required on
	// the test instance, optional in development (without it the routes refuse every call), unused in
	// production, which has no feedback.
	FeedbackToken string
	// FieldKeys encrypt the TOTP secrets and later the health tier (SCHULKERN_FIELD_KEYS, "v2:<hex>,v1:<hex>":
	// the first encrypts, all decrypt). Required in production (UJ-12.E1); elsewhere, without it no
	// second factor can be set up.
	FieldKeys *crypto.Keys
	// OperatorEmail receives the watchdog's alerts and the restore-test results
	// (SCHULKERN_OPERATOR_EMAIL). Required outside development, where without it nothing is mailed.
	OperatorEmail string
	// Features are the enabled features (SCHULKERN_FEATURES, a comma list; empty: core only). A name
	// the build does not know refuses the start (internal/core/feature, ADR-24).
	Features []string
	// Demo turns the demo mode on (SCHULKERN_DEMO=1, REQ-TECH-QA-012): the demo start page and the demo
	// sign-in. Refused in production. DemoVideosURL (SCHULKERN_DEMO_VIDEOS_URL, optional, https) is
	// where the demo start page links the tutorial videos.
	Demo bool
	// CommuneMail lets the confirmations of the children go to their communes by email (SCHULKERN_COMMUNE_MAIL=1, REQ-CUST-COMM-037). Off by default, and refused on a demo.
	CommuneMail   bool
	DemoVideosURL string
	// DemoMailDomain (SCHULKERN_DEMO_MAIL_DOMAIN, optional, demo only; ignored without SCHULKERN_DEMO)
	// is the one domain of every address on the public demo (REQ-TECH-QA-012): the personas sign in
	// under their role addresses there, every address entered must belong to it, and mail to any
	// other domain is never sent.
	DemoMailDomain notify.MailDomain
	// GalleryDir holds the journey screenshots of the test image (SCHULKERN_GALLERY_DIR); outside
	// production they are served at /gallery/<sha>/. Empty: no gallery.
	GalleryDir string
	// Google and Microsoft are the school's OAuth clients (GOOGLE_OAUTH_CLIENT_ID and _SECRET;
	// MICROSOFT_OAUTH_CLIENT_ID, _SECRET and _TENANT_ID, the tenant's GUID); nil without. Only a
	// configured provider is offered, and only once the school switches it on (slice 1C.4).
	Google    *OAuthClient
	Microsoft *OAuthClient
}

// OAuthClient is a client registered at a provider: its redirect URI is
// <SCHULKERN_BASE_URL>/auth/oauth/<google|microsoft>/callback.
type OAuthClient struct {
	ID     string
	Secret string
	Tenant string // Microsoft only
}

// OAuthProviders returns the configured providers at their real endpoints.
func (c Config) OAuthProviders() []oidc.Provider {
	var out []oidc.Provider
	if c.Microsoft != nil {
		out = append(out, oidc.MicrosoftProvider(c.Microsoft.ID, c.Microsoft.Secret, c.Microsoft.Tenant))
	}
	if c.Google != nil {
		out = append(out, oidc.GoogleProvider(c.Google.ID, c.Google.Secret))
	}
	return out
}

// minFeedbackToken is the shortest bearer token the feedback routes accept.
const minFeedbackToken = 32

// Feedback reports whether the installation takes feedback: everywhere but in production (ADR-25).
func (c Config) Feedback() bool { return c.Env != EnvProduction }

// SMTP is the outgoing mail server (SMTP_HOST, SMTP_PORT, SMTP_USER, SMTP_PASSWORD, SMTP_FROM).
type SMTP struct {
	Host     string
	Port     string // default 587
	User     string // empty: no authentication
	Password string
	From     string // the sender address of every email
}

// Addr is host:port.
func (s SMTP) Addr() string { return net.JoinHostPort(s.Host, s.Port) }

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

	cfg.SMTP = SMTP{Host: getenv("SMTP_HOST"), Port: getenv("SMTP_PORT"), User: getenv("SMTP_USER"), Password: getenv("SMTP_PASSWORD"), From: getenv("SMTP_FROM")}
	if cfg.SMTP.Host == "" {
		problems = append(problems, "SMTP_HOST is required")
	}
	if cfg.SMTP.Port == "" {
		cfg.SMTP.Port = "587"
	} else if port, err := strconv.Atoi(cfg.SMTP.Port); err != nil || port < 1 || port > 65535 {
		problems = append(problems, "SMTP_PORT must be a port number")
	}
	if cfg.SMTP.From == "" {
		problems = append(problems, "SMTP_FROM is required")
	} else if _, err := auth.NormalizeEmail(cfg.SMTP.From); err != nil {
		problems = append(problems, "SMTP_FROM must be an email address")
	}
	if (cfg.SMTP.User == "") != (cfg.SMTP.Password == "") {
		problems = append(problems, "SMTP_USER and SMTP_PASSWORD must be set together")
	}

	cfg.OperatorEmail = getenv("SCHULKERN_OPERATOR_EMAIL")
	if cfg.OperatorEmail == "" && cfg.Env != EnvDevelopment {
		problems = append(problems, "SCHULKERN_OPERATOR_EMAIL is required outside development (the watchdog's alerts go there)")
	} else if cfg.OperatorEmail != "" {
		if _, err := auth.NormalizeEmail(cfg.OperatorEmail); err != nil {
			problems = append(problems, "SCHULKERN_OPERATOR_EMAIL must be an email address")
		}
	}

	cfg.BlobDir = getenv("SCHULKERN_BLOB_DIR")
	if cfg.BlobDir == "" {
		problems = append(problems, "SCHULKERN_BLOB_DIR is required")
	}

	if cfg.Env != EnvProduction {
		cfg.FeedbackToken = getenv("SCHULKERN_FEEDBACK_TOKEN")
		switch {
		case cfg.FeedbackToken == "" && cfg.Env == EnvTest:
			problems = append(problems, "SCHULKERN_FEEDBACK_TOKEN is required on the test instance")
		case cfg.FeedbackToken != "" && len(cfg.FeedbackToken) < minFeedbackToken:
			problems = append(problems, fmt.Sprintf("SCHULKERN_FEEDBACK_TOKEN must have at least %d characters", minFeedbackToken))
		}
	}

	// Production refuses to start without its keys (UJ-12.E1): staff could not set up their second
	// factor, and later the health tier could not be written.
	if spec := getenv("SCHULKERN_FIELD_KEYS"); spec == "" && cfg.Env == EnvProduction {
		problems = append(problems, "SCHULKERN_FIELD_KEYS is required in production (generate it once, keep it in the secret store and an offline copy)")
	} else if spec != "" {
		keys, err := crypto.ParseKeys(spec)
		if err != nil {
			problems = append(problems, "SCHULKERN_FIELD_KEYS: "+strings.TrimPrefix(err.Error(), "crypto: "))
		} else {
			cfg.FieldKeys = keys
		}
	}

	switch getenv("SCHULKERN_DEMO") {
	case "", "0":
	case "1":
		if cfg.Env == EnvProduction {
			problems = append(problems, "SCHULKERN_DEMO is refused in production: a school's installation has no demo mode")
		} else {
			cfg.Demo = true
		}
	default:
		problems = append(problems, "SCHULKERN_DEMO must be 1 or empty")
	}
	switch getenv("SCHULKERN_COMMUNE_MAIL") {
	case "", "0":
	case "1":
		if cfg.Demo {
			problems = append(problems, "SCHULKERN_COMMUNE_MAIL is refused with SCHULKERN_DEMO: a demo sends no commune anything")
		} else {
			cfg.CommuneMail = true
		}
	default:
		problems = append(problems, "SCHULKERN_COMMUNE_MAIL must be 1 or empty")
	}
	if raw := getenv("SCHULKERN_DEMO_VIDEOS_URL"); raw != "" {
		if u, err := url.Parse(raw); err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			problems = append(problems, "SCHULKERN_DEMO_VIDEOS_URL must be an absolute https URL")
		} else if cfg.Demo {
			cfg.DemoVideosURL = u.String()
		}
	}
	if domain, err := notify.ParseMailDomain(getenv("SCHULKERN_DEMO_MAIL_DOMAIN")); err != nil {
		problems = append(problems, "SCHULKERN_DEMO_MAIL_DOMAIN must be a mail domain such as schulkern.ch")
	} else if cfg.Demo {
		cfg.DemoMailDomain = domain
	}
	if cfg.Env != EnvProduction {
		cfg.GalleryDir = getenv("SCHULKERN_GALLERY_DIR")
	}

	if raw := strings.TrimSpace(getenv("SCHULKERN_FEATURES")); raw != "" {
		for name := range strings.SplitSeq(raw, ",") {
			if name = strings.TrimSpace(name); name == "" {
				problems = append(problems, "SCHULKERN_FEATURES must be a comma list of feature names without empty entries")
				cfg.Features = nil
				break
			}
			cfg.Features = append(cfg.Features, name)
		}
	}

	// The OAuth clients (slice 1C.4): ID and secret together, Microsoft also its tenant.
	if id, secret := getenv("GOOGLE_OAUTH_CLIENT_ID"), getenv("GOOGLE_OAUTH_CLIENT_SECRET"); id != "" || secret != "" {
		if id == "" || secret == "" {
			problems = append(problems, "GOOGLE_OAUTH_CLIENT_ID and GOOGLE_OAUTH_CLIENT_SECRET must be set together")
		} else {
			cfg.Google = &OAuthClient{ID: id, Secret: secret}
		}
	}
	if id, secret, tenant := getenv("MICROSOFT_OAUTH_CLIENT_ID"), getenv("MICROSOFT_OAUTH_CLIENT_SECRET"), getenv("MICROSOFT_OAUTH_TENANT_ID"); id != "" || secret != "" || tenant != "" {
		switch {
		case id == "" || secret == "" || tenant == "":
			problems = append(problems, "MICROSOFT_OAUTH_CLIENT_ID, MICROSOFT_OAUTH_CLIENT_SECRET and MICROSOFT_OAUTH_TENANT_ID must be set together")
		case !oidc.ValidTenant(tenant):
			problems = append(problems, "MICROSOFT_OAUTH_TENANT_ID must be the school's tenant ID (not common, organizations or consumers)")
		default:
			cfg.Microsoft = &OAuthClient{ID: id, Secret: secret, Tenant: strings.ToLower(tenant)}
		}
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
