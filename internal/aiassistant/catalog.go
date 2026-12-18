package aiassistant

// FreeProvider is one curated free-tier provider the user can point the
// assistant at with their own key. Every endpoint is OpenAI-compatible, so the
// same client code drives all of them.
type FreeProvider struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Endpoint       string   `json:"endpoint"`
	SignupURL      string   `json:"signupURL"`
	DocsURL        string   `json:"docsURL"`
	FreeQuota      string   `json:"freeQuota"`
	SuggestedModel string   `json:"suggestedModel"`
	Badge          string   `json:"badge"`
	StepsEN        []string `json:"stepsEN"`
	StepsIT        []string `json:"stepsIT"`
}

// FreeProviders returns the curated free-tier providers, in the order the UI
// shows them. The endpoints are the OpenAI-compatible bases.
func FreeProviders() []FreeProvider {
	return []FreeProvider{
		{
			ID:             "openrouter",
			Name:           "OpenRouter",
			Endpoint:       "https://openrouter.ai/api/v1",
			SignupURL:      "https://openrouter.ai/keys",
			DocsURL:        "https://openrouter.ai/docs",
			FreeQuota:      "Free models (the :free suffix) with daily request limits",
			SuggestedModel: "nvidia/nemotron-nano-9b-v2:free",
			Badge:          "Free models",
			StepsEN: []string{
				"Sign in at openrouter.ai and open Keys.",
				"Create a key and copy it once (it is shown only once).",
				"Paste it here and pick a model ending in :free.",
			},
			StepsIT: []string{
				"Accedi su openrouter.ai e apri Keys.",
				"Crea una chiave e copiala subito (viene mostrata una sola volta).",
				"Incollala qui e scegli un modello che termina con :free.",
			},
		},
		{
			ID:             "google-ai-studio",
			Name:           "Google AI Studio (Gemini)",
			Endpoint:       "https://generativelanguage.googleapis.com/v1beta/openai",
			SignupURL:      "https://aistudio.google.com/apikey",
			DocsURL:        "https://ai.google.dev/gemini-api/docs",
			FreeQuota:      "Free tier with per-minute and per-day request limits",
			SuggestedModel: "gemini-2.5-flash",
			Badge:          "Free tier",
			StepsEN: []string{
				"Open aistudio.google.com/apikey with your Google account.",
				"Create an API key and copy it.",
				"Paste it here; the OpenAI-compatible endpoint is already set.",
			},
			StepsIT: []string{
				"Apri aistudio.google.com/apikey con il tuo account Google.",
				"Crea una chiave API e copiala.",
				"Incollala qui; l'endpoint compatibile OpenAI è già impostato.",
			},
		},
		{
			ID:             "groq",
			Name:           "Groq",
			Endpoint:       "https://api.groq.com/openai/v1",
			SignupURL:      "https://console.groq.com/keys",
			DocsURL:        "https://console.groq.com/docs",
			FreeQuota:      "Free tier with generous rate limits and very fast answers",
			SuggestedModel: "llama-3.3-70b-versatile",
			Badge:          "Fast",
			StepsEN: []string{
				"Sign in at console.groq.com.",
				"Open API Keys and create a key.",
				"Paste it here and pick a model.",
			},
			StepsIT: []string{
				"Accedi su console.groq.com.",
				"Apri API Keys e crea una chiave.",
				"Incollala qui e scegli un modello.",
			},
		},
		{
			ID:             "cerebras",
			Name:           "Cerebras",
			Endpoint:       "https://api.cerebras.ai/v1",
			SignupURL:      "https://cloud.cerebras.ai",
			DocsURL:        "https://inference-docs.cerebras.ai",
			FreeQuota:      "Free tier with daily token limits",
			SuggestedModel: "llama-3.3-70b",
			Badge:          "Free tier",
			StepsEN: []string{
				"Sign in at cloud.cerebras.ai.",
				"Create an API key in the dashboard.",
				"Paste it here and pick a model.",
			},
			StepsIT: []string{
				"Accedi su cloud.cerebras.ai.",
				"Crea una chiave API dalla dashboard.",
				"Incollala qui e scegli un modello.",
			},
		},
		{
			ID:             "mistral",
			Name:           "Mistral Free Tier",
			Endpoint:       "https://api.mistral.ai/v1",
			SignupURL:      "https://console.mistral.ai/api-keys",
			DocsURL:        "https://docs.mistral.ai",
			FreeQuota:      "Free experiment tier with rate limits",
			SuggestedModel: "mistral-small-latest",
			Badge:          "Free tier",
			StepsEN: []string{
				"Sign in at console.mistral.ai.",
				"Open API Keys and create a key.",
				"Paste it here and pick a model.",
			},
			StepsIT: []string{
				"Accedi su console.mistral.ai.",
				"Apri API Keys e crea una chiave.",
				"Incollala qui e scegli un modello.",
			},
		},
		{
			ID:             "nvidia-nim",
			Name:           "NVIDIA NIM",
			Endpoint:       "https://integrate.api.nvidia.com/v1",
			SignupURL:      "https://build.nvidia.com",
			DocsURL:        "https://docs.api.nvidia.com",
			FreeQuota:      "Free developer credits across the hosted models",
			SuggestedModel: "nvidia/nemotron-3-nano-30b-a3b",
			Badge:          "Free credits",
			StepsEN: []string{
				"Sign in at build.nvidia.com.",
				"Pick a model and generate an API key.",
				"Paste it here and pick the same model.",
			},
			StepsIT: []string{
				"Accedi su build.nvidia.com.",
				"Scegli un modello e genera una chiave API.",
				"Incollala qui e scegli lo stesso modello.",
			},
		},
	}
}
