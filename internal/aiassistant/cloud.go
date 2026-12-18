package aiassistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

// CloudConfig is the AWS/Google settings shared by the Bedrock and Vertex AI
// backends. Every empty field falls back to an environment variable.
type CloudConfig struct {
	BedrockRegion  string
	VertexProject  string
	VertexLocation string
}

const (
	// bedrockTokenEnv is AWS's Bedrock bearer token, the HTTP-only credential.
	bedrockTokenEnv = "AWS_BEARER_TOKEN_BEDROCK"
	// bedrockDefaultRegion is where Bedrock lives when nothing says otherwise.
	bedrockDefaultRegion = "us-east-1"
	// bedrockModelsTimeout bounds the `aws bedrock list-foundation-models` call.
	bedrockModelsTimeout = 4 * time.Second
	// vertexDefaultLocation is Vertex AI's conventional default region.
	vertexDefaultLocation = "us-central1"
	// vertexConfigTimeout bounds `gcloud config get-value project`.
	vertexConfigTimeout = 3 * time.Second
	// vertexTokenTimeout bounds one gcloud access-token call.
	vertexTokenTimeout = 5 * time.Second
)

// safeCloudSegment accepts a region, location or project-ish segment before it
// is pasted into a host name or URL path.
var safeCloudSegment = regexp.MustCompile(`^[a-z0-9-]{2,32}$`)

// ErrVertexProjectRequired means gcloud is authenticated but no project is set.
var ErrVertexProjectRequired = errors.New("aiassistant: a Google Cloud project is required for Vertex AI")

// cloudConfig returns the client's configured cloud settings, nil-safe.
func (c *Client) cloudConfig() CloudConfig {
	if c == nil {
		return CloudConfig{}
	}
	return c.Cloud
}

// getenv reads the environment through the injected reader when present.
func (c *Client) getenv(name string) string {
	if c != nil && c.Getenv != nil {
		return c.Getenv(name)
	}
	return os.Getenv(name)
}

// envValue is the trimmed, first non-empty value of the named variables.
func (c *Client) envValue(names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(c.getenv(name)); value != "" {
			return value
		}
	}
	return ""
}

// --- AWS Bedrock ----------------------------------------------------------

// bedrockRegion resolves the region: explicit config, then the client's, then
// AWS_REGION, AWS_DEFAULT_REGION and finally us-east-1. An unsafe value falls
// back to us-east-1 rather than reaching a host name.
func (c *Client) bedrockRegion(cloud CloudConfig) string {
	candidates := []string{
		cloud.BedrockRegion,
		c.cloudConfig().BedrockRegion,
		c.getenv("AWS_REGION"),
		c.getenv("AWS_DEFAULT_REGION"),
	}
	for _, candidate := range candidates {
		region := strings.TrimSpace(candidate)
		if region == "" {
			continue
		}
		if !safeCloudSegment.MatchString(region) {
			return bedrockDefaultRegion
		}
		return region
	}
	return bedrockDefaultRegion
}

// bedrockToken is the Bedrock bearer token, or empty.
func (c *Client) bedrockToken() string {
	return strings.TrimSpace(c.getenv(bedrockTokenEnv))
}

// bedrockControlBase is the Bedrock control-plane host.
func (c *Client) bedrockControlBase(region string) string {
	if c != nil && strings.TrimSpace(c.BedrockBaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(c.BedrockBaseURL), "/")
	}
	return "https://bedrock." + region + ".amazonaws.com"
}

// bedrockRuntimeBase is the Bedrock runtime host.
func (c *Client) bedrockRuntimeBase(region string) string {
	if c != nil && strings.TrimSpace(c.BedrockBaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(c.BedrockBaseURL), "/")
	}
	return "https://bedrock-runtime." + region + ".amazonaws.com"
}

// bedrockSourceInfo describes the Bedrock backend for discovery.
func (c *Client) bedrockSourceInfo(cloud CloudConfig) SourceInfo {
	region := c.bedrockRegion(cloud)
	info := SourceInfo{Kind: SourceBedrock, Label: "AWS Bedrock"}
	switch {
	case c.bedrockToken() != "":
		info.Available = true
		info.Detail = "Bearer token · " + region
	default:
		if _, err := c.resolveBinary("aws"); err == nil {
			info.Available = true
			info.Detail = "AWS CLI · " + region
		} else {
			info.Detail = "aws CLI / " + bedrockTokenEnv
		}
	}
	return info
}

// listBedrockModels lists Bedrock text models over HTTP when a bearer token is
// set, else through the aws CLI, and always falls back to the curated catalog.
func (c *Client) listBedrockModels(ctx context.Context, cloud CloudConfig) ([]ModelInfo, error) {
	region := c.bedrockRegion(cloud)
	if token := c.bedrockToken(); token != "" {
		if models := c.bedrockModelsHTTP(ctx, region, token); len(models) > 0 {
			return models, nil
		}
		return curatedBedrockModels(), nil
	}
	if _, err := c.resolveBinary("aws"); err == nil {
		if models := c.bedrockModelsCLI(ctx, region); len(models) > 0 {
			return models, nil
		}
	}
	return curatedBedrockModels(), nil
}

func (c *Client) bedrockModelsHTTP(ctx context.Context, region, token string) []ModelInfo {
	address := c.bedrockControlBase(region) + "/foundation-models?byOutputModality=TEXT"
	raw, status, err := c.getJSON(ctx, address, map[string]string{"Authorization": "Bearer " + token})
	if err != nil || status < 200 || status >= 300 {
		return nil
	}
	return parseBedrockModels(raw)
}

func (c *Client) bedrockModelsCLI(ctx context.Context, region string) []ModelInfo {
	output, err := c.runCLI(ctx, bedrockModelsTimeout, "aws", []string{
		"bedrock", "list-foundation-models",
		"--region", region,
		"--by-output-modality", "TEXT",
		"--output", "json",
	}, "")
	if err != nil {
		return nil
	}
	return parseBedrockModels([]byte(output))
}

// bedrockModelSummary is the Bedrock foundation-model shape.
type bedrockModelSummary struct {
	ModelID   string `json:"modelId"`
	ModelName string `json:"modelName"`
}

func parseBedrockModels(raw []byte) []ModelInfo {
	var document struct {
		ModelSummaries []bedrockModelSummary `json:"modelSummaries"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil
	}
	seen := make(map[string]struct{}, len(document.ModelSummaries))
	models := make([]ModelInfo, 0, len(document.ModelSummaries))
	for _, summary := range document.ModelSummaries {
		id := strings.TrimSpace(summary.ModelID)
		if id == "" {
			continue
		}
		if _, duplicate := seen[id]; duplicate {
			continue
		}
		seen[id] = struct{}{}
		name := strings.TrimSpace(summary.ModelName)
		if name == "" {
			name = id
		}
		models = append(models, ModelInfo{ID: id, Name: name, Source: SourceBedrock})
		if len(models) == maxModels {
			break
		}
	}
	return models
}

// curatedBedrockModels are Converse-capable models used when no catalog is
// reachable. The cross-region inference profiles are the ones that just work.
func curatedBedrockModels() []ModelInfo {
	return []ModelInfo{
		{ID: "us.anthropic.claude-haiku-4-5-20251001-v1:0", Name: "Claude Haiku 4.5", Source: SourceBedrock},
		{ID: "us.anthropic.claude-sonnet-4-5-20250929-v1:0", Name: "Claude Sonnet 4.5", Source: SourceBedrock},
		{ID: "amazon.nova-micro-v1:0", Name: "Amazon Nova Micro", Source: SourceBedrock},
		{ID: "amazon.nova-lite-v1:0", Name: "Amazon Nova Lite", Source: SourceBedrock},
		{ID: "meta.llama3-3-70b-instruct-v1:0", Name: "Llama 3.3 70B", Source: SourceBedrock},
	}
}

// bedrockChat asks Bedrock's Converse API for the extraction answer.
func (c *Client) bedrockChat(ctx context.Context, cloud CloudConfig, model, snippet string) (string, error) {
	region := c.bedrockRegion(cloud)
	userMessage := fmt.Sprintf(extractionUserTemplate, snippet)

	if token := c.bedrockToken(); token != "" {
		body, err := json.Marshal(map[string]any{
			"system": []map[string]string{{"text": extractionSystemPrompt}},
			"messages": []map[string]any{{
				"role":    "user",
				"content": []map[string]string{{"text": userMessage}},
			}},
			"inferenceConfig": map[string]any{"maxTokens": 200, "temperature": 0},
		})
		if err != nil {
			return "", err
		}
		address := c.bedrockRuntimeBase(region) + "/model/" + url.PathEscape(model) + "/converse"
		raw, status, err := c.postJSON(ctx, address, map[string]string{"Authorization": "Bearer " + token}, body)
		if err != nil {
			return "", fmt.Errorf("aiassistant: bedrock did not answer: %w", err)
		}
		if status < 200 || status >= 300 {
			return "", fmt.Errorf("aiassistant: bedrock answered %d%s", status, errorDetail(raw, token))
		}
		answer := parseBedrockConverse(raw)
		if answer == "" {
			return "", ErrEmptyResponse
		}
		return answer, nil
	}

	systemJSON, err := json.Marshal([]map[string]string{{"text": extractionSystemPrompt}})
	if err != nil {
		return "", err
	}
	messagesJSON, err := json.Marshal([]map[string]any{{
		"role":    "user",
		"content": []map[string]string{{"text": userMessage}},
	}})
	if err != nil {
		return "", err
	}
	output, err := c.runCLI(ctx, cliExtractTimeout, "aws", []string{
		"bedrock-runtime", "converse",
		"--region", region,
		"--model-id", model,
		"--system", string(systemJSON),
		"--messages", string(messagesJSON),
		"--inference-config", `{"maxTokens":200,"temperature":0}`,
		"--output", "json",
	}, "")
	if err != nil {
		return "", err
	}
	answer := parseBedrockConverse([]byte(output))
	if answer == "" {
		return "", ErrEmptyResponse
	}
	return answer, nil
}

// parseBedrockConverse joins the text blocks of a Converse answer.
func parseBedrockConverse(raw []byte) string {
	var document struct {
		Output struct {
			Message struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"message"`
		} `json:"output"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return ""
	}
	parts := make([]string, 0, len(document.Output.Message.Content))
	for _, block := range document.Output.Message.Content {
		if text := strings.TrimSpace(block.Text); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

// --- Google Vertex AI -----------------------------------------------------

// vertexLocation resolves the location: explicit config, then the client's,
// then GOOGLE_CLOUD_LOCATION, VERTEX_LOCATION and us-central1.
func (c *Client) vertexLocation(cloud CloudConfig) string {
	candidates := []string{
		cloud.VertexLocation,
		c.cloudConfig().VertexLocation,
		c.getenv("GOOGLE_CLOUD_LOCATION"),
		c.getenv("VERTEX_LOCATION"),
	}
	for _, candidate := range candidates {
		location := strings.TrimSpace(candidate)
		if location == "" {
			continue
		}
		if !safeCloudSegment.MatchString(location) {
			return vertexDefaultLocation
		}
		return location
	}
	return vertexDefaultLocation
}

// vertexProject resolves the project from config and the environment only.
func (c *Client) vertexProject(cloud CloudConfig) string {
	for _, candidate := range []string{
		cloud.VertexProject,
		c.cloudConfig().VertexProject,
		c.getenv("GOOGLE_CLOUD_PROJECT"),
		c.getenv("GCLOUD_PROJECT"),
		c.getenv("GOOGLE_CLOUD_QUOTA_PROJECT"),
	} {
		if project := strings.TrimSpace(candidate); project != "" {
			return project
		}
	}
	return ""
}

// vertexAPIKey is the Express Mode key, or empty.
func (c *Client) vertexAPIKey() string {
	return c.envValue("VERTEX_API_KEY", "GOOGLE_CLOUD_API_KEY")
}

// vertexSourceInfo describes the Vertex AI backend for discovery.
func (c *Client) vertexSourceInfo(cloud CloudConfig) SourceInfo {
	location := c.vertexLocation(cloud)
	info := SourceInfo{Kind: SourceVertex, Label: "Google Vertex AI"}
	if c.vertexAPIKey() != "" {
		info.Available = true
		info.Detail = "API key · " + location
		return info
	}
	if _, err := c.resolveBinary("gcloud"); err != nil {
		info.Detail = "gcloud CLI / VERTEX_API_KEY"
		return info
	}
	info.Available = true
	if project := c.vertexProject(cloud); project != "" {
		info.Detail = "gcloud · " + project + " · " + location
	} else {
		info.Detail = "gcloud · " + location
	}
	return info
}

// listVertexModels returns the curated Gemini catalog once a credential path
// exists.
func (c *Client) listVertexModels(ctx context.Context, cloud CloudConfig) ([]ModelInfo, error) {
	if c.vertexAPIKey() == "" {
		if _, err := c.resolveBinary("gcloud"); err != nil {
			return nil, fmt.Errorf("aiassistant: Vertex AI needs VERTEX_API_KEY or the gcloud CLI: %w", err)
		}
	}
	return curatedVertexModels(), nil
}

// curatedVertexModels are the Gemini models Vertex AI serves.
func curatedVertexModels() []ModelInfo {
	return []ModelInfo{
		{ID: "gemini-2.5-flash", Name: "Gemini 2.5 Flash", Source: SourceVertex},
		{ID: "gemini-2.5-flash-lite", Name: "Gemini 2.5 Flash-Lite", Source: SourceVertex},
		{ID: "gemini-2.5-pro", Name: "Gemini 2.5 Pro", Source: SourceVertex},
		{ID: "gemini-2.0-flash", Name: "Gemini 2.0 Flash", Source: SourceVertex},
	}
}

// vertexExpressBase is the host used with an API key.
func (c *Client) vertexExpressBase() string {
	if c != nil && strings.TrimSpace(c.VertexBaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(c.VertexBaseURL), "/")
	}
	return "https://aiplatform.googleapis.com"
}

// vertexBaseURL is the host used with a gcloud access token: regional unless
// the location is "global".
func (c *Client) vertexBaseURL(location string) string {
	if c != nil && strings.TrimSpace(c.VertexBaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(c.VertexBaseURL), "/")
	}
	if location == "global" {
		return "https://aiplatform.googleapis.com"
	}
	return "https://" + location + "-aiplatform.googleapis.com"
}

// vertexChat asks Vertex AI's generateContent for the extraction answer.
func (c *Client) vertexChat(ctx context.Context, cloud CloudConfig, model, snippet string) (string, error) {
	location := c.vertexLocation(cloud)
	body, err := json.Marshal(map[string]any{
		"systemInstruction": map[string]any{
			"parts": []map[string]string{{"text": extractionSystemPrompt}},
		},
		"contents": []map[string]any{{
			"role":  "user",
			"parts": []map[string]string{{"text": fmt.Sprintf(extractionUserTemplate, snippet)}},
		}},
		"generationConfig": map[string]any{
			"temperature":      0,
			"maxOutputTokens":  200,
			"responseMimeType": "application/json",
		},
	})
	if err != nil {
		return "", err
	}

	if apiKey := c.vertexAPIKey(); apiKey != "" {
		address := c.vertexExpressBase() + "/v1/publishers/google/models/" + url.PathEscape(model) + ":generateContent"
		raw, status, err := c.postJSON(ctx, address, map[string]string{"x-goog-api-key": apiKey}, body)
		if err != nil {
			return "", fmt.Errorf("aiassistant: Vertex AI did not answer: %w", err)
		}
		if status < 200 || status >= 300 {
			return "", fmt.Errorf("aiassistant: Vertex AI answered %d%s", status, errorDetail(raw, apiKey))
		}
		answer := parseVertexCandidates(raw)
		if answer == "" {
			return "", ErrEmptyResponse
		}
		return answer, nil
	}

	accessToken, err := c.vertexAccessToken(ctx)
	if err != nil {
		return "", err
	}
	project := c.vertexProject(cloud)
	if project == "" {
		project = c.gcloudProject(ctx)
	}
	if project == "" {
		return "", ErrVertexProjectRequired
	}
	address := c.vertexBaseURL(location) +
		"/v1/projects/" + url.PathEscape(project) +
		"/locations/" + url.PathEscape(location) +
		"/publishers/google/models/" + url.PathEscape(model) + ":generateContent"
	raw, status, err := c.postJSON(ctx, address, map[string]string{"Authorization": "Bearer " + accessToken}, body)
	if err != nil {
		return "", fmt.Errorf("aiassistant: Vertex AI did not answer: %w", err)
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("aiassistant: Vertex AI answered %d%s", status, errorDetail(raw, accessToken))
	}
	answer := parseVertexCandidates(raw)
	if answer == "" {
		return "", ErrEmptyResponse
	}
	return answer, nil
}

// vertexAccessToken prefers application-default credentials and falls back to
// the user's own gcloud login.
func (c *Client) vertexAccessToken(ctx context.Context) (string, error) {
	output, firstErr := c.runCLI(ctx, vertexTokenTimeout, "gcloud", []string{"auth", "application-default", "print-access-token"}, "")
	if firstErr == nil {
		if token := strings.TrimSpace(output); token != "" {
			return token, nil
		}
	}
	output, err := c.runCLI(ctx, vertexTokenTimeout, "gcloud", []string{"auth", "print-access-token"}, "")
	if err != nil {
		if firstErr != nil {
			return "", firstErr
		}
		return "", err
	}
	token := strings.TrimSpace(output)
	if token == "" {
		return "", errors.New("aiassistant: gcloud returned no access token")
	}
	return token, nil
}

// gcloudProject asks gcloud which project is active, ignoring "(unset)".
func (c *Client) gcloudProject(ctx context.Context) string {
	output, err := c.runCLI(ctx, vertexConfigTimeout, "gcloud", []string{"config", "get-value", "project"}, "")
	if err != nil {
		return ""
	}
	project := strings.TrimSpace(output)
	if project == "" || strings.EqualFold(project, "(unset)") {
		return ""
	}
	return project
}

// parseVertexCandidates joins the text parts of the first candidate.
func parseVertexCandidates(raw []byte) string {
	var document struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(raw, &document); err != nil || len(document.Candidates) == 0 {
		return ""
	}
	parts := make([]string, 0, len(document.Candidates[0].Content.Parts))
	for _, part := range document.Candidates[0].Content.Parts {
		if text := strings.TrimSpace(part.Text); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

// --- shared HTTP ----------------------------------------------------------

// postJSON performs one POST and returns the body plus the status code.
func (c *Client) postJSON(ctx context.Context, address string, headers map[string]string, body []byte) ([]byte, int, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", aiUserAgent)
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response, err := c.httpClient().Do(request)
	if err != nil {
		return nil, 0, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, response.StatusCode, err
	}
	return raw, response.StatusCode, nil
}
