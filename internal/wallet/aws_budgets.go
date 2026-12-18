package wallet

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// ErrAWSBudgetUnavailable means the AWS CLI is missing, has no usable
// credentials, or the account has no COST budget to read.
var ErrAWSBudgetUnavailable = errors.New("wallet: no AWS budget available")

// ErrGCPCreditsPasteNeeded means Google Cloud Billing does not expose
// promotional/trial Credits via CLI or REST API, so the user updates the
// balance by pasting the Billing -> Credits table.
var ErrGCPCreditsPasteNeeded = errors.New("wallet: paste Google Cloud Billing Credits")

// awsCLIRunner runs the AWS CLI with args and returns its stdout. It is
// injectable so tests never need a real aws binary or credentials.
type awsCLIRunner func(ctx context.Context, args ...string) ([]byte, error)

// awsRunCLI is the runner probeAWSBudgets uses; tests swap it out.
var awsRunCLI awsCLIRunner = defaultAWSCLIRunner

// awsNow is the clock the Billing probe reads; tests pin it.
var awsNow = time.Now

// The Billing API lives in us-east-1 only, and get-credits rejects a start
// date more than a year in the past, so the probe asks for the last 360 days.
const (
	awsBillingRegion       = "us-east-1"
	awsCreditsLookbackDays = -360
)

// awsCLITimeout caps every AWS CLI call so a hung CLI cannot hold the settings
// row hostage.
const awsCLITimeout = 5 * time.Second

// defaultAWSCLIRunner runs the local aws binary with a per-call timeout. Only
// stdout is returned: stderr can echo credentials and must never surface.
func defaultAWSCLIRunner(ctx context.Context, args ...string) ([]byte, error) {
	path, err := exec.LookPath("aws")
	if err != nil {
		return nil, ErrAWSBudgetUnavailable
	}
	callCtx, cancel := context.WithTimeout(ctx, awsCLITimeout)
	defer cancel()
	// cmd.Stderr stays nil, so exec discards it instead of capturing it.
	stdout, err := exec.CommandContext(callCtx, path, args...).Output()
	if err != nil {
		return nil, err
	}
	return stdout, nil
}

// isAWSEndpointHost reports whether host belongs to AWS (amazonaws.com or any
// subdomain of it), case-insensitively. A trailing dot is a valid FQDN form.
func isAWSEndpointHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	return host == "amazonaws.com" || strings.HasSuffix(host, ".amazonaws.com")
}

// isGCPEndpointHost reports whether host belongs to Google Cloud (console or
// API endpoints such as console.cloud.google.com or aiplatform.googleapis.com).
func isGCPEndpointHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	return host == "cloud.google.com" ||
		strings.HasSuffix(host, ".cloud.google.com") ||
		host == "googleapis.com" ||
		strings.HasSuffix(host, ".googleapis.com")
}

// IsCloudBillingEndpoint reports whether endpoint is an AWS or Google Cloud
// billing/CLI host that can live in the wallet without a static API key.
func IsCloudBillingEndpoint(endpoint string) bool {
	normalized := NormalizeEndpoint(endpoint)
	if normalized == "" {
		return false
	}
	rest := normalized
	if idx := strings.Index(rest, "://"); idx >= 0 {
		rest = rest[idx+3:]
	}
	if idx := strings.IndexAny(rest, "/?#"); idx >= 0 {
		rest = rest[:idx]
	}
	if idx := strings.LastIndex(rest, ":"); idx >= 0 {
		rest = rest[:idx]
	}
	return isAWSEndpointHost(rest) || isGCPEndpointHost(rest)
}

// awsAmount is a Budgets money value. The API sends it as a string
// ("100.0"), but a plain JSON number is accepted too.
type awsAmount string

func (a *awsAmount) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*a = ""
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		*a = awsAmount(text)
		return nil
	}
	var number json.Number
	if err := json.Unmarshal(data, &number); err != nil {
		return err
	}
	*a = awsAmount(number.String())
	return nil
}

// awsBudget mirrors the subset of a Budgets API entry this probe reads.
type awsBudget struct {
	BudgetName  string `json:"BudgetName"`
	BudgetType  string `json:"BudgetType"`
	BudgetLimit struct {
		Amount awsAmount `json:"Amount"`
		Unit   string    `json:"Unit"`
	} `json:"BudgetLimit"`
	CalculatedSpend struct {
		ActualSpend struct {
			Amount awsAmount `json:"Amount"`
			Unit   string    `json:"Unit"`
		} `json:"ActualSpend"`
	} `json:"CalculatedSpend"`
}

// awsBudgetLimit parses a budget limit; ok is false when it is not a usable
// positive number.
func awsBudgetLimit(budget awsBudget) (float64, bool) {
	limit, err := strconv.ParseFloat(strings.TrimSpace(string(budget.BudgetLimit.Amount)), 64)
	if err != nil || limit <= 0 {
		return 0, false
	}
	return limit, true
}

// awsBudgetActual parses the spent amount, treating a missing ActualSpend as
// zero spent.
func awsBudgetActual(budget awsBudget) float64 {
	text := strings.TrimSpace(string(budget.CalculatedSpend.ActualSpend.Amount))
	if text == "" {
		return 0
	}
	actual, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0
	}
	return actual
}

// awsContainsWord reports whether name has word as a standalone token, so
// "ai" matches "AI Budget" but not "Maintenance".
func awsContainsWord(name, word string) bool {
	tokens := strings.FieldsFunc(name, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
	})
	for _, token := range tokens {
		if strings.EqualFold(token, word) {
			return true
		}
	}
	return false
}

// awsBudgetNameMatches reports whether a budget name looks like it tracks LLM
// spend. "bedrock" and "claude" match as substrings ("Bedrock-Prod" hints at
// the service even with a prefix); "llm" and "ai" must be whole words.
func awsBudgetNameMatches(name, keyword string) bool {
	lower := strings.ToLower(name)
	switch keyword {
	case "bedrock", "claude":
		return strings.Contains(lower, keyword)
	default:
		return awsContainsWord(lower, keyword)
	}
}

// selectAWSBudget picks the budget to report: a COST budget with a positive
// limit, preferring one named after an LLM service, else the first COST one.
func selectAWSBudget(budgets []awsBudget) (awsBudget, bool) {
	costBudgets := make([]awsBudget, 0, len(budgets))
	for _, budget := range budgets {
		if !strings.EqualFold(strings.TrimSpace(budget.BudgetType), "COST") {
			continue
		}
		if _, ok := awsBudgetLimit(budget); !ok {
			continue
		}
		costBudgets = append(costBudgets, budget)
	}
	if len(costBudgets) == 0 {
		return awsBudget{}, false
	}
	for _, keyword := range []string{"bedrock", "claude", "llm", "ai"} {
		for _, budget := range costBudgets {
			if awsBudgetNameMatches(budget.BudgetName, keyword) {
				return budget, true
			}
		}
	}
	return costBudgets[0], true
}

// isAWSAccountID checks the STS account id is exactly 12 ASCII digits.
func isAWSAccountID(account string) bool {
	if len(account) != 12 {
		return false
	}
	for i := 0; i < len(account); i++ {
		if account[i] < '0' || account[i] > '9' {
			return false
		}
	}
	return true
}

// awsMoney is one Billing money value, e.g.
// {"currencyCode":"USD","currencyAmount":"20.00"}.
type awsMoney struct {
	CurrencyCode   string    `json:"currencyCode"`
	CurrencyAmount awsAmount `json:"currencyAmount"`
}

// amount parses the money value; ok is false when it is missing or not a
// number.
func (m awsMoney) amount() (float64, bool) {
	text := strings.TrimSpace(string(m.CurrencyAmount))
	if text == "" {
		return 0, false
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0, false
	}
	return value, true
}

// awsCredit mirrors the subset of a Billing get-credits entry this probe reads.
type awsCredit struct {
	CreditID        string   `json:"creditId"`
	AccountID       string   `json:"accountId"`
	CreditType      string   `json:"creditType"`
	InitialAmount   awsMoney `json:"initialAmount"`
	RemainingAmount awsMoney `json:"remainingAmount"`
	EstimatedAmount awsMoney `json:"estimatedAmount"`
	Description     string   `json:"description"`
	CreditStatus    string   `json:"creditStatus"`
}

// awsCreditInactive reports whether a credit status says the credit can no
// longer be spent. Matching is substring-based so statuses such as
// "PARTIALLY_EXHAUSTED" or "CANCELLED" are caught too.
func awsCreditInactive(status string) bool {
	lower := strings.ToLower(strings.TrimSpace(status))
	for _, marker := range []string{
		"inactive", "expired", "exhausted", "depleted",
		"canceled", "cancelled", "void", "disabled", "revoked",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// awsCreditValue picks the amount to report for one credit: estimatedAmount
// (refreshed about every 24h) when it is present and positive, else
// remainingAmount. The matching currency code travels with the chosen amount.
func awsCreditValue(credit awsCredit) (float64, string) {
	if value, ok := credit.EstimatedAmount.amount(); ok && value > 0 {
		return value, credit.EstimatedAmount.CurrencyCode
	}
	value, _ := credit.RemainingAmount.amount()
	return value, credit.RemainingAmount.CurrencyCode
}

// sumAWSCredits totals the active credits in the dominant currency (the one
// with the largest sum). ok is false when no active credit has a positive
// amount, which is the signal to fall back to Budgets.
func sumAWSCredits(credits []awsCredit) (float64, string, bool) {
	totals := make(map[string]float64, len(credits))
	order := make([]string, 0, len(credits))
	for _, credit := range credits {
		if awsCreditInactive(credit.CreditStatus) {
			continue
		}
		value, currency := awsCreditValue(credit)
		if value <= 0 {
			continue
		}
		currency = strings.ToUpper(strings.TrimSpace(currency))
		if currency == "" {
			currency = "USD"
		}
		if _, seen := totals[currency]; !seen {
			order = append(order, currency)
		}
		totals[currency] += value
	}
	if len(order) == 0 {
		return 0, "", false
	}
	dominant := order[0]
	for _, currency := range order {
		if totals[currency] > totals[dominant] {
			dominant = currency
		}
	}
	return math.Round(totals[dominant]*100) / 100, dominant, true
}

// probeAWSCredits reads the remaining promotional/commitment credits from the
// AWS Billing API. GetCredits is free, but needs the billing:GetCredits IAM
// permission and an AWS CLI that ships the billing command; every failure
// (older CLI, missing permission, no active credit) is reported as
// ErrAWSBudgetUnavailable so the caller can fall back to Budgets.
func probeAWSCredits(ctx context.Context, accountID string) (Balance, error) {
	startDate := awsNow().AddDate(0, 0, awsCreditsLookbackDays).Unix()
	creditsOut, err := awsRunCLI(ctx, "billing", "get-credits",
		"--region", awsBillingRegion,
		"--account-id", accountID,
		"--start-date", strconv.FormatInt(startDate, 10),
		"--output", "json")
	if err != nil {
		return Balance{}, ErrAWSBudgetUnavailable
	}
	var document struct {
		Credits []awsCredit `json:"credits"`
	}
	if err := json.Unmarshal(creditsOut, &document); err != nil {
		return Balance{}, ErrAWSBudgetUnavailable
	}
	total, currency, ok := sumAWSCredits(document.Credits)
	if !ok {
		return Balance{}, ErrAWSBudgetUnavailable
	}
	return reading(total, currency, "aws-credits"), nil
}

// probeAWSBudgets reads the remaining budget from AWS Budgets using the local
// AWS CLI. Budgets' DescribeBudgets is a free API; Cost Explorer is never
// called because it bills per request. The secret is unused: the CLI carries
// its own credential chain.
//
// remaining = limit - actual spend, and is negative when the account is over
// budget.
func probeAWSBudgets(ctx context.Context, _ string) (Balance, error) {
	identityOut, err := awsRunCLI(ctx, "sts", "get-caller-identity", "--output", "json")
	if err != nil {
		return Balance{}, ErrAWSBudgetUnavailable
	}
	var identity struct {
		Account string `json:"Account"`
	}
	if err := json.Unmarshal(identityOut, &identity); err != nil || !isAWSAccountID(identity.Account) {
		return Balance{}, ErrAWSBudgetUnavailable
	}

	// Billing credits first: they are the real remaining promotional balance
	// and include Bedrock spend. An older CLI, a missing billing:GetCredits
	// permission or an account with no active credit falls through to Budgets.
	if balance, err := probeAWSCredits(ctx, identity.Account); err == nil {
		return balance, nil
	}

	budgetsOut, err := awsRunCLI(ctx, "budgets", "describe-budgets", "--account-id", identity.Account, "--output", "json")
	if err != nil {
		return Balance{}, ErrAWSBudgetUnavailable
	}
	var document struct {
		Budgets []awsBudget `json:"Budgets"`
	}
	if err := json.Unmarshal(budgetsOut, &document); err != nil {
		return Balance{}, ErrAWSBudgetUnavailable
	}

	budget, ok := selectAWSBudget(document.Budgets)
	if !ok {
		return Balance{}, ErrAWSBudgetUnavailable
	}
	limit, ok := awsBudgetLimit(budget)
	if !ok {
		return Balance{}, ErrAWSBudgetUnavailable
	}
	actual := awsBudgetActual(budget)

	currency := strings.TrimSpace(budget.BudgetLimit.Unit)
	if currency == "" {
		currency = "USD"
	}
	return reading(limit-actual, currency, "aws-budgets"), nil
}
