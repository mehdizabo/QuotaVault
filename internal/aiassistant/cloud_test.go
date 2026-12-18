package aiassistant

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// cloudClient is a Client whose environment, binaries and CLI are all fakes.
func cloudClient(env map[string]string) *Client {
	return &Client{
		HTTPClient: &http.Client{Timeout: 5 * time.Second},
		LookPath:   func(string) (string, error) { return "", exec.ErrNotFound },
		RunCLI: func(context.Context, string, []string, string) (string, error) {
			return "", errors.New("unexpected CLI call")
		},
		Getenv:      func(name string) string { return env[name] },
		UserHomeDir: func() (string, error) { return "", errors.New("no home") },
	}
}

// withBinary makes one binary resolvable and leaves the rest missing.
func withBinary(client *Client, name string) *Client {
	client.LookPath = func(wanted string) (string, error) {
		if wanted == name {
			return "/fake/" + wanted, nil
		}
		return "", exec.ErrNotFound
	}
	return client
}

func sourceByKind(t *testing.T, sources []SourceInfo, kind string) SourceInfo {
	t.Helper()
	for _, source := range sources {
		if source.Kind == kind {
			return source
		}
	}
	t.Fatalf("no source %q in %+v", kind, sources)
	return SourceInfo{}
}

func modelIDs(models []ModelInfo) []string {
	ids := make([]string, 0, len(models))
	for _, model := range models {
		ids = append(ids, model.ID)
	}
	return ids
}

// --- discovery ------------------------------------------------------------

func TestDiscoverSourcesCloud(t *testing.T) {
	t.Run("bedrock bearer token", func(t *testing.T) {
		client := cloudClient(map[string]string{"AWS_BEARER_TOKEN_BEDROCK": "token"})
		info := sourceByKind(t, client.DiscoverSourcesWithCloud(context.Background(), nil, CloudConfig{}), SourceBedrock)
		if !info.Available || info.Label != "AWS Bedrock" || info.Detail != "Bearer token · us-east-1" {
			t.Fatalf("bedrock = %+v", info)
		}
	})
	t.Run("bedrock aws cli", func(t *testing.T) {
		client := withBinary(cloudClient(nil), "aws")
		info := sourceByKind(t, client.DiscoverSourcesWithCloud(context.Background(), nil, CloudConfig{}), SourceBedrock)
		if !info.Available || info.Detail != "AWS CLI · us-east-1" {
			t.Fatalf("bedrock = %+v", info)
		}
	})
	t.Run("bedrock unavailable", func(t *testing.T) {
		info := sourceByKind(t, cloudClient(nil).DiscoverSourcesWithCloud(context.Background(), nil, CloudConfig{}), SourceBedrock)
		if info.Available || info.Detail != "aws CLI / AWS_BEARER_TOKEN_BEDROCK" {
			t.Fatalf("bedrock = %+v", info)
		}
	})
	t.Run("bedrock region override", func(t *testing.T) {
		client := cloudClient(map[string]string{"AWS_BEARER_TOKEN_BEDROCK": "token"})
		info := sourceByKind(t, client.DiscoverSourcesWithCloud(context.Background(), nil, CloudConfig{BedrockRegion: "eu-west-1"}), SourceBedrock)
		if info.Detail != "Bearer token · eu-west-1" {
			t.Fatalf("bedrock = %+v", info)
		}
	})

	t.Run("vertex api key", func(t *testing.T) {
		client := cloudClient(map[string]string{"VERTEX_API_KEY": "key", "GOOGLE_CLOUD_LOCATION": "europe-west4"})
		info := sourceByKind(t, client.DiscoverSourcesWithCloud(context.Background(), nil, CloudConfig{}), SourceVertex)
		if !info.Available || info.Label != "Google Vertex AI" || info.Detail != "API key · europe-west4" {
			t.Fatalf("vertex = %+v", info)
		}
	})
	t.Run("vertex gcloud with project", func(t *testing.T) {
		client := withBinary(cloudClient(map[string]string{"GOOGLE_CLOUD_PROJECT": "demo-project"}), "gcloud")
		info := sourceByKind(t, client.DiscoverSourcesWithCloud(context.Background(), nil, CloudConfig{}), SourceVertex)
		if !info.Available || info.Detail != "gcloud · demo-project · us-central1" {
			t.Fatalf("vertex = %+v", info)
		}
	})
	t.Run("vertex gcloud without project", func(t *testing.T) {
		client := withBinary(cloudClient(nil), "gcloud")
		info := sourceByKind(t, client.DiscoverSourcesWithCloud(context.Background(), nil, CloudConfig{}), SourceVertex)
		if !info.Available || info.Detail != "gcloud · us-central1" {
			t.Fatalf("vertex = %+v", info)
		}
	})
	t.Run("vertex unavailable", func(t *testing.T) {
		info := sourceByKind(t, cloudClient(nil).DiscoverSourcesWithCloud(context.Background(), nil, CloudConfig{}), SourceVertex)
		if info.Available || info.Detail != "gcloud CLI / VERTEX_API_KEY" {
			t.Fatalf("vertex = %+v", info)
		}
	})
}

func TestCloudRegionResolution(t *testing.T) {
	client := cloudClient(map[string]string{
		"AWS_REGION":            "eu-central-1",
		"AWS_DEFAULT_REGION":    "ap-south-1",
		"GOOGLE_CLOUD_LOCATION": "europe-west4",
		"VERTEX_LOCATION":       "asia-northeast1",
	})
	if got := client.bedrockRegion(CloudConfig{}); got != "eu-central-1" {
		t.Fatalf("region = %q", got)
	}
	if got := client.bedrockRegion(CloudConfig{BedrockRegion: "us-west-2"}); got != "us-west-2" {
		t.Fatalf("region override = %q", got)
	}
	client.Cloud.BedrockRegion = "ca-central-1"
	if got := client.bedrockRegion(CloudConfig{}); got != "ca-central-1" {
		t.Fatalf("client region = %q", got)
	}
	if got := client.bedrockRegion(CloudConfig{BedrockRegion: "not a region!"}); got != bedrockDefaultRegion {
		t.Fatalf("invalid region = %q", got)
	}

	if got := client.vertexLocation(CloudConfig{}); got != "europe-west4" {
		t.Fatalf("location = %q", got)
	}
	if got := client.vertexLocation(CloudConfig{VertexLocation: "global"}); got != "global" {
		t.Fatalf("location override = %q", got)
	}
	if got := client.vertexLocation(CloudConfig{VertexLocation: "BAD/LOCATION"}); got != vertexDefaultLocation {
		t.Fatalf("invalid location = %q", got)
	}

	empty := cloudClient(nil)
	if got := empty.bedrockRegion(CloudConfig{}); got != bedrockDefaultRegion {
		t.Fatalf("default region = %q", got)
	}
	if got := empty.vertexLocation(CloudConfig{}); got != vertexDefaultLocation {
		t.Fatalf("default location = %q", got)
	}
}

func TestCloudBaseURLs(t *testing.T) {
	client := &Client{}
	if got := client.bedrockControlBase("us-east-1"); got != "https://bedrock.us-east-1.amazonaws.com" {
		t.Fatalf("control base = %q", got)
	}
	if got := client.bedrockRuntimeBase("us-east-1"); got != "https://bedrock-runtime.us-east-1.amazonaws.com" {
		t.Fatalf("runtime base = %q", got)
	}
	if got := client.vertexBaseURL("europe-west4"); got != "https://europe-west4-aiplatform.googleapis.com" {
		t.Fatalf("regional vertex base = %q", got)
	}
	if got := client.vertexBaseURL("global"); got != "https://aiplatform.googleapis.com" {
		t.Fatalf("global vertex base = %q", got)
	}

	client.BedrockBaseURL = "http://127.0.0.1:9/"
	client.VertexBaseURL = "http://127.0.0.1:8/"
	if got := client.bedrockControlBase("us-east-1"); got != "http://127.0.0.1:9" {
		t.Fatalf("overridden control base = %q", got)
	}
	if got := client.bedrockRuntimeBase("us-east-1"); got != "http://127.0.0.1:9" {
		t.Fatalf("overridden runtime base = %q", got)
	}
	if got := client.vertexBaseURL("global"); got != "http://127.0.0.1:8" {
		t.Fatalf("overridden vertex base = %q", got)
	}
	if got := client.vertexExpressBase(); got != "http://127.0.0.1:8" {
		t.Fatalf("overridden express base = %q", got)
	}
}

// --- bedrock models -------------------------------------------------------

func TestListModelsBedrockHTTP(t *testing.T) {
	const token = "bedrock-bearer-token"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/foundation-models" || r.URL.Query().Get("byOutputModality") != "TEXT" {
			t.Errorf("request = %s %s", r.Method, r.URL)
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `{"modelSummaries":[
			{"modelId":"anthropic.claude-3-haiku","modelName":"Claude 3 Haiku"},
			{"modelId":"amazon.titan-text-lite","modelName":"Titan Lite"},
			{"modelId":"anthropic.claude-3-haiku","modelName":"dup"}
		]}`)
	}))
	defer server.Close()

	client := cloudClient(map[string]string{"AWS_BEARER_TOKEN_BEDROCK": token})
	client.BedrockBaseURL = server.URL
	models, err := client.ListModelsWithCloud(context.Background(), SourceBedrock, nil, nil, CloudConfig{})
	if err != nil {
		t.Fatalf("list models: %v", err)
	}
	ids := modelIDs(models)
	if len(ids) != 2 || ids[0] != "anthropic.claude-3-haiku" || ids[1] != "amazon.titan-text-lite" {
		t.Fatalf("models = %v", ids)
	}
	if models[0].Source != SourceBedrock || models[0].Name != "Claude 3 Haiku" {
		t.Fatalf("model = %+v", models[0])
	}
}

func TestListModelsBedrockCLI(t *testing.T) {
	client := withBinary(cloudClient(nil), "aws")
	var gotBin string
	var gotArgs []string
	client.RunCLI = func(_ context.Context, bin string, args []string, _ string) (string, error) {
		gotBin, gotArgs = bin, args
		return `{"modelSummaries":[{"modelId":"amazon.nova-pro-v1:0","modelName":"Nova Pro"}]}`, nil
	}
	models, err := client.ListModelsWithCloud(context.Background(), SourceBedrock, nil, nil, CloudConfig{BedrockRegion: "eu-west-1"})
	if err != nil {
		t.Fatalf("list models: %v", err)
	}
	if len(models) != 1 || models[0].ID != "amazon.nova-pro-v1:0" {
		t.Fatalf("models = %+v", models)
	}
	if gotBin != "/fake/aws" {
		t.Fatalf("bin = %q", gotBin)
	}
	want := []string{"bedrock", "list-foundation-models", "--region", "eu-west-1", "--by-output-modality", "TEXT", "--output", "json"}
	if strings.Join(gotArgs, " ") != strings.Join(want, " ") {
		t.Fatalf("args = %v, want %v", gotArgs, want)
	}
}

func TestListModelsBedrockFallback(t *testing.T) {
	const token = "bedrock-bearer-token"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		io.WriteString(w, `{"message":"boom"}`)
	}))
	defer server.Close()

	client := cloudClient(map[string]string{"AWS_BEARER_TOKEN_BEDROCK": token})
	client.BedrockBaseURL = server.URL
	models, err := client.ListModelsWithCloud(context.Background(), SourceBedrock, nil, nil, CloudConfig{})
	if err != nil {
		t.Fatalf("list models: %v", err)
	}
	if len(models) != 5 || models[0].ID != "us.anthropic.claude-haiku-4-5-20251001-v1:0" {
		t.Fatalf("curated models = %+v", models)
	}

	cliClient := withBinary(cloudClient(nil), "aws")
	cliClient.RunCLI = func(context.Context, string, []string, string) (string, error) {
		return "", errors.New("aws failed")
	}
	models, err = cliClient.ListModelsWithCloud(context.Background(), SourceBedrock, nil, nil, CloudConfig{})
	if err != nil || len(models) != 5 {
		t.Fatalf("cli fallback models = %+v, err = %v", models, err)
	}
}

// --- bedrock extraction ---------------------------------------------------

const converseAnswer = `{"output":{"message":{"content":[{"text":"{\"found\":true,\"amount\":4.2,\"currency\":\"USD\",\"confidence\":\"high\",\"note\":\"bedrock\"}"}]}}}`

func TestExtractBalanceBedrockHTTP(t *testing.T) {
	const token = "bedrock-bearer-token"
	const model = "us.anthropic.claude-haiku-4-5-20251001-v1:0"
	var gotBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/model/"+model+"/converse" {
			t.Errorf("path = %q", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		gotBody, _ = io.ReadAll(r.Body)
		io.WriteString(w, converseAnswer)
	}))
	defer server.Close()

	client := cloudClient(map[string]string{"AWS_BEARER_TOKEN_BEDROCK": token})
	client.BedrockBaseURL = server.URL
	result, err := client.ExtractBalance(context.Background(), ExtractRequest{
		SourceKind: SourceBedrock,
		Model:      model,
		RawText:    "Available Balance: $4.20",
	})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if !result.Found || result.Amount != 4.2 || result.SourceUsed != SourceBedrock || result.ModelUsed != model {
		t.Fatalf("result = %+v", result)
	}

	var payload struct {
		System []struct {
			Text string `json:"text"`
		} `json:"system"`
		Messages []struct {
			Role    string `json:"role"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"messages"`
		InferenceConfig struct {
			MaxTokens   int     `json:"maxTokens"`
			Temperature float64 `json:"temperature"`
		} `json:"inferenceConfig"`
	}
	if err := json.Unmarshal(gotBody, &payload); err != nil {
		t.Fatalf("decode body: %v (%s)", err, gotBody)
	}
	if len(payload.System) != 1 || payload.System[0].Text != extractionSystemPrompt {
		t.Fatalf("system = %+v", payload.System)
	}
	if len(payload.Messages) != 1 || payload.Messages[0].Role != "user" || len(payload.Messages[0].Content) != 1 {
		t.Fatalf("messages = %+v", payload.Messages)
	}
	if !strings.Contains(payload.Messages[0].Content[0].Text, "4.20") || !strings.Contains(payload.Messages[0].Content[0].Text, "SNIPPET") {
		t.Fatalf("user text = %q", payload.Messages[0].Content[0].Text)
	}
	if payload.InferenceConfig.MaxTokens != 200 || payload.InferenceConfig.Temperature != 0 {
		t.Fatalf("inference config = %+v", payload.InferenceConfig)
	}
}

func TestExtractBalanceBedrockErrorDoesNotLeakToken(t *testing.T) {
	const token = "bedrock-super-secret-token"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"message":"the bearer token `+token+` is not allowed"}`)
	}))
	defer server.Close()

	client := cloudClient(map[string]string{"AWS_BEARER_TOKEN_BEDROCK": token})
	client.BedrockBaseURL = server.URL
	_, err := client.ExtractBalance(context.Background(), ExtractRequest{
		SourceKind: SourceBedrock,
		Model:      "amazon.nova-micro-v1:0",
		RawText:    "Available Balance: $1.00",
	})
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("error leaked the token: %v", err)
	}
}

func TestExtractBalanceBedrockCLI(t *testing.T) {
	client := withBinary(cloudClient(nil), "aws")
	var gotArgs []string
	client.RunCLI = func(_ context.Context, _ string, args []string, _ string) (string, error) {
		gotArgs = args
		return converseAnswer, nil
	}
	result, err := client.ExtractBalance(context.Background(), ExtractRequest{
		SourceKind: SourceBedrock,
		Model:      "amazon.nova-lite-v1:0",
		RawText:    "Available Balance: $4.20",
		Cloud:      CloudConfig{BedrockRegion: "ap-southeast-2"},
	})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if result.Amount != 4.2 {
		t.Fatalf("result = %+v", result)
	}
	joined := strings.Join(gotArgs, " ")
	for _, want := range []string{"bedrock-runtime", "converse", "--region ap-southeast-2", "--model-id amazon.nova-lite-v1:0", "--inference-config", "--output json"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("args = %v, missing %q", gotArgs, want)
		}
	}
	// The system and messages are JSON documents, not bare text.
	for i, arg := range gotArgs {
		if arg == "--system" || arg == "--messages" {
			var decoded any
			if err := json.Unmarshal([]byte(gotArgs[i+1]), &decoded); err != nil {
				t.Fatalf("%s is not JSON: %v (%s)", arg, err, gotArgs[i+1])
			}
		}
	}
}

// --- vertex ---------------------------------------------------------------

func TestListModelsVertex(t *testing.T) {
	withKey := cloudClient(map[string]string{"GOOGLE_CLOUD_API_KEY": "key"})
	models, err := withKey.ListModelsWithCloud(context.Background(), SourceVertex, nil, nil, CloudConfig{})
	if err != nil {
		t.Fatalf("vertex models: %v", err)
	}
	want := []string{"gemini-2.5-flash", "gemini-2.5-flash-lite", "gemini-2.5-pro", "gemini-2.0-flash"}
	if strings.Join(modelIDs(models), " ") != strings.Join(want, " ") {
		t.Fatalf("models = %v", modelIDs(models))
	}
	if models[0].Source != SourceVertex {
		t.Fatalf("source = %q", models[0].Source)
	}

	withGcloud := withBinary(cloudClient(nil), "gcloud")
	if models, err = withGcloud.ListModelsWithCloud(context.Background(), SourceVertex, nil, nil, CloudConfig{}); err != nil || len(models) != 4 {
		t.Fatalf("gcloud models = %+v, err = %v", models, err)
	}

	if _, err = cloudClient(nil).ListModelsWithCloud(context.Background(), SourceVertex, nil, nil, CloudConfig{}); err == nil {
		t.Fatal("expected an error without a key or gcloud")
	}
}

// vertexAnswer is a Gemini generateContent answer.
const vertexAnswer = `{"candidates":[{"content":{"parts":[{"text":"{\"found\":true,\"amount\":9,\"currency\":\"USD\",\"confidence\":\"high\",\"note\":\"vertex\"}"}]}}]}`

func TestExtractBalanceVertexExpressMode(t *testing.T) {
	const apiKey = "vertex-api-key-123456"
	var gotBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != apiKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		// The key must never travel in the query string.
		if r.URL.RawQuery != "" {
			t.Errorf("query = %q", r.URL.RawQuery)
		}
		if r.URL.Path != "/v1/publishers/google/models/gemini-2.5-flash:generateContent" {
			t.Errorf("path = %q", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		gotBody, _ = io.ReadAll(r.Body)
		io.WriteString(w, vertexAnswer)
	}))
	defer server.Close()

	client := cloudClient(map[string]string{"VERTEX_API_KEY": apiKey})
	client.VertexBaseURL = server.URL
	result, err := client.ExtractBalance(context.Background(), ExtractRequest{
		SourceKind: SourceVertex,
		Model:      "gemini-2.5-flash",
		RawText:    "Available Balance: $9.00",
	})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if !result.Found || result.Amount != 9 || result.SourceUsed != SourceVertex || result.ModelUsed != "gemini-2.5-flash" {
		t.Fatalf("result = %+v", result)
	}

	var payload struct {
		SystemInstruction struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"systemInstruction"`
		Contents []struct {
			Role  string `json:"role"`
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"contents"`
		GenerationConfig struct {
			Temperature      float64 `json:"temperature"`
			MaxOutputTokens  int     `json:"maxOutputTokens"`
			ResponseMimeType string  `json:"responseMimeType"`
		} `json:"generationConfig"`
	}
	if err := json.Unmarshal(gotBody, &payload); err != nil {
		t.Fatalf("decode body: %v (%s)", err, gotBody)
	}
	if len(payload.SystemInstruction.Parts) != 1 || payload.SystemInstruction.Parts[0].Text != extractionSystemPrompt {
		t.Fatalf("system = %+v", payload.SystemInstruction)
	}
	if len(payload.Contents) != 1 || payload.Contents[0].Role != "user" || !strings.Contains(payload.Contents[0].Parts[0].Text, "9.00") {
		t.Fatalf("contents = %+v", payload.Contents)
	}
	if payload.GenerationConfig.Temperature != 0 || payload.GenerationConfig.MaxOutputTokens != 200 || payload.GenerationConfig.ResponseMimeType != "application/json" {
		t.Fatalf("generation config = %+v", payload.GenerationConfig)
	}
}

func TestExtractBalanceVertexGcloudADC(t *testing.T) {
	const token = "adc-access-token-abcdef"
	var gotAuth string
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		io.WriteString(w, vertexAnswer)
	}))
	defer server.Close()

	client := withBinary(cloudClient(map[string]string{
		"GOOGLE_CLOUD_PROJECT":  "my-project",
		"GOOGLE_CLOUD_LOCATION": "europe-west4",
	}), "gcloud")
	client.VertexBaseURL = server.URL
	var tokenCalls int
	client.RunCLI = func(_ context.Context, bin string, args []string, _ string) (string, error) {
		if bin != "/fake/gcloud" {
			t.Fatalf("bin = %q", bin)
		}
		if strings.Join(args, " ") == "auth application-default print-access-token" {
			tokenCalls++
			return token, nil
		}
		return "", errors.New("unexpected gcloud call: " + strings.Join(args, " "))
	}

	result, err := client.ExtractBalance(context.Background(), ExtractRequest{
		SourceKind: SourceVertex,
		Model:      "gemini-2.5-pro",
		RawText:    "Available Balance: $9.00",
	})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if result.Amount != 9 {
		t.Fatalf("result = %+v", result)
	}
	if tokenCalls != 1 {
		t.Fatalf("token calls = %d", tokenCalls)
	}
	if gotAuth != "Bearer "+token {
		t.Fatalf("authorization = %q", gotAuth)
	}
	wantPath := "/v1/projects/my-project/locations/europe-west4/publishers/google/models/gemini-2.5-pro:generateContent"
	if gotPath != wantPath {
		t.Fatalf("path = %q, want %q", gotPath, wantPath)
	}
}

func TestExtractBalanceVertexGcloudTokenFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, vertexAnswer)
	}))
	defer server.Close()

	client := withBinary(cloudClient(map[string]string{"GCLOUD_PROJECT": "fallback-project"}), "gcloud")
	client.VertexBaseURL = server.URL
	var calls []string
	client.RunCLI = func(_ context.Context, _ string, args []string, _ string) (string, error) {
		calls = append(calls, strings.Join(args, " "))
		switch strings.Join(args, " ") {
		case "auth application-default print-access-token":
			return "", errors.New("no application default credentials")
		case "auth print-access-token":
			return "user-token-123456", nil
		}
		return "", errors.New("unexpected")
	}
	if _, err := client.ExtractBalance(context.Background(), ExtractRequest{
		SourceKind: SourceVertex,
		Model:      "gemini-2.0-flash",
		RawText:    "Available Balance: $9.00",
	}); err != nil {
		t.Fatalf("extract: %v", err)
	}
	want := []string{"auth application-default print-access-token", "auth print-access-token"}
	if strings.Join(calls, "|") != strings.Join(want, "|") {
		t.Fatalf("calls = %v", calls)
	}
}

func TestExtractBalanceVertexProjectFromGcloud(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/projects/config-project/") {
			t.Errorf("path = %q", r.URL.Path)
		}
		io.WriteString(w, vertexAnswer)
	}))
	defer server.Close()

	client := withBinary(cloudClient(nil), "gcloud")
	client.VertexBaseURL = server.URL
	client.RunCLI = func(_ context.Context, _ string, args []string, _ string) (string, error) {
		switch strings.Join(args, " ") {
		case "auth application-default print-access-token":
			return "token-abcdef", nil
		case "config get-value project":
			return "config-project\n", nil
		}
		return "", errors.New("unexpected")
	}
	if _, err := client.ExtractBalance(context.Background(), ExtractRequest{
		SourceKind: SourceVertex,
		Model:      "gemini-2.5-flash-lite",
		RawText:    "Available Balance: $9.00",
	}); err != nil {
		t.Fatalf("extract: %v", err)
	}
}

func TestExtractBalanceVertexMissingProject(t *testing.T) {
	client := withBinary(cloudClient(nil), "gcloud")
	client.RunCLI = func(_ context.Context, _ string, args []string, _ string) (string, error) {
		switch strings.Join(args, " ") {
		case "auth application-default print-access-token":
			return "token-abcdef", nil
		case "config get-value project":
			return "(unset)\n", nil
		}
		return "", errors.New("unexpected")
	}
	_, err := client.ExtractBalance(context.Background(), ExtractRequest{
		SourceKind: SourceVertex,
		Model:      "gemini-2.5-flash",
		RawText:    "Available Balance: $9.00",
	})
	if !errors.Is(err, ErrVertexProjectRequired) {
		t.Fatalf("err = %v", err)
	}
}

func TestExtractBalanceVertexErrorDoesNotLeakSecrets(t *testing.T) {
	const apiKey = "vertex-secret-api-key-987654"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"message":"API key `+apiKey+` rejected"}}`)
	}))
	defer server.Close()

	client := cloudClient(map[string]string{"VERTEX_API_KEY": apiKey})
	client.VertexBaseURL = server.URL
	_, err := client.ExtractBalance(context.Background(), ExtractRequest{
		SourceKind: SourceVertex,
		Model:      "gemini-2.5-flash",
		RawText:    "Available Balance: $9.00",
	})
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), apiKey) {
		t.Fatalf("error leaked the API key: %v", err)
	}

	const accessToken = "vertex-access-token-987654"
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		io.WriteString(w, `{"error":"access token `+accessToken+` failed"}`)
	}))
	defer tokenServer.Close()

	gcloudClient := withBinary(cloudClient(map[string]string{"GOOGLE_CLOUD_PROJECT": "p"}), "gcloud")
	gcloudClient.VertexBaseURL = tokenServer.URL
	gcloudClient.RunCLI = func(_ context.Context, _ string, args []string, _ string) (string, error) {
		if strings.Join(args, " ") == "auth application-default print-access-token" {
			return accessToken, nil
		}
		return "", errors.New("unexpected")
	}
	_, err = gcloudClient.ExtractBalance(context.Background(), ExtractRequest{
		SourceKind: SourceVertex,
		Model:      "gemini-2.5-flash",
		RawText:    "Available Balance: $9.00",
	})
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), accessToken) {
		t.Fatalf("error leaked the access token: %v", err)
	}
}

func TestExtractRequestCloudOverridesClient(t *testing.T) {
	client := withBinary(cloudClient(nil), "aws")
	client.Cloud = CloudConfig{BedrockRegion: "eu-central-1"}
	var gotArgs []string
	client.RunCLI = func(_ context.Context, _ string, args []string, _ string) (string, error) {
		gotArgs = args
		return converseAnswer, nil
	}
	if _, err := client.ExtractBalance(context.Background(), ExtractRequest{
		SourceKind: SourceBedrock,
		Model:      "amazon.nova-micro-v1:0",
		RawText:    "Available Balance: $4.20",
		Cloud:      CloudConfig{BedrockRegion: "ap-south-1"},
	}); err != nil {
		t.Fatalf("extract: %v", err)
	}
	if !strings.Contains(strings.Join(gotArgs, " "), "--region ap-south-1") {
		t.Fatalf("args = %v", gotArgs)
	}
}
