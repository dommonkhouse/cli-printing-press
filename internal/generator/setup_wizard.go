package generator

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mvanhorn/cli-printing-press/v4/internal/naming"
	"github.com/mvanhorn/cli-printing-press/v4/internal/spec"
)

var setupWizardEnvVarNameRE = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)

type setupWizardData struct {
	CLIName               string
	APIName               string
	Path                  string
	ProviderURL           string
	Instructions          []string
	AuthType              string
	OAuthGrant            string
	Scopes                []string
	DefaultClientID       string
	EnvVars               []setupWizardEnvVar
	HasLocalTokenStorage  bool
	HasGitHubSecretTarget bool
}

type setupWizardEnvVar struct {
	Name        string
	Description string
	Sensitive   bool
	Required    bool
	Placeholder string
}

func (g *Generator) setupWizardData() (*setupWizardData, bool) {
	return g.setupWizardDataWithWarnings(false)
}

func (g *Generator) setupWizardDataForRender() (*setupWizardData, bool) {
	return g.setupWizardDataWithWarnings(true)
}

func (g *Generator) setupWizardDataWithWarnings(warn bool) (*setupWizardData, bool) {
	if g == nil || g.Spec == nil {
		return nil, false
	}
	auth := g.Spec.Auth
	switch auth.Type {
	case "", spec.TierAuthTypeNone, "cookie", "composed", "session_handshake":
		return nil, false
	}

	data := &setupWizardData{
		CLIName:    naming.CLI(g.Spec.Name),
		APIName:    g.Spec.Name,
		Path:       setupWizardScriptPath(g.Spec.Name),
		AuthType:   auth.Type,
		OAuthGrant: auth.EffectiveOAuth2Grant(),
	}
	data.ProviderURL = setupWizardProviderURL(g.Spec, auth)
	data.Instructions = setupWizardInstructions(auth)
	data.Scopes = compactNonEmpty(auth.Scopes)
	data.DefaultClientID = strings.TrimSpace(auth.DefaultClientID)
	data.EnvVars = setupWizardEnvVars(auth, warn)
	data.HasLocalTokenStorage = auth.Type == spec.TierAuthTypeAPIKey || auth.Type == spec.TierAuthTypeBearerToken
	data.HasGitHubSecretTarget = len(data.EnvVars) > 0 || data.HasLocalTokenStorage

	return data, data.ProviderURL != "" || len(data.Instructions) > 0 || len(data.EnvVars) > 0 || data.HasLocalTokenStorage
}

func setupWizardScriptPath(apiName string) string {
	return filepath.Join("scripts", "setup-"+strings.TrimSpace(apiName)+".sh")
}

func setupWizardProviderURL(apiSpec *spec.APISpec, auth spec.AuthConfig) string {
	for _, candidate := range []string{
		auth.KeyURL,
		auth.AuthorizationURL,
		auth.DeviceAuthorizationURL,
		auth.TokenURL,
		auth.LoginURL,
		apiSpec.WebsiteURL,
	} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func setupWizardInstructions(auth spec.AuthConfig) []string {
	var out []string
	if instruction := strings.TrimSpace(auth.Instructions); instruction != "" {
		for _, line := range strings.Split(normalizeWizardText(instruction), "\n") {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				out = append(out, trimmed)
			}
		}
	}
	switch {
	case auth.Type == spec.TierAuthTypeAPIKey:
		out = append(out, "Create or copy an API key from the provider dashboard.")
	case auth.Type == spec.TierAuthTypeBearerToken:
		out = append(out, "Create or copy a bearer token from the provider dashboard.")
	case auth.EffectiveOAuth2Grant() == spec.OAuth2GrantDeviceCode:
		out = append(out, "Register or identify an OAuth device-code client if the provider requires a client ID.")
	case auth.Type == "oauth2":
		out = append(out, "Register an OAuth application if the provider requires client credentials.")
	case auth.Type == spec.AuthTypeOAuth2Refresh:
		out = append(out, "Collect the OAuth client credentials and refresh token required by this CLI.")
	}
	return dedupeStrings(out)
}

func setupWizardEnvVars(auth spec.AuthConfig, warn bool) []setupWizardEnvVar {
	var vars []setupWizardEnvVar
	add := func(env spec.AuthEnvVar) {
		name := strings.TrimSpace(env.Name)
		if name == "" {
			return
		}
		if !setupWizardEnvVarNameRE.MatchString(name) {
			if warn {
				fmt.Fprintf(os.Stderr, "warning: skipping unsafe setup wizard env var %q\n", name)
			}
			return
		}
		vars = append(vars, setupWizardEnvVar{
			Name:        name,
			Description: normalizeWizardText(env.Description),
			Sensitive:   env.Sensitive,
			Required:    env.Required,
			Placeholder: authEnvPlaceholder(env),
		})
	}
	if len(auth.EnvVarSpecs) > 0 {
		for _, env := range auth.EnvVarSpecs {
			if env.EffectiveKind() == spec.AuthEnvVarKindHarvested {
				continue
			}
			add(env)
		}
	} else {
		for _, name := range auth.EnvVars {
			add(spec.AuthEnvVar{
				Name:      name,
				Required:  true,
				Sensitive: true,
				Kind:      spec.AuthEnvVarKindPerCall,
			})
		}
	}
	return vars
}

func bashSingleQuotedLiteral(s string) string {
	if s == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func normalizeWizardText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.TrimSpace(s)
}

func compactNonEmpty(in []string) []string {
	var out []string
	for _, item := range in {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, item := range in {
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}
