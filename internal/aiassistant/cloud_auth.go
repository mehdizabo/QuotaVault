package aiassistant

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// The cloud providers this package knows how to probe and sign in to.
const (
	cloudProviderBedrock = "bedrock"
	cloudProviderVertex  = "vertex"

	cloudLabelBedrock = "AWS Bedrock"
	cloudLabelVertex  = "Google Vertex AI"

	cloudAuthNone        = "none"
	cloudAuthBearerToken = "bearer-token"
	cloudAuthAWSCLI      = "aws-cli"
	cloudAuthAPIKey      = "api-key"
	cloudAuthGcloudADC   = "gcloud-adc"

	cloudLoginAWSSSO     = "aws-sso"
	cloudLoginAWSLogin   = "aws-login"
	cloudLoginGcloudADC  = "gcloud-adc"
	cloudLoginCLIMissing = "cli-missing"

	bedrockInstallURL = "https://docs.aws.amazon.com/cli/latest/userguide/getting-started-install.html"
	vertexInstallURL  = "https://cloud.google.com/sdk/docs/install"

	bedrockLoginCmd      = "aws sso login"
	bedrockLoginCmdNoSSO = "aws login"
	vertexLoginCmd       = "gcloud auth application-default login"
)

// cloudProbeTimeout caps one provider probe: an unauthenticated or
// interactive CLI must never hang the caller.
const cloudProbeTimeout = 2500 * time.Millisecond

// The probes and login launchers go through these package-level functions so
// unit tests never run a real aws/gcloud CLI or open a browser.
var (
	cloudLookPath      = exec.LookPath
	cloudRunCmd        = defaultCloudRunCmd
	cloudStartDetached = defaultCloudStartDetached
	cloudHomeDir       = os.UserHomeDir
	cloudGetenv        = os.Getenv
)

// CloudConnectionStatus is one cloud provider's connection snapshot. It never
// carries credentials: Account is an AWS account id or a GCP project id, and
// Detail is a short human summary built only from safe values.
type CloudConnectionStatus struct {
	Provider      string `json:"provider"`
	Label         string `json:"label"`
	CLIFound      bool   `json:"cliFound"`
	Connected     bool   `json:"connected"`
	AuthMethod    string `json:"authMethod"`
	Account       string `json:"account,omitempty"`
	Region        string `json:"region,omitempty"`
	SSOConfigured bool   `json:"ssoConfigured,omitempty"`
	Detail        string `json:"detail,omitempty"`
	InstallURL    string `json:"installUrl"`
	LoginCmd      string `json:"loginCmd"`
}

// CloudLoginResult reports whether a browser sign-in was launched. Message is
// always a fixed, safe sentence, never CLI output.
type CloudLoginResult struct {
	Provider   string `json:"provider"`
	Started    bool   `json:"started"`
	Method     string `json:"method"`
	Message    string `json:"message"`
	Command    string `json:"command"`
	InstallURL string `json:"installUrl,omitempty"`
}

// ProbeCloudConnections checks AWS Bedrock and Google Vertex AI concurrently,
// each capped at cloudProbeTimeout, and always returns [bedrock, vertex].
func (c *Client) ProbeCloudConnections(ctx context.Context, cloud CloudConfig) []CloudConnectionStatus {
	if ctx == nil {
		ctx = context.Background()
	}
	var bedrockStatus, vertexStatus CloudConnectionStatus
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		bedrockStatus = c.probeBedrock(ctx, cloud)
	}()
	go func() {
		defer wg.Done()
		vertexStatus = c.probeVertex(ctx, cloud)
	}()
	wg.Wait()
	return []CloudConnectionStatus{bedrockStatus, vertexStatus}
}

// probeBedrock reports how Bedrock is credentialed: bearer token first, then
// the aws CLI identity.
func (c *Client) probeBedrock(ctx context.Context, cloud CloudConfig) CloudConnectionStatus {
	ctx, cancel := context.WithTimeout(ctx, cloudProbeTimeout)
	defer cancel()

	region := c.bedrockRegion(cloud)
	sso := cloudSSOConfigured(c.authGetenv, c.authHomeDir)
	status := CloudConnectionStatus{
		Provider:      cloudProviderBedrock,
		Label:         cloudLabelBedrock,
		AuthMethod:    cloudAuthNone,
		Region:        region,
		SSOConfigured: sso,
		InstallURL:    bedrockInstallURL,
		LoginCmd:      bedrockLoginCmd,
	}
	if !sso {
		status.LoginCmd = bedrockLoginCmdNoSSO
	}

	if token := c.authEnvValue(bedrockTokenEnv); token != "" {
		status.Connected = true
		status.AuthMethod = cloudAuthBearerToken
		status.Detail = "Bearer token · " + region
		return status
	}

	bin, err := c.authLookPath("aws")
	if err != nil {
		status.Detail = "aws CLI not found"
		return status
	}
	status.CLIFound = true

	output, err := c.authRun(ctx, bin, "sts", "get-caller-identity", "--output", "json")
	if err != nil {
		status.Detail = "aws CLI is not signed in"
		return status
	}
	account := parseAWSAccountID(output)
	if account == "" {
		status.Detail = "aws CLI returned no account"
		return status
	}
	status.Connected = true
	status.AuthMethod = cloudAuthAWSCLI
	status.Account = account
	status.Detail = "AWS CLI · " + account + " · " + region
	return status
}

// probeVertex reports how Vertex AI is credentialed: API key first, then
// application-default credentials from the gcloud CLI.
func (c *Client) probeVertex(ctx context.Context, cloud CloudConfig) CloudConnectionStatus {
	ctx, cancel := context.WithTimeout(ctx, cloudProbeTimeout)
	defer cancel()

	location := c.vertexLocation(cloud)
	status := CloudConnectionStatus{
		Provider:   cloudProviderVertex,
		Label:      cloudLabelVertex,
		AuthMethod: cloudAuthNone,
		Region:     location,
		InstallURL: vertexInstallURL,
		LoginCmd:   vertexLoginCmd,
	}

	if key := c.authEnvValue("VERTEX_API_KEY", "GOOGLE_CLOUD_API_KEY"); key != "" {
		status.Connected = true
		status.AuthMethod = cloudAuthAPIKey
		status.Detail = "API key · " + location
		return status
	}

	bin, err := c.authLookPath("gcloud")
	if err != nil {
		status.Detail = "gcloud CLI not found"
		return status
	}
	status.CLIFound = true

	// The access token is only checked for presence; it is deliberately never
	// stored in the status, a detail string or an error.
	token, err := c.authRun(ctx, bin, "auth", "application-default", "print-access-token")
	if err != nil || strings.TrimSpace(token) == "" {
		status.Detail = "gcloud is not authenticated"
		return status
	}

	project := c.authVertexProject(cloud)
	if project == "" {
		if output, err := c.authRun(ctx, bin, "config", "get-value", "project"); err == nil {
			project = strings.TrimSpace(output)
			if strings.EqualFold(project, "(unset)") {
				project = ""
			}
		}
	}

	status.Connected = true
	status.AuthMethod = cloudAuthGcloudADC
	status.Account = project
	if project != "" {
		status.Detail = "gcloud ADC · " + project + " · " + location
	} else {
		status.Detail = "gcloud ADC · " + location
	}
	return status
}

// StartCloudLogin launches the official CLI browser sign-in for a cloud
// provider without blocking. Only "bedrock" and "vertex" are accepted; every
// other value is an error. A missing CLI or unconfigured SSO is reported in
// the result, not as an error.
func StartCloudLogin(provider string) (CloudLoginResult, error) {
	switch provider {
	case cloudProviderBedrock:
		return startBedrockLogin(), nil
	case cloudProviderVertex:
		return startVertexLogin(), nil
	default:
		return CloudLoginResult{}, fmt.Errorf("aiassistant: unsupported cloud provider %q: want %q or %q",
			provider, cloudProviderBedrock, cloudProviderVertex)
	}
}

// startBedrockLogin launches the AWS browser sign-in: `aws sso login` when an
// SSO profile is configured, otherwise `aws login`, which signs in with the
// console credentials and keeps refreshing them without any SSO setup.
func startBedrockLogin() CloudLoginResult {
	result := CloudLoginResult{
		Provider:   cloudProviderBedrock,
		Method:     cloudLoginAWSSSO,
		Message:    "Run the AWS SSO sign-in to authorize Bedrock.",
		Command:    bedrockLoginCmd,
		InstallURL: bedrockInstallURL,
	}
	bin, err := cloudLookPath("aws")
	if err != nil {
		result.Method = cloudLoginCLIMissing
		result.Message = "AWS CLI not found; install it and retry."
		return result
	}
	if !cloudSSOConfigured(cloudGetenv, cloudHomeDir) {
		result.Method = cloudLoginAWSLogin
		result.Command = bedrockLoginCmdNoSSO
		if err := cloudStartDetached(bin, "login"); err != nil {
			result.Message = "Could not launch the AWS sign-in; run aws login manually."
			return result
		}
		result.Started = true
		result.Message = "Complete the AWS sign-in in the browser window that just opened."
		return result
	}
	if err := cloudStartDetached(bin, "sso", "login"); err != nil {
		result.Message = "Could not launch the AWS SSO sign-in; run it manually."
		return result
	}
	result.Started = true
	result.Message = "Complete the SSO sign-in in the browser window that just opened."
	return result
}

// startVertexLogin launches the gcloud application-default login.
func startVertexLogin() CloudLoginResult {
	result := CloudLoginResult{
		Provider:   cloudProviderVertex,
		Method:     cloudLoginGcloudADC,
		Message:    "Run the gcloud sign-in to authorize Vertex AI.",
		Command:    vertexLoginCmd,
		InstallURL: vertexInstallURL,
	}
	bin, err := cloudLookPath("gcloud")
	if err != nil {
		result.Method = cloudLoginCLIMissing
		result.Message = "gcloud CLI not found; install it and retry."
		return result
	}
	if err := cloudStartDetached(bin, "auth", "application-default", "login"); err != nil {
		result.Message = "Could not launch the gcloud sign-in; run it manually."
		return result
	}
	result.Started = true
	result.Message = "Complete the sign-in in the browser window that just opened."
	return result
}

// authGetenv reads the environment through the client's injected reader when
// present, else the package-level reader tests replace.
func (c *Client) authGetenv(name string) string {
	if c != nil && c.Getenv != nil {
		return c.Getenv(name)
	}
	return cloudGetenv(name)
}

// authEnvValue is the trimmed, first non-empty named variable.
func (c *Client) authEnvValue(names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(c.authGetenv(name)); value != "" {
			return value
		}
	}
	return ""
}

// authLookPath resolves a binary through the client's injected lookup when
// present, else the package-level one.
func (c *Client) authLookPath(name string) (string, error) {
	if c != nil && c.LookPath != nil {
		return c.LookPath(name)
	}
	return cloudLookPath(name)
}

// authHomeDir reads the home directory through the client's injected reader
// when present, else the package-level one.
func (c *Client) authHomeDir() (string, error) {
	if c != nil && c.UserHomeDir != nil {
		return c.UserHomeDir()
	}
	return cloudHomeDir()
}

// authRun runs one CLI call through the client's injected runner when present,
// else the package-level one. Callers pass an already-resolved binary.
func (c *Client) authRun(ctx context.Context, bin string, args ...string) (string, error) {
	if c != nil && c.RunCLI != nil {
		return c.RunCLI(ctx, bin, args, "")
	}
	return cloudRunCmd(ctx, bin, args...)
}

// authVertexProject resolves the GCP project from explicit config and the
// environment, without touching gcloud.
func (c *Client) authVertexProject(cloud CloudConfig) string {
	for _, candidate := range []string{
		cloud.VertexProject,
		c.cloudConfig().VertexProject,
		c.authGetenv("GOOGLE_CLOUD_PROJECT"),
		c.authGetenv("GCLOUD_PROJECT"),
		c.authGetenv("GOOGLE_CLOUD_QUOTA_PROJECT"),
	} {
		if project := strings.TrimSpace(candidate); project != "" {
			return project
		}
	}
	return ""
}

// cloudSSOConfigured reports whether the AWS config carries an SSO profile or
// session. Only marker presence is inspected; the file is never returned or
// logged.
func cloudSSOConfigured(getenv func(string) string, home func() (string, error)) bool {
	if getenv == nil {
		getenv = cloudGetenv
	}
	if home == nil {
		home = cloudHomeDir
	}
	path := strings.TrimSpace(getenv("AWS_CONFIG_FILE"))
	if path == "" {
		directory, err := home()
		if err != nil || strings.TrimSpace(directory) == "" {
			return false
		}
		path = filepath.Join(directory, ".aws", "config")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	text := string(raw)
	return strings.Contains(text, "sso_start_url") || strings.Contains(text, "[sso-session")
}

// awsAccountID matches the 12-digit account id AWS returns.
var awsAccountID = regexp.MustCompile(`^\d{12}$`)

// parseAWSAccountID extracts the Account field from sts get-caller-identity,
// accepting only a 12-digit id. The ARN and user id are ignored.
func parseAWSAccountID(output string) string {
	var document struct {
		Account string `json:"Account"`
	}
	if err := json.Unmarshal([]byte(output), &document); err != nil {
		return ""
	}
	account := strings.TrimSpace(document.Account)
	if !awsAccountID.MatchString(account) {
		return ""
	}
	return account
}

// defaultCloudRunCmd runs one CLI call and returns stdout only. Stderr is
// discarded so provider error text (which may echo a credential) can never
// reach the caller.
func defaultCloudRunCmd(ctx context.Context, bin string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, bin, args...)
	var stdout strings.Builder
	command.Stdin = nil
	command.Stdout = &stdout
	command.Stderr = io.Discard
	if err := command.Run(); err != nil {
		return "", err
	}
	return stdout.String(), nil
}

// defaultCloudStartDetached starts the official CLI login with no inherited
// streams (so no token can be printed into our output) and reaps it in the
// background so no zombie child is left behind.
func defaultCloudStartDetached(bin string, args ...string) error {
	command := exec.Command(bin, args...)
	command.Stdin = nil
	command.Stdout = nil
	command.Stderr = nil
	if err := command.Start(); err != nil {
		return err
	}
	go func() { _ = command.Wait() }()
	return nil
}
