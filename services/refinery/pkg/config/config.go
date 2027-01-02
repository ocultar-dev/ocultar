package config

import (
	"embed"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed data/*
var embeddedData embed.FS

type RegexRule struct {
	Type     string         `yaml:"type" json:"type"`
	Pattern  string         `yaml:"pattern" json:"pattern"`
	Compiled *regexp.Regexp `yaml:"-" json:"-"`
}

// PolicyWhen defines the matching criteria for a governance policy rule.
type PolicyWhen struct {
	Entity        []string `yaml:"entity" json:"entity"`
	MinConfidence float64  `yaml:"min_confidence" json:"min_confidence"`
}

// Policy is a single governance rule. Policies are evaluated in order;
// the first matching "block" rule terminates request processing with HTTP 403.
type Policy struct {
	Name   string     `yaml:"name" json:"name"`
	When   PolicyWhen `yaml:"when" json:"when"`
	Action string     `yaml:"action" json:"action"` // "block" | "redact"
}

type DictRule struct {
	Type  string   `yaml:"type" json:"type"`
	Terms []string `yaml:"terms" json:"terms"`
}

type Settings struct {
	Regexes            []RegexRule `yaml:"regexes"`
	Dictionaries       []DictRule  `yaml:"dictionaries"`
	SLMConfidence float64     `yaml:"slm_confidence"`

	// Phase 4: Distributed Enterprise Vaulting
	// VaultBackend selects the storage backend: "duckdb" (default) or "postgres".
	VaultBackend string `yaml:"vault_backend"`
	// PostgresDSN is the PostgreSQL connection string used when VaultBackend is "postgres".
	// Example: "host=db.corp.internal port=5432 user=ocultar password=s3cr3t dbname=ocultar_vault sslmode=require"
	PostgresDSN string `yaml:"postgres_dsn"`

	// Phase 5: SR-SLMs (Domain Snapshots)
	// DomainSnapshot selects the active AI model domain for this deployment.
	// Must match a key in Tier2DomainSidecars, or "standard" for the default scanner.
	DomainSnapshot string `yaml:"domain_snapshot" json:"domain_snapshot"`

	// Tier2DomainSidecars maps domain names to dedicated sidecar base URLs.
	// Each URL must expose GET /health and POST /scan (same contract as the default sidecar).
	// Example: {"fr-finance": "http://localhost:8087"}
	Tier2DomainSidecars map[string]string `yaml:"tier2_domain_sidecars" json:"tier2_domain_sidecars"`

	// Governance: Regulatory Policy
	RegulatoryPolicy map[string]interface{} `yaml:"-" json:"regulatory_policy"`

	// AliasMapping (Task 1) - Maps internal IDs to Google InfoTypes
	AliasMapping map[string]string `yaml:"-" json:"alias_mapping"`

	// CRM Sync Settings
	CRMEndpoint  string `yaml:"crm_endpoint"`
	CRMApiKey    string `yaml:"crm_api_key"`
	SyncInterval string `yaml:"sync_interval"` // e.g. "5m"

	// Governance: Policy-as-code rules evaluated after PII detection.
	// Policies are checked in order; first matching "block" returns HTTP 403.
	Policies []Policy `yaml:"policies" json:"policies"`

	// Debug/Demo Mode: Include internal metadata in responses (e.g., ai_saw)
	ShowDebugMetadata bool `yaml:"show_debug_metadata" json:"show_debug_metadata"`

	// --- Hardening & Performance (Target: 100/100 Readiness) ---

	// MaxConcurrency is the shared semaphore limit for the proxy and batch scans.
	MaxConcurrency int `yaml:"max_concurrency" json:"max_concurrency"`
	// QueueSize is the size of the wait queue before failing with 429 Too Many Requests.
	QueueSize int `yaml:"queue_size" json:"queue_size"`
	// RehydrateFallbackEnabled allows the proxy to return tokenized data if vault re-hydration fails.
	RehydrateFallbackEnabled bool `yaml:"rehydrate_fallback_enabled" json:"rehydrate_fallback_enabled"`
	// InferenceTimeout is the maximum time allowed for AI Deep Scan before failing closed.
	InferenceTimeout string `yaml:"inference_timeout" json:"inference_timeout"`
	// MaxPayloadSize is the maximum HTTP body size allowed (in bytes).
	MaxPayloadSize int64 `yaml:"max_payload_size" json:"max_payload_size"`
	// PrometheusEnabled enables the /metrics endpoint and internal instrumentation.
	PrometheusEnabled bool `yaml:"prometheus_enabled" json:"prometheus_enabled"`
	// JWTSecret is the HS256 secret used to validate Bearer tokens in Sombra.
	JWTSecret string `yaml:"jwt_secret" json:"jwt_secret"`

	// --- Sombra Gateway ---

	// SLMSidecarURL is the Tier 2 AI NER sidecar endpoint, shared by the proxy
	// and Sombra. Defaults to the SLM_SIDECAR_URL env var, falling back to the
	// local sidecar's default port if neither is set.
	SLMSidecarURL string `yaml:"slm_sidecar_url" json:"slm_sidecar_url"`
	// SombraAllowedDomains is the fail-closed allowlist of upstream LLM-provider
	// domains Sombra's router may egress to. Adding a new model provider only
	// requires adding its domain here, not a rebuild.
	SombraAllowedDomains []string `yaml:"sombra_allowed_domains" json:"sombra_allowed_domains"`

	// --- Data Retention (GDPR Art. 5(1)(e) storage limitation) ---

	// RetentionEnabled turns on automatic TTL purge of vault PII rows and
	// audit-log rotation. Does NOT apply to the Entity Registry
	// (canonical_entities/entity_variants), which is long-lived by design.
	RetentionEnabled bool `yaml:"retention_enabled" json:"retention_enabled"`
	// VaultRetentionDays is how long a vault token (pii_hash -> encrypted PII)
	// is kept before the retention loop purges it.
	VaultRetentionDays int `yaml:"vault_retention_days" json:"vault_retention_days"`
	// RetentionSweepMinutes is how often the background purge loop runs.
	RetentionSweepMinutes int `yaml:"retention_sweep_minutes" json:"retention_sweep_minutes"`
	// AuditLogMaxSizeMB is the size threshold at which an audit log file
	// rotates to a timestamped archive.
	AuditLogMaxSizeMB int `yaml:"audit_log_max_size_mb" json:"audit_log_max_size_mb"`
	// AuditLogArchiveRetentionDays is how long rotated audit log archives
	// are kept on disk before being deleted.
	AuditLogArchiveRetentionDays int `yaml:"audit_log_archive_retention_days" json:"audit_log_archive_retention_days"`
}

var Global Settings

// defaultSLMSidecarURL mirrors the env-var-then-fallback pattern proxy and
// sombra used to duplicate inline before reading it from config.yaml.
func defaultSLMSidecarURL() string {
	if u := os.Getenv("SLM_SIDECAR_URL"); u != "" {
		return u
	}
	return "http://localhost:8085"
}

func initDefaultConfig() {
	Global = Settings{
		Regexes: []RegexRule{
			{Type: "EMAIL", Pattern: `(?i)[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,}`},
			{Type: "URL", Pattern: `(?i)https?://[^\s"<>\{\}\[\]\\]+|\bwww\.[a-zA-Z0-9\-]+\.[a-zA-Z]{2,}[^\s"<>\{\}\[\]\\]*`},
			{Type: "SSN", Pattern: `\b\d{3}-\d{2}-\d{4}\b`},
			{Type: "CREDENTIAL", Pattern: `(?i)\bpassword\s*[:=]\s*[^\s,]+`},
			{Type: "SECRET", Pattern: `(?i)\b(?:secret|key|token)\s*[:=]\s*[^\s,]+`},
			{Type: "CREDIT_CARD", Pattern: `\b(?:4[0-9]{12}(?:[0-9]{3})?|5[1-5][0-9]{14}|6(?:011|5[0-9][0-9])[0-9]{12}|3[47][0-9]{13}|3(?:0[0-5]|[68][0-9])[0-9]{11}|(?:2131|1800|35\d{3})\d{11})\b`},
			{Type: "PATIENT_ID", Pattern: `\b[A-Z]{2,3}[0-9]{6,10}\b`},
			{Type: "MEDICAL_RECORD", Pattern: `\bMRN[- ]?[0-9]{7,10}\b`},
		},
		Dictionaries: []DictRule{
			{Type: "PERSON_VIP", Terms: []string{"Héctor Eduardo Trejos", "Héctor Eduardo", "Eduardo Trejos", "Héctor", "Hector", "Eduardo", "Trejos", "Fanny", "Project Phoenix", "Ouroboros Protocol"}},
		},
		SLMConfidence: 0.6,
		DomainSnapshot:     "standard",
		CRMEndpoint:        os.Getenv("CRM_ENDPOINT"),
		CRMApiKey:          os.Getenv("CRM_API_KEY"),
		SyncInterval:       "5m",
		ShowDebugMetadata:  os.Getenv("OCULTAR_DEBUG") == "true",

		// Hardening Defaults
		MaxConcurrency:           10,
		QueueSize:                5,
		RehydrateFallbackEnabled: false, // Default to strict fail-closed (500)
		InferenceTimeout:         "5s",
		MaxPayloadSize:           5 * 1024 * 1024, // 5MB
		PrometheusEnabled:        true,
		JWTSecret:                os.Getenv("OCU_JWT_SECRET"),
		SLMSidecarURL:            defaultSLMSidecarURL(),
		SombraAllowedDomains: []string{
			"generativelanguage.googleapis.com",
			"api.openai.com",
			"api.mistral.ai",
			"api.anthropic.com",
			"127.0.0.1",
		},

		// Data Retention Defaults — enabled out of the box so the GDPR
		// storage-limitation gap is closed by default, not just configurable.
		RetentionEnabled:             true,
		VaultRetentionDays:           90,
		RetentionSweepMinutes:        60,
		AuditLogMaxSizeMB:            50,
		AuditLogArchiveRetentionDays: 365,
	}
	loadProtectedEntities()
	LoadRegulatoryPolicy()
	LoadAliasMapping()
	LoadLocalNames()
	CompileRegexes()

	termSources = map[string]termSource{}
	setTermSource(Global.Dictionaries, sourceInherited)
}

// LoadLocalNames checks for a configs/names.json file and loads it into the PERSON dictionary.
func LoadLocalNames() {
	data, err := os.ReadFile("configs/names.json")
	if err != nil {
		// Try relative path from service root
		data, err = os.ReadFile("services/refinery/configs/names.json")
	}

	if err != nil {
		// Not a fatal error, just means no local dictionary is provided
		return
	}

	var names []string
	if err := json.Unmarshal(data, &names); err != nil {
		slog.Error("failed to parse names.json", "error", err)
		return
	}

	if len(names) > 0 {
		Global.Dictionaries = append(Global.Dictionaries, DictRule{
			Type:  "PERSON",
			Terms: names,
		})
	}
}

// LoadAliasMapping reads the Ocultar -> Google InfoType registry from configs/mapping.json
func LoadAliasMapping() {
	data, err := os.ReadFile("configs/mapping.json")
	if err != nil {
		// Try relative path from service root if not found at absolute root
		data, err = os.ReadFile("services/refinery/configs/mapping.json")
	}

	if err != nil {
		slog.Warn("failed to read mapping.json, CanonicalType will be empty", "error", err)
		return
	}

	var mapping map[string]string
	if err := json.Unmarshal(data, &mapping); err != nil {
		slog.Error("failed to parse mapping.json", "error", err)
		return
	}

	Global.AliasMapping = mapping
	slog.Info("alias mapping loaded", "entities_mapped", len(mapping))
}

// LoadRegulatoryPolicy reads the centralized governance mapping from embedded security data.
func LoadRegulatoryPolicy() {
	data, err := embeddedData.ReadFile("data/regulatory_policy.json")
	if err != nil {
		slog.Warn("failed to read embedded regulatory_policy.json, using hardcoded fallbacks", "error", err)
		return
	}

	var policy map[string]interface{}
	if err := json.Unmarshal(data, &policy); err != nil {
		slog.Error("failed to parse embedded regulatory_policy.json", "error", err)
		return
	}

	Global.RegulatoryPolicy = policy
	slog.Info("embedded regulatory policy loaded", "version", policy["version"])
}

// loadProtectedEntities attempts to read local dictionary terms from embedded data.
// If found, they are injected dynamically into the Global configuration.
func loadProtectedEntities() {
	data, err := embeddedData.ReadFile("data/protected_entities.json")
	if err != nil {
		slog.Error("[VULN-004] failed reading embedded protected_entities.json, refinery refusing to boot (fail-closed)", "error", err)
		os.Exit(1)
	}

	var entities []string
	if err := json.Unmarshal(data, &entities); err != nil {
		slog.Error("[VULN-004] failed parsing embedded protected_entities.json, refinery refusing to boot (fail-closed)", "error", err)
		os.Exit(1)
	}

	if len(entities) > 0 {
		Global.Dictionaries = append(Global.Dictionaries, DictRule{
			Type:  "PROTECTED_ENTITY",
			Terms: entities,
		})
	} else {
		slog.Error("[VULN-004] embedded protected_entities.json parsed successfully but contains zero entries; this would boot the refinery with no Dictionary Shield, refusing to start (fail-closed)")
		os.Exit(1)
	}
}

func CompileRegexes() {
	for i := range Global.Regexes {
		Global.Regexes[i].Compiled = regexp.MustCompile(Global.Regexes[i].Pattern)
	}
}

// termSource records where a dictionary term came from, so that Save can keep
// config.yaml free of terms that belong to another source. Terms added at
// runtime (API, CRM sync) have no entry.
type termSource int

const (
	sourceRuntime    termSource = iota
	sourceInherited             // built-in, embedded or names.json
	sourceConfigYAML            // listed in config.yaml, possibly elsewhere too
)

var termSources = map[string]termSource{}

func setTermSource(rules []DictRule, source termSource) {
	for _, rule := range rules {
		for _, term := range rule.Terms {
			termSources[dictKey(rule.Type, term)] = source
		}
	}
}

// belongsInConfigYAML reports whether Save should write a term to config.yaml.
// Runtime PROTECTED_ENTITY terms (mostly CRM sync) go to protected_entities.json.
func belongsInConfigYAML(dictType, term string) bool {
	switch termSources[dictKey(dictType, term)] {
	case sourceConfigYAML:
		return true
	case sourceInherited:
		return false
	default:
		return dictType != "PROTECTED_ENTITY"
	}
}

// dictKey identifies a term within a dictionary type. Tier 0 matches terms
// case-insensitively, so terms that differ only by case are the same term.
func dictKey(dictType, term string) string {
	return dictType + "\x00" + strings.ToLower(strings.TrimSpace(term))
}

// mergeDictionaries returns first followed by second, with one rule per type
// and each term once per type. Terms of first come first, so they win in Tier 0.
func mergeDictionaries(first, second []DictRule) []DictRule {
	var merged []DictRule
	ruleIndex := map[string]int{}
	seen := map[string]bool{}
	for _, rules := range [][]DictRule{first, second} {
		for _, rule := range rules {
			for _, term := range rule.Terms {
				key := dictKey(rule.Type, term)
				if seen[key] {
					continue
				}
				seen[key] = true
				i, ok := ruleIndex[rule.Type]
				if !ok {
					i = len(merged)
					ruleIndex[rule.Type] = i
					merged = append(merged, DictRule{Type: rule.Type})
				}
				merged[i].Terms = append(merged[i].Terms, term)
			}
		}
	}
	return merged
}

// logActiveDictionaries reports how many terms of each type are active. It logs
// counts only: the terms themselves are personal data.
func logActiveDictionaries() {
	counts := make(map[string]int, len(Global.Dictionaries))
	total := 0
	for _, d := range Global.Dictionaries {
		counts[d.Type] += len(d.Terms)
		total += len(d.Terms)
	}
	slog.Info("dictionaries active", "total_terms", total, "terms_by_type", counts)
}

// Load applies base detection rules and then overrides with local config.yaml if
// present. Dictionaries are the exception: config.yaml adds to the built-in,
// embedded and names.json terms and can never remove them. Replacing them would
// silently undo the [VULN-004] fail-closed check in loadProtectedEntities.
func Load() {
	initDefaultConfig()

	// Decode config.yaml into an empty list, so that whatever the file holds
	// (including an empty key or a type error) the inherited terms survive.
	inherited := Global.Dictionaries
	Global.Dictionaries = nil
	data, err := os.ReadFile("configs/config.yaml")
	if err == nil {
		if err := yaml.Unmarshal(data, &Global); err != nil {
			slog.Error("failed to parse configs/config.yaml", "error", err)
		} else {
			slog.Info("configuration loaded from configs/config.yaml")
			CompileRegexes()
		}
	} else if !os.IsNotExist(err) {
		slog.Warn("failed to read configs/config.yaml", "error", err)
	}

	setTermSource(Global.Dictionaries, sourceConfigYAML)
	Global.Dictionaries = mergeDictionaries(Global.Dictionaries, inherited)
	logActiveDictionaries()
}

// InitDefaults explicitly initializes the default rules primarily for testing purposes.
func InitDefaults() {
	initDefaultConfig()
}

func ValidateRegex(pattern string) error {
	_, err := regexp.Compile(pattern)
	return err
}

func AddRegexRule(rule RegexRule) error {
	comp, err := regexp.Compile(rule.Pattern)
	if err != nil {
		return err
	}
	rule.Compiled = comp
	Global.Regexes = append(Global.Regexes, rule)
	return nil
}

func RemoveRegexRule(ruleType string) {
	var n []RegexRule
	for _, r := range Global.Regexes {
		if r.Type != ruleType {
			n = append(n, r)
		}
	}
	Global.Regexes = n
}

func AddDictionaryTerm(dictType, term string) {
	for i, d := range Global.Dictionaries {
		if d.Type == dictType {
			for _, existing := range d.Terms {
				if existing == term {
					return
				}
			}
			Global.Dictionaries[i].Terms = append(Global.Dictionaries[i].Terms, term)
			return
		}
	}
	Global.Dictionaries = append(Global.Dictionaries, DictRule{
		Type:  dictType,
		Terms: []string{term},
	})
}

func UpdateSystemLimits(concurrency int, queue int) {
	if concurrency > 0 {
		Global.MaxConcurrency = concurrency
	}
	if queue > 0 {
		Global.QueueSize = queue
	}
}

func Save() error {
	backupData, err := os.ReadFile("configs/config.yaml")
	if err == nil {
		_ = os.WriteFile("configs/config.yaml.bak", backupData, 0600) //nolint:errcheck,gosec // G703: hardcoded path literal — not a taint issue; best-effort backup
	}

	var protected []string
	var saveDicts []DictRule

	for _, d := range Global.Dictionaries {
		if d.Type == "PROTECTED_ENTITY" {
			protected = append(protected, d.Terms...)
		}
		own := DictRule{Type: d.Type}
		for _, term := range d.Terms {
			if belongsInConfigYAML(d.Type, term) {
				own.Terms = append(own.Terms, term)
			}
		}
		if len(own.Terms) > 0 {
			saveDicts = append(saveDicts, own)
		}
	}

	if len(protected) > 0 {
		b, _ := json.MarshalIndent(protected, "", "  ")
		if err := os.WriteFile("configs/protected_entities.json", b, 0600); err != nil {
			return fmt.Errorf("save protected entities: %w", err)
		}
	}

	saveObj := Global
	saveObj.Dictionaries = saveDicts

	b, err := yaml.Marshal(saveObj) //nolint:gosec // G117: serialising config struct to its own config file is intentional
	if err != nil {
		return err
	}
	return os.WriteFile("configs/config.yaml", b, 0600)
}
