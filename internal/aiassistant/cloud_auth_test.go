package aiassistant

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// cloudAuthStub replaces every package-level side effect used by cloud_auth.go
// so a test never runs a real aws/gcloud CLI or opens a browser.
type cloudAuthStub struct {
	env     map[string]string
	home    string
	homeErr error
	bins    map[string]string

	mu         sync.Mutex
	runCalls   [][]string
	startCalls [][]string
	run        func(ctx context.Context, bin string, args []string) (string, error)
	startErr   error
}

// stubCloudAuth installs fakes and restores the real functions when the test
// finishes. The default home is an empty temporary directory so no real AWS
// config can ever be read.
func stubCloudAuth(t *testing.T) *cloudAuthStub {
	t.Helper()
	stub := &cloudAuthStub{
		env:  map[string]string{},
		home: t.TempDir(),
		bins: map[string]string{},
	}
	previousLookPath := cloudLookPath
	previousRunCmd := cloudRunCmd
	previousStart := cloudStartDetached
	previousHome := cloudHomeDir
	previousGetenv := cloudGetenv
	t.Cleanup(func() {
		cloudLookPath = previousLookPath
		cloudRunCmd = previousRunCmd
		cloudStartDetached = previousStart
		cloudHomeDir = previousHome
		cloudGetenv = previousGetenv
	})

	cloudGetenv = func(name string) string { return stub.env[name] }
	cloudLookPath = func(name string) (string, error) {
		if path, ok := stub.bins[name]; ok {
			return path, nil
		}
		return "", exec.ErrNotFound
	}
	cloudHomeDir = func() (string, error) {
		if stub.homeErr != nil {
			return "", stub.homeErr
		}
		return stub.home, nil
	}
	cloudRunCmd = func(ctx context.Context, bin string, args ...string) (string, error) {
		stub.mu.Lock()
		stub.runCalls = append(stub.runCalls, append([]string{bin}, args...))
		run := stub.run
		stub.mu.Unlock()
		if run == nil {
			return "", errors.New("unexpected CLI call")
		}
		return run(ctx, bin, args)
	}
	cloudStartDetached = func(bin string, args ...string) error {
		stub.mu.Lock()
		stub.startCalls = append(stub.startCalls, append([]string{bin}, args...))
		err := stub.startErr
		stub.mu.Unlock()
		return err
	}
	return stub
}

// cloudAuthClient is a Client wired to the stub environment, leaving the CLI
// hooks nil so the package-level fakes are used.
func cloudAuthClient(stub *cloudAuthStub) *Client {
	return &Client{Getenv: func(name string) string { return stub.env[name] }}
}

func (s *cloudAuthStub) runs() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	calls := make([][]string, len(s.runCalls))
	for i, call := range s.runCalls {
		calls[i] = append([]string(nil), call...)
	}
	return calls
}

func (s *cloudAuthStub) starts() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	calls := make([][]string, len(s.startCalls))
	for i, call := range s.startCalls {
		calls[i] = append([]string(nil), call...)
	}
	return calls
}

func writeAWSConfig(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

func cloudStatusByProvider(t *testing.T, statuses []CloudConnectionStatus, provider string) CloudConnectionStatus {
	t.Helper()
	for _, status := range statuses {
		if status.Provider == provider {
			return status
		}
	}
	t.Fatalf("no status for %q in %+v", provider, statuses)
	return CloudConnectionStatus{}
}

// assertNoSecret fails when any field of value contains one of the forbidden
// strings, checked through the value's JSON form.
func assertNoSecret(t *testing.T, value any, secrets ...string) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		if strings.Contains(string(raw), secret) {
			t.Fatalf("secret %q leaked into %s", secret, raw)
		}
	}
}

func TestCloudAuthDefaults(t *testing.T) {
	if cloudLookPath == nil || cloudRunCmd == nil || cloudStartDetached == nil || cloudHomeDir == nil || cloudGetenv == nil {
		t.Fatal("cloud auth hooks must all have defaults")
	}
	if cloudProbeTimeout > 2500*time.Millisecond {
		t.Fatalf("probe timeout = %s, want <= 2.5s", cloudProbeTimeout)
	}
}

func TestProbeCloudConnectionsDefaults(t *testing.T) {
	stub := stubCloudAuth(t)
	statuses := cloudAuthClient(stub).ProbeCloudConnections(context.Background(), CloudConfig{})
	if len(statuses) != 2 {
		t.Fatalf("statuses = %+v", statuses)
	}

	bedrock := statuses[0]
	if bedrock.Provider != "bedrock" || bedrock.Label != "AWS Bedrock" {
		t.Fatalf("bedrock = %+v", bedrock)
	}
	if bedrock.CLIFound || bedrock.Connected || bedrock.AuthMethod != "none" {
		t.Fatalf("bedrock = %+v", bedrock)
	}
	if bedrock.Region != "us-east-1" || bedrock.InstallURL != bedrockInstallURL || bedrock.LoginCmd != "aws login" {
		t.Fatalf("bedrock = %+v", bedrock)
	}
	if bedrock.SSOConfigured || bedrock.Account != "" {
		t.Fatalf("bedrock = %+v", bedrock)
	}

	vertex := statuses[1]
	if vertex.Provider != "vertex" || vertex.Label != "Google Vertex AI" {
		t.Fatalf("vertex = %+v", vertex)
	}
	if vertex.CLIFound || vertex.Connected || vertex.AuthMethod != "none" {
		t.Fatalf("vertex = %+v", vertex)
	}
	if vertex.Region != "us-central1" || vertex.InstallURL != vertexInstallURL || vertex.LoginCmd != vertexLoginCmd {
		t.Fatalf("vertex = %+v", vertex)
	}
	if len(stub.runs()) != 0 {
		t.Fatalf("unexpected CLI calls: %v", stub.runs())
	}
}

func TestProbeBedrockBearerToken(t *testing.T) {
	const token = "bedrock-secret-bearer-token"
	stub := stubCloudAuth(t)
	stub.env["AWS_BEARER_TOKEN_BEDROCK"] = token
	status := cloudStatusByProvider(t,
		cloudAuthClient(stub).ProbeCloudConnections(context.Background(), CloudConfig{BedrockRegion: "eu-west-1"}),
		"bedrock")
	if !status.Connected || status.AuthMethod != "bearer-token" || status.Account != "" {
		t.Fatalf("bedrock = %+v", status)
	}
	if status.Region != "eu-west-1" || status.Detail != "Bearer token · eu-west-1" {
		t.Fatalf("bedrock = %+v", status)
	}
	if len(stub.runs()) != 0 {
		t.Fatalf("bearer token must not call a CLI: %v", stub.runs())
	}
	assertNoSecret(t, status, token)
}

func TestProbeBedrockAWSCLI(t *testing.T) {
	const arn = "arn:aws:iam::123456789012:user/demo"
	t.Run("connected", func(t *testing.T) {
		stub := stubCloudAuth(t)
		stub.bins["aws"] = "/fake/aws"
		stub.run = func(context.Context, string, []string) (string, error) {
			return `{"UserId":"AIDAEXAMPLE","Account":"123456789012","Arn":"` + arn + `"}`, nil
		}
		status := cloudStatusByProvider(t,
			cloudAuthClient(stub).ProbeCloudConnections(context.Background(), CloudConfig{BedrockRegion: "us-west-2"}),
			"bedrock")
		if !status.CLIFound || !status.Connected || status.AuthMethod != "aws-cli" || status.Account != "123456789012" {
			t.Fatalf("bedrock = %+v", status)
		}
		if status.Region != "us-west-2" || status.Detail != "AWS CLI · 123456789012 · us-west-2" {
			t.Fatalf("bedrock = %+v", status)
		}
		calls := stub.runs()
		if len(calls) != 1 || calls[0][0] != "/fake/aws" {
			t.Fatalf("calls = %v", calls)
		}
		if got := strings.Join(calls[0][1:], " "); got != "sts get-caller-identity --output json" {
			t.Fatalf("args = %q", got)
		}
	})

	t.Run("not signed in", func(t *testing.T) {
		const stderrText = "ExpiredToken: the session token is secret-stderr-content"
		stub := stubCloudAuth(t)
		stub.bins["aws"] = "/fake/aws"
		stub.run = func(context.Context, string, []string) (string, error) {
			return "", errors.New(stderrText)
		}
		status := cloudStatusByProvider(t,
			cloudAuthClient(stub).ProbeCloudConnections(context.Background(), CloudConfig{}),
			"bedrock")
		if !status.CLIFound || status.Connected || status.Account != "" {
			t.Fatalf("bedrock = %+v", status)
		}
		if status.Detail != "aws CLI is not signed in" {
			t.Fatalf("detail = %q", status.Detail)
		}
		assertNoSecret(t, status, "secret-stderr-content")
	})

	t.Run("invalid account", func(t *testing.T) {
		stub := stubCloudAuth(t)
		stub.bins["aws"] = "/fake/aws"
		stub.run = func(context.Context, string, []string) (string, error) {
			return `{"Account":"not-an-account"}`, nil
		}
		status := cloudStatusByProvider(t,
			cloudAuthClient(stub).ProbeCloudConnections(context.Background(), CloudConfig{}),
			"bedrock")
		if status.Connected || status.Account != "" || status.AuthMethod != "none" {
			t.Fatalf("bedrock = %+v", status)
		}
	})

	t.Run("invalid json", func(t *testing.T) {
		stub := stubCloudAuth(t)
		stub.bins["aws"] = "/fake/aws"
		stub.run = func(context.Context, string, []string) (string, error) {
			return "not json", nil
		}
		status := cloudStatusByProvider(t,
			cloudAuthClient(stub).ProbeCloudConnections(context.Background(), CloudConfig{}),
			"bedrock")
		if status.Connected || status.Account != "" {
			t.Fatalf("bedrock = %+v", status)
		}
	})
}

func TestProbeBedrockSSOConfiguration(t *testing.T) {
	t.Run("sso session in home config", func(t *testing.T) {
		stub := stubCloudAuth(t)
		writeAWSConfig(t, filepath.Join(stub.home, ".aws", "config"), "[sso-session demo]\nsso_region = us-east-1\n")
		status := cloudStatusByProvider(t,
			cloudAuthClient(stub).ProbeCloudConnections(context.Background(), CloudConfig{}),
			"bedrock")
		if !status.SSOConfigured || status.LoginCmd != "aws sso login" {
			t.Fatalf("bedrock = %+v", status)
		}
	})

	t.Run("sso start url in AWS_CONFIG_FILE", func(t *testing.T) {
		stub := stubCloudAuth(t)
		path := filepath.Join(t.TempDir(), "custom-aws-config")
		stub.env["AWS_CONFIG_FILE"] = path
		writeAWSConfig(t, path, "[profile demo]\nsso_start_url = https://example.awsapps.com/start\n")
		status := cloudStatusByProvider(t,
			cloudAuthClient(stub).ProbeCloudConnections(context.Background(), CloudConfig{}),
			"bedrock")
		if !status.SSOConfigured || status.LoginCmd != "aws sso login" {
			t.Fatalf("bedrock = %+v", status)
		}
	})

	t.Run("no sso", func(t *testing.T) {
		stub := stubCloudAuth(t)
		writeAWSConfig(t, filepath.Join(stub.home, ".aws", "config"), "[profile plain]\nregion = us-east-1\n")
		status := cloudStatusByProvider(t,
			cloudAuthClient(stub).ProbeCloudConnections(context.Background(), CloudConfig{}),
			"bedrock")
		if status.SSOConfigured || status.LoginCmd != "aws login" {
			t.Fatalf("bedrock = %+v", status)
		}
	})

	t.Run("home error", func(t *testing.T) {
		stub := stubCloudAuth(t)
		stub.homeErr = errors.New("no home")
		status := cloudStatusByProvider(t,
			cloudAuthClient(stub).ProbeCloudConnections(context.Background(), CloudConfig{}),
			"bedrock")
		if status.SSOConfigured {
			t.Fatalf("bedrock = %+v", status)
		}
	})
}

func TestProbeVertexAPIKey(t *testing.T) {
	for _, name := range []string{"VERTEX_API_KEY", "GOOGLE_CLOUD_API_KEY"} {
		t.Run(name, func(t *testing.T) {
			const key = "vertex-secret-api-key"
			stub := stubCloudAuth(t)
			stub.env[name] = key
			status := cloudStatusByProvider(t,
				cloudAuthClient(stub).ProbeCloudConnections(context.Background(), CloudConfig{VertexLocation: "europe-west4"}),
				"vertex")
			if !status.Connected || status.AuthMethod != "api-key" || status.Account != "" {
				t.Fatalf("vertex = %+v", status)
			}
			if status.Region != "europe-west4" || status.Detail != "API key · europe-west4" {
				t.Fatalf("vertex = %+v", status)
			}
			if len(stub.runs()) != 0 {
				t.Fatalf("api key must not call a CLI: %v", stub.runs())
			}
			assertNoSecret(t, status, key)
		})
	}
}

func TestProbeVertexGcloudADC(t *testing.T) {
	const token = "ya29.secret-access-token"

	t.Run("token and project from CLI", func(t *testing.T) {
		stub := stubCloudAuth(t)
		stub.bins["gcloud"] = "/fake/gcloud"
		stub.run = func(_ context.Context, _ string, args []string) (string, error) {
			switch strings.Join(args, " ") {
			case "auth application-default print-access-token":
				return token + "\n", nil
			case "config get-value project":
				return "demo-project\n", nil
			default:
				return "", errors.New("unexpected args")
			}
		}
		status := cloudStatusByProvider(t,
			cloudAuthClient(stub).ProbeCloudConnections(context.Background(), CloudConfig{VertexLocation: "europe-west4"}),
			"vertex")
		if !status.CLIFound || !status.Connected || status.AuthMethod != "gcloud-adc" || status.Account != "demo-project" {
			t.Fatalf("vertex = %+v", status)
		}
		if status.Detail != "gcloud ADC · demo-project · europe-west4" {
			t.Fatalf("detail = %q", status.Detail)
		}
		calls := stub.runs()
		if len(calls) != 2 || calls[0][0] != "/fake/gcloud" || calls[1][0] != "/fake/gcloud" {
			t.Fatalf("calls = %v", calls)
		}
		assertNoSecret(t, status, token)
	})

	t.Run("project from config skips gcloud config", func(t *testing.T) {
		stub := stubCloudAuth(t)
		stub.bins["gcloud"] = "/fake/gcloud"
		stub.run = func(context.Context, string, []string) (string, error) {
			return token, nil
		}
		status := cloudStatusByProvider(t,
			cloudAuthClient(stub).ProbeCloudConnections(context.Background(), CloudConfig{VertexProject: "configured-project"}),
			"vertex")
		if status.Account != "configured-project" || !status.Connected {
			t.Fatalf("vertex = %+v", status)
		}
		if calls := stub.runs(); len(calls) != 1 {
			t.Fatalf("calls = %v", calls)
		}
	})

	t.Run("project from environment", func(t *testing.T) {
		stub := stubCloudAuth(t)
		stub.bins["gcloud"] = "/fake/gcloud"
		stub.env["GOOGLE_CLOUD_PROJECT"] = "env-project"
		stub.run = func(context.Context, string, []string) (string, error) {
			return token, nil
		}
		status := cloudStatusByProvider(t,
			cloudAuthClient(stub).ProbeCloudConnections(context.Background(), CloudConfig{}),
			"vertex")
		if status.Account != "env-project" {
			t.Fatalf("vertex = %+v", status)
		}
	})

	t.Run("unset project is omitted", func(t *testing.T) {
		stub := stubCloudAuth(t)
		stub.bins["gcloud"] = "/fake/gcloud"
		stub.run = func(context.Context, string, []string) (string, error) {
			return "(unset)\n", nil
		}
		status := cloudStatusByProvider(t,
			cloudAuthClient(stub).ProbeCloudConnections(context.Background(), CloudConfig{}),
			"vertex")
		// The token call gets "(unset)" too, which is non-empty, so the
		// provider counts as connected but has no project.
		if !status.Connected || status.Account != "" {
			t.Fatalf("vertex = %+v", status)
		}
	})

	t.Run("empty token", func(t *testing.T) {
		stub := stubCloudAuth(t)
		stub.bins["gcloud"] = "/fake/gcloud"
		stub.run = func(context.Context, string, []string) (string, error) {
			return "  \n", nil
		}
		status := cloudStatusByProvider(t,
			cloudAuthClient(stub).ProbeCloudConnections(context.Background(), CloudConfig{}),
			"vertex")
		if status.Connected || status.AuthMethod != "none" || status.Account != "" {
			t.Fatalf("vertex = %+v", status)
		}
	})

	t.Run("cli error", func(t *testing.T) {
		stub := stubCloudAuth(t)
		stub.bins["gcloud"] = "/fake/gcloud"
		stub.run = func(context.Context, string, []string) (string, error) {
			return "", errors.New("secret-gcloud-stderr")
		}
		status := cloudStatusByProvider(t,
			cloudAuthClient(stub).ProbeCloudConnections(context.Background(), CloudConfig{}),
			"vertex")
		if status.Connected || status.Account != "" {
			t.Fatalf("vertex = %+v", status)
		}
		assertNoSecret(t, status, "secret-gcloud-stderr")
	})

	t.Run("cli missing", func(t *testing.T) {
		stub := stubCloudAuth(t)
		status := cloudStatusByProvider(t,
			cloudAuthClient(stub).ProbeCloudConnections(context.Background(), CloudConfig{}),
			"vertex")
		if status.CLIFound || status.Connected || status.Detail != "gcloud CLI not found" {
			t.Fatalf("vertex = %+v", status)
		}
	})
}

func TestProbeCloudConnectionsHonoursContextDeadline(t *testing.T) {
	stub := stubCloudAuth(t)
	stub.bins["aws"] = "/fake/aws"
	stub.bins["gcloud"] = "/fake/gcloud"
	stub.run = func(ctx context.Context, _ string, _ []string) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	statuses := cloudAuthClient(stub).ProbeCloudConnections(ctx, CloudConfig{})
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("probe took %s", elapsed)
	}
	for _, status := range statuses {
		if status.Connected {
			t.Fatalf("provider %q connected after deadline: %+v", status.Provider, status)
		}
	}
}

func TestProbeCloudConnectionsRunsProvidersInParallel(t *testing.T) {
	stub := stubCloudAuth(t)
	stub.bins["aws"] = "/fake/aws"
	stub.bins["gcloud"] = "/fake/gcloud"
	arrived := make(chan struct{}, 2)
	release := make(chan struct{})
	stub.run = func(ctx context.Context, bin string, _ []string) (string, error) {
		arrived <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		if bin == "/fake/aws" {
			return `{"Account":"123456789012"}`, nil
		}
		return "ya29.token", nil
	}
	// Release both calls only once both providers are inside the CLI call:
	// a sequential implementation would time out instead.
	go func() {
		<-arrived
		<-arrived
		close(release)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	statuses := cloudAuthClient(stub).ProbeCloudConnections(ctx, CloudConfig{VertexProject: "demo-project"})
	for _, status := range statuses {
		if !status.Connected {
			t.Fatalf("provider %q did not connect: %+v", status.Provider, status)
		}
	}
}

func TestCloudAuthJSONShapes(t *testing.T) {
	status := CloudConnectionStatus{
		Provider:   "bedrock",
		Label:      "AWS Bedrock",
		AuthMethod: "none",
		InstallURL: bedrockInstallURL,
		LoginCmd:   bedrockLoginCmd,
	}
	raw, err := json.Marshal(status)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, key := range []string{"provider", "label", "cliFound", "connected", "authMethod", "installUrl", "loginCmd"} {
		if _, ok := fields[key]; !ok {
			t.Fatalf("missing %q in %s", key, raw)
		}
	}
	for _, key := range []string{"account", "region", "ssoConfigured", "detail"} {
		if _, ok := fields[key]; ok {
			t.Fatalf("unexpected %q in %s", key, raw)
		}
	}

	result := CloudLoginResult{Provider: "vertex", Started: true, Method: "gcloud-adc", Message: "ok", Command: vertexLoginCmd}
	raw, err = json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(raw), "installUrl") {
		t.Fatalf("installUrl should be omitted when empty: %s", raw)
	}
	result.InstallURL = vertexInstallURL
	raw, err = json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(raw), `"installUrl":"`+vertexInstallURL+`"`) {
		t.Fatalf("installUrl missing: %s", raw)
	}
}

func TestStartCloudLoginRejectsUnknownProvider(t *testing.T) {
	stub := stubCloudAuth(t)
	for _, provider := range []string{"", "azure", "Bedrock", "gcp", " aws "} {
		result, err := StartCloudLogin(provider)
		if err == nil {
			t.Fatalf("provider %q: expected an error", provider)
		}
		if result != (CloudLoginResult{}) {
			t.Fatalf("provider %q: result = %+v", provider, result)
		}
	}
	if calls := stub.starts(); len(calls) != 0 {
		t.Fatalf("unexpected launches: %v", calls)
	}
}

func TestStartCloudLoginVertex(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		stub := stubCloudAuth(t)
		stub.bins["gcloud"] = "/fake/gcloud"
		result, err := StartCloudLogin("vertex")
		if err != nil {
			t.Fatalf("login: %v", err)
		}
		if !result.Started || result.Method != "gcloud-adc" || result.Command != vertexLoginCmd {
			t.Fatalf("result = %+v", result)
		}
		if result.InstallURL != vertexInstallURL || result.Message == "" {
			t.Fatalf("result = %+v", result)
		}
		calls := stub.starts()
		if len(calls) != 1 || strings.Join(calls[0], " ") != "/fake/gcloud auth application-default login" {
			t.Fatalf("launches = %v", calls)
		}
	})

	t.Run("cli missing", func(t *testing.T) {
		stub := stubCloudAuth(t)
		result, err := StartCloudLogin("vertex")
		if err != nil {
			t.Fatalf("login: %v", err)
		}
		if result.Started || result.Method != "cli-missing" || result.InstallURL != vertexInstallURL {
			t.Fatalf("result = %+v", result)
		}
		if calls := stub.starts(); len(calls) != 0 {
			t.Fatalf("unexpected launches: %v", calls)
		}
	})

	t.Run("launch failure", func(t *testing.T) {
		stub := stubCloudAuth(t)
		stub.bins["gcloud"] = "/fake/gcloud"
		stub.startErr = errors.New("boom")
		result, err := StartCloudLogin("vertex")
		if err != nil {
			t.Fatalf("login: %v", err)
		}
		if result.Started || result.Message == "" {
			t.Fatalf("result = %+v", result)
		}
	})
}

func TestStartCloudLoginBedrock(t *testing.T) {
	const config = "[profile demo]\nsso_start_url = https://example.awsapps.com/start\n"

	t.Run("sso configured", func(t *testing.T) {
		const secret = "bedrock-secret-token"
		stub := stubCloudAuth(t)
		stub.bins["aws"] = "/fake/aws"
		stub.env["AWS_BEARER_TOKEN_BEDROCK"] = secret
		writeAWSConfig(t, filepath.Join(stub.home, ".aws", "config"), config)
		result, err := StartCloudLogin("bedrock")
		if err != nil {
			t.Fatalf("login: %v", err)
		}
		if !result.Started || result.Method != "aws-sso" || result.Command != bedrockLoginCmd {
			t.Fatalf("result = %+v", result)
		}
		calls := stub.starts()
		if len(calls) != 1 || strings.Join(calls[0], " ") != "/fake/aws sso login" {
			t.Fatalf("launches = %v", calls)
		}
		assertNoSecret(t, result, secret)
	})

	t.Run("AWS_CONFIG_FILE override", func(t *testing.T) {
		stub := stubCloudAuth(t)
		stub.bins["aws"] = "/fake/aws"
		path := filepath.Join(t.TempDir(), "custom-config")
		stub.env["AWS_CONFIG_FILE"] = path
		writeAWSConfig(t, path, "[sso-session demo]\nsso_region = eu-west-1\n")
		result, err := StartCloudLogin("bedrock")
		if err != nil {
			t.Fatalf("login: %v", err)
		}
		if !result.Started || result.Method != "aws-sso" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("no sso launches aws login", func(t *testing.T) {
		stub := stubCloudAuth(t)
		stub.bins["aws"] = "/fake/aws"
		result, err := StartCloudLogin("bedrock")
		if err != nil {
			t.Fatalf("login: %v", err)
		}
		if !result.Started || result.Method != "aws-login" || result.Command != "aws login" {
			t.Fatalf("result = %+v", result)
		}
		if result.Message != "Complete the AWS sign-in in the browser window that just opened." {
			t.Fatalf("message = %q", result.Message)
		}
		calls := stub.starts()
		if len(calls) != 1 || strings.Join(calls[0], " ") != "/fake/aws login" {
			t.Fatalf("launches = %v", calls)
		}
	})

	t.Run("no sso launch failure", func(t *testing.T) {
		stub := stubCloudAuth(t)
		stub.bins["aws"] = "/fake/aws"
		stub.startErr = errors.New("boom")
		result, err := StartCloudLogin("bedrock")
		if err != nil {
			t.Fatalf("login: %v", err)
		}
		if result.Started || result.Method != "aws-login" || result.Message == "" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("cli missing", func(t *testing.T) {
		stub := stubCloudAuth(t)
		result, err := StartCloudLogin("bedrock")
		if err != nil {
			t.Fatalf("login: %v", err)
		}
		if result.Started || result.Method != "cli-missing" || result.InstallURL != bedrockInstallURL {
			t.Fatalf("result = %+v", result)
		}
		if calls := stub.starts(); len(calls) != 0 {
			t.Fatalf("unexpected launches: %v", calls)
		}
	})

	t.Run("launch failure", func(t *testing.T) {
		stub := stubCloudAuth(t)
		stub.bins["aws"] = "/fake/aws"
		stub.startErr = errors.New("boom")
		writeAWSConfig(t, filepath.Join(stub.home, ".aws", "config"), config)
		result, err := StartCloudLogin("bedrock")
		if err != nil {
			t.Fatalf("login: %v", err)
		}
		if result.Started || result.Message == "" {
			t.Fatalf("result = %+v", result)
		}
	})
}

func TestProbeCloudConnectionsNilContext(t *testing.T) {
	stub := stubCloudAuth(t)
	statuses := cloudAuthClient(stub).ProbeCloudConnections(nil, CloudConfig{})
	if len(statuses) != 2 {
		t.Fatalf("statuses = %+v", statuses)
	}
}

func TestCloudAuthHelperFallbacks(t *testing.T) {
	stub := stubCloudAuth(t)
	stub.env["AWS_BEARER_TOKEN_BEDROCK"] = "token"
	stub.bins["aws"] = "/fake/aws"
	var client *Client
	if got := client.authGetenv("AWS_BEARER_TOKEN_BEDROCK"); got != "token" {
		t.Fatalf("authGetenv = %q", got)
	}
	if bin, err := client.authLookPath("aws"); err != nil || bin != "/fake/aws" {
		t.Fatalf("authLookPath = %q, %v", bin, err)
	}
	if home, err := client.authHomeDir(); err != nil || home != stub.home {
		t.Fatalf("authHomeDir = %q, %v", home, err)
	}
	if _, err := client.authRun(context.Background(), "/fake/aws"); err == nil {
		t.Fatal("authRun should surface the stub's unexpected-call error")
	}
	if cloudSSOConfigured(nil, nil) {
		t.Fatal("an empty home must not report SSO")
	}
	stub.home = ""
	if cloudSSOConfigured(nil, nil) {
		t.Fatal("an empty home path must not report SSO")
	}
}

func TestProbeCloudAuthClientHooks(t *testing.T) {
	stub := stubCloudAuth(t)
	// The package-level reader hides a token: the client's own reader must win.
	stub.env["AWS_BEARER_TOKEN_BEDROCK"] = "package-token"
	client := &Client{
		Getenv:      func(string) string { return "" },
		LookPath:    func(name string) (string, error) { return "/client/" + name, nil },
		UserHomeDir: func() (string, error) { return "", errors.New("no home") },
		RunCLI: func(_ context.Context, bin string, args []string, _ string) (string, error) {
			if bin == "/client/aws" && strings.Join(args, " ") == "sts get-caller-identity --output json" {
				return `{"Account":"210987654321"}`, nil
			}
			return "", errors.New("unexpected call")
		},
	}
	statuses := client.ProbeCloudConnections(context.Background(), CloudConfig{})
	bedrock := statuses[0]
	if !bedrock.Connected || bedrock.AuthMethod != "aws-cli" || bedrock.Account != "210987654321" {
		t.Fatalf("bedrock = %+v", bedrock)
	}
	if statuses[1].Connected {
		t.Fatalf("vertex = %+v", statuses[1])
	}
}

func TestCloudAuthExecDefaults(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Skipf("no executable: %v", err)
	}

	t.Run("run returns stdout", func(t *testing.T) {
		output, err := defaultCloudRunCmd(context.Background(), executable, "-test.list=.")
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		if !strings.Contains(output, "TestCloudAuthExecDefaults") {
			t.Fatalf("output = %q", output)
		}
	})

	t.Run("run honours context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := defaultCloudRunCmd(ctx, executable, "-test.run=^$"); err == nil {
			t.Fatal("expected a cancelled error")
		}
	})

	t.Run("start is detached", func(t *testing.T) {
		start := time.Now()
		if err := defaultCloudStartDetached(executable, "-test.run=^$"); err != nil {
			t.Fatalf("start: %v", err)
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("start blocked for %s", elapsed)
		}
	})

	t.Run("start reports a missing binary", func(t *testing.T) {
		if err := defaultCloudStartDetached(filepath.Join(t.TempDir(), "definitely-missing")); err == nil {
			t.Fatal("expected an error")
		}
	})
}
