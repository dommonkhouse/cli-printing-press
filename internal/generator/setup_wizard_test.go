package generator

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mvanhorn/cli-printing-press/v4/internal/spec"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSetupWizardDataByAuthType(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		auth      spec.AuthConfig
		wantAuth  string
		wantGrant string
		wantEnv   string
	}{
		{
			name: "api-key",
			auth: spec.AuthConfig{
				Type:         spec.TierAuthTypeAPIKey,
				KeyURL:       "https://example.com/keys",
				Instructions: "Create a key.",
				EnvVarSpecs: []spec.AuthEnvVar{
					{Name: "WIZARD_API_KEY", Required: true, Sensitive: true},
				},
			},
			wantAuth: "api_key",
			wantEnv:  "WIZARD_API_KEY",
		},
		{
			name: "bearer-token",
			auth: spec.AuthConfig{
				Type:    spec.TierAuthTypeBearerToken,
				KeyURL:  "https://example.com/tokens",
				EnvVars: []string{"WIZARD_TOKEN"},
			},
			wantAuth: "bearer_token",
			wantEnv:  "WIZARD_TOKEN",
		},
		{
			name: "oauth2",
			auth: spec.AuthConfig{
				Type:             "oauth2",
				AuthorizationURL: "https://example.com/oauth/authorize",
				TokenURL:         "https://example.com/oauth/token",
				EnvVarSpecs: []spec.AuthEnvVar{
					{Name: "WIZARD_CLIENT_ID", Kind: spec.AuthEnvVarKindAuthFlowInput, Required: true},
					{Name: "WIZARD_CLIENT_SECRET", Kind: spec.AuthEnvVarKindAuthFlowInput, Required: true, Sensitive: true},
				},
			},
			wantAuth:  "oauth2",
			wantGrant: spec.OAuth2GrantAuthorizationCode,
			wantEnv:   "WIZARD_CLIENT_ID",
		},
		{
			name: "device-code",
			auth: spec.AuthConfig{
				Type:                   "oauth2",
				OAuth2Grant:            spec.OAuth2GrantDeviceCode,
				DeviceAuthorizationURL: "https://example.com/device",
				TokenURL:               "https://example.com/oauth/token",
				EnvVarSpecs: []spec.AuthEnvVar{
					{Name: "WIZARD_DEVICE_CLIENT_ID", Kind: spec.AuthEnvVarKindAuthFlowInput, Required: true},
				},
			},
			wantAuth:  "oauth2",
			wantGrant: spec.OAuth2GrantDeviceCode,
			wantEnv:   "WIZARD_DEVICE_CLIENT_ID",
		},
		{
			name: "oauth2-refresh",
			auth: spec.AuthConfig{
				Type: spec.AuthTypeOAuth2Refresh,
				EnvVarSpecs: []spec.AuthEnvVar{
					{Name: "WIZARD_REFRESH_TOKEN", Kind: spec.AuthEnvVarKindAuthFlowInput, Required: true, Sensitive: true},
				},
			},
			wantAuth: "oauth2_refresh",
			wantEnv:  "WIZARD_REFRESH_TOKEN",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			apiSpec := minimalSpec("wizard-" + tt.name)
			apiSpec.Auth = tt.auth
			gen := New(apiSpec, filepath.Join(t.TempDir(), apiSpec.Name+"-pp-cli"))

			got, ok := gen.setupWizardData()
			require.True(t, ok)
			require.NotNil(t, got)
			assert.Equal(t, tt.wantAuth, got.AuthType)
			if tt.wantGrant != "" {
				assert.Equal(t, tt.wantGrant, got.OAuthGrant)
			}
			assert.Equal(t, filepath.Join("scripts", "setup-"+apiSpec.Name+".sh"), got.Path)
			if tt.wantEnv != "" {
				require.NotEmpty(t, got.EnvVars)
				assert.Equal(t, tt.wantEnv, got.EnvVars[0].Name)
			}
		})
	}
}

func TestSetupWizardSkipsNoAuthAndUnsafeEnvVars(t *testing.T) {
	t.Parallel()

	noAuth := minimalSpec("wizard-noauth")
	noAuth.Auth = spec.AuthConfig{Type: "none"}
	gen := New(noAuth, filepath.Join(t.TempDir(), "wizard-noauth-pp-cli"))
	_, ok := gen.setupWizardData()
	assert.False(t, ok)

	unsafe := minimalSpec("wizard-unsafe")
	unsafe.Auth = spec.AuthConfig{
		Type:    "oauth2",
		KeyURL:  "https://example.com/setup",
		EnvVars: []string{"SAFE_ENV", "bad-env", "9BAD"},
	}
	gen = New(unsafe, filepath.Join(t.TempDir(), "wizard-unsafe-pp-cli"))
	data, ok := gen.setupWizardData()
	require.True(t, ok)
	require.Len(t, data.EnvVars, 1)
	assert.Equal(t, "SAFE_ENV", data.EnvVars[0].Name)
}

func TestSetupWizardRenderAndBashSyntax(t *testing.T) {
	t.Parallel()

	apiSpec := minimalSpec("wizardrender")
	apiSpec.Auth = spec.AuthConfig{
		Type:         spec.TierAuthTypeAPIKey,
		KeyURL:       "https://example.com/dashboard/api-keys",
		Instructions: "Create a token named Printing Press.",
		EnvVars:      []string{"WIZARDRENDER_API_KEY"},
	}
	outputDir := filepath.Join(t.TempDir(), "wizardrender-pp-cli")
	gen := New(apiSpec, outputDir)
	gen.EmitSetupWizard = true
	require.NoError(t, gen.Generate())

	scriptPath := filepath.Join(outputDir, "scripts", "setup-wizardrender.sh")
	info, err := os.Stat(scriptPath)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o755), info.Mode().Perm())

	script, err := os.ReadFile(scriptPath)
	require.NoError(t, err)
	content := string(script)
	assert.Contains(t, content, "https://example.com/dashboard/api-keys")
	assert.Contains(t, content, "Create a token named Printing Press.")
	assert.Contains(t, content, "auth set-token")
	assert.Contains(t, content, "gh secret set")
	assert.Contains(t, content, "write_env")
	assert.NotContains(t, content, "actual-secret-value")

	cmd := exec.Command("bash", "-n", scriptPath)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

func TestSetupWizardShellQuotesSpecDerivedStrings(t *testing.T) {
	t.Parallel()

	hostileURL := "https://example.com/setup?next=$(touch /tmp/owned)'$TOKEN"
	hostileInstruction := "Copy `whoami` and $(uname) with $HOME\nthen paste it."
	apiSpec := minimalSpec("wizardhostile")
	apiSpec.Auth = spec.AuthConfig{
		Type:             "oauth2",
		AuthorizationURL: hostileURL,
		Instructions:     hostileInstruction,
		Scopes:           []string{"read:all", "$(printf bad)"},
		DefaultClientID:  "client'$(bad)",
		EnvVarSpecs: []spec.AuthEnvVar{
			{Name: "WIZARD_CLIENT_ID", Kind: spec.AuthEnvVarKindAuthFlowInput, Required: true},
		},
	}
	outputDir := filepath.Join(t.TempDir(), "wizardhostile-pp-cli")
	gen := New(apiSpec, outputDir)
	gen.EmitSetupWizard = true
	require.NoError(t, gen.Generate())

	scriptPath := filepath.Join(outputDir, "scripts", "setup-wizardhostile.sh")
	script, err := os.ReadFile(scriptPath)
	require.NoError(t, err)
	content := string(script)

	assert.Contains(t, content, "PROVIDER_URL="+bashSingleQuotedLiteral(hostileURL))
	assert.Contains(t, content, "say "+bashSingleQuotedLiteral("Copy `whoami` and $(uname) with $HOME"))
	assert.Contains(t, content, bashSingleQuotedLiteral("$(printf bad)"))
	assert.Contains(t, content, "DEFAULT_CLIENT_ID="+bashSingleQuotedLiteral("client'$(bad)"))
	assert.False(t, strings.Contains(content, "PROVIDER_URL=\""),
		"provider URL must not be emitted as an interpolating double-quoted shell literal")

	cmd := exec.Command("bash", "-n", scriptPath)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}
