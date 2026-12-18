package wallet

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

// withAWSRunner swaps the CLI runner for one test and restores it afterwards.
func withAWSRunner(t *testing.T, runner awsCLIRunner) {
	t.Helper()
	previous := awsRunCLI
	awsRunCLI = runner
	t.Cleanup(func() { awsRunCLI = previous })
}

// fakeAWS answers the CLI calls the probe makes and fails the test on any
// other call, which also proves Cost Explorer is never invoked. The Billing
// call errors by default, like an AWS CLI without the billing command, so
// every test exercises the Budgets fallback unless it injects credits.
func fakeAWS(t *testing.T, account, budgetsJSON string) awsCLIRunner {
	t.Helper()
	return fakeAWSWithBilling(t, account, "", errors.New("Invalid choice: billing"), budgetsJSON)
}

// fakeAWSWithBilling answers sts, the Billing get-credits call and Budgets.
// billingErr non-nil makes get-credits fail; billingJSON is its stdout
// otherwise.
func fakeAWSWithBilling(t *testing.T, account, billingJSON string, billingErr error, budgetsJSON string) awsCLIRunner {
	t.Helper()
	return func(ctx context.Context, args ...string) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		joined := strings.Join(args, " ")
		switch {
		case strings.HasPrefix(joined, "sts get-caller-identity"):
			if !strings.Contains(joined, "--output json") {
				t.Errorf("sts call = %q, want --output json", joined)
			}
			return []byte(`{"Account":"` + account + `","UserId":"AIDAEXAMPLE","Arn":"arn:aws:iam::` + account + `:user/test"}`), nil
		case strings.HasPrefix(joined, "billing get-credits"):
			if billingErr != nil {
				return nil, billingErr
			}
			return []byte(billingJSON), nil
		case strings.HasPrefix(joined, "budgets describe-budgets"):
			if !strings.Contains(joined, "--account-id "+account) {
				t.Errorf("budgets call = %q, want --account-id %s", joined, account)
			}
			if !strings.Contains(joined, "--output json") {
				t.Errorf("budgets call = %q, want --output json", joined)
			}
			return []byte(budgetsJSON), nil
		default:
			t.Errorf("unexpected AWS CLI call %q (Cost Explorer must never be called)", joined)
			return nil, errors.New("unexpected call")
		}
	}
}

const testAWSAccount = "123456789012"

func TestAWSBudgetsPrefersTheBedrockBudget(t *testing.T) {
	withAWSRunner(t, fakeAWS(t, testAWSAccount, `{
		"Budgets": [
			{"BudgetName": "Monthly-AWS", "BudgetType": "COST",
			 "BudgetLimit": {"Amount": "500.0", "Unit": "USD"},
			 "CalculatedSpend": {"ActualSpend": {"Amount": "120.0", "Unit": "USD"}}},
			{"BudgetName": "Bedrock-Prod", "BudgetType": "COST",
			 "BudgetLimit": {"Amount": "100.0", "Unit": "USD"},
			 "CalculatedSpend": {"ActualSpend": {"Amount": "37.25", "Unit": "USD"}}}
		]}`))

	balance, err := probeAWSBudgets(context.Background(), "")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 62.75 || balance.Currency != "USD" || balance.Text != "$62.75" || balance.Source != "aws-budgets" {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestAWSBudgetsPrefersClaudeOverGenericAI(t *testing.T) {
	withAWSRunner(t, fakeAWS(t, testAWSAccount, `{
		"Budgets": [
			{"BudgetName": "AI experiments", "BudgetType": "COST",
			 "BudgetLimit": {"Amount": "10", "Unit": "USD"}},
			{"BudgetName": "Claude API", "BudgetType": "COST",
			 "BudgetLimit": {"Amount": "20", "Unit": "USD"}},
			{"BudgetName": "Bedrock", "BudgetType": "COST",
			 "BudgetLimit": {"Amount": "30", "Unit": "USD"}}
		]}`))

	balance, err := probeAWSBudgets(context.Background(), "")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 30 {
		t.Fatalf("balance = %+v, want the Bedrock budget (30 remaining)", balance)
	}
}

func TestAWSBudgetsFallsBackToTheSingleCostBudget(t *testing.T) {
	withAWSRunner(t, fakeAWS(t, testAWSAccount, `{
		"Budgets": [
			{"BudgetName": "Everything", "BudgetType": "COST",
			 "BudgetLimit": {"Amount": "250.0", "Unit": "USD"},
			 "CalculatedSpend": {"ActualSpend": {"Amount": "200.40", "Unit": "USD"}}}
		]}`))

	balance, err := probeAWSBudgets(context.Background(), "")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if diff := balance.Amount - 49.6; diff > 1e-9 || diff < -1e-9 {
		t.Fatalf("balance = %+v", balance)
	}
	if balance.Text != "$49.60" || balance.Source != "aws-budgets" {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestAWSBudgetsOverBudgetIsNegative(t *testing.T) {
	withAWSRunner(t, fakeAWS(t, testAWSAccount, `{
		"Budgets": [
			{"BudgetName": "Bedrock", "BudgetType": "COST",
			 "BudgetLimit": {"Amount": "100.00", "Unit": "USD"},
			 "CalculatedSpend": {"ActualSpend": {"Amount": "112.50", "Unit": "USD"}}}
		]}`))

	balance, err := probeAWSBudgets(context.Background(), "")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != -12.5 || balance.Text != "-$12.50" {
		t.Fatalf("balance = %+v, want -$12.50", balance)
	}
}

func TestAWSBudgetsMissingActualSpendMeansNothingSpent(t *testing.T) {
	withAWSRunner(t, fakeAWS(t, testAWSAccount, `{
		"Budgets": [
			{"BudgetName": "Bedrock", "BudgetType": "COST",
			 "BudgetLimit": {"Amount": "80.0", "Unit": "USD"}}
		]}`))

	balance, err := probeAWSBudgets(context.Background(), "")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 80 || balance.Text != "$80.00" {
		t.Fatalf("balance = %+v, want the full budget remaining", balance)
	}
}

func TestAWSBudgetsIgnoresNonCostBudgets(t *testing.T) {
	withAWSRunner(t, fakeAWS(t, testAWSAccount, `{
		"Budgets": [
			{"BudgetName": "Bedrock Usage", "BudgetType": "USAGE",
			 "BudgetLimit": {"Amount": "1000", "Unit": "USD"}},
			{"BudgetName": "RI Coverage", "BudgetType": "RI_UTILIZATION",
			 "BudgetLimit": {"Amount": "90", "Unit": "USD"}},
			{"BudgetName": "Savings", "BudgetType": "SAVINGS_PLANS_UTILIZATION",
			 "BudgetLimit": {"Amount": "90", "Unit": "USD"}},
			{"BudgetName": "Monthly-AWS", "BudgetType": "COST",
			 "BudgetLimit": {"Amount": "50", "Unit": "USD"},
			 "CalculatedSpend": {"ActualSpend": {"Amount": "5", "Unit": "USD"}}}
		]}`))

	balance, err := probeAWSBudgets(context.Background(), "")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 45 {
		t.Fatalf("balance = %+v, want the COST budget (45 remaining)", balance)
	}
}

func TestAWSBudgetsSkipsCostBudgetsWithABadLimit(t *testing.T) {
	withAWSRunner(t, fakeAWS(t, testAWSAccount, `{
		"Budgets": [
			{"BudgetName": "Bedrock", "BudgetType": "COST",
			 "BudgetLimit": {"Amount": "0", "Unit": "USD"}},
			{"BudgetName": "Claude", "BudgetType": "COST",
			 "BudgetLimit": {"Amount": "nope", "Unit": "USD"}},
			{"BudgetName": "Other", "BudgetType": "COST",
			 "BudgetLimit": {"Amount": "12.5", "Unit": "USD"}}
		]}`))

	balance, err := probeAWSBudgets(context.Background(), "")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 12.5 {
		t.Fatalf("balance = %+v, want 12.5", balance)
	}
}

func TestAWSBudgetsDefaultsTheCurrencyToUSD(t *testing.T) {
	withAWSRunner(t, fakeAWS(t, testAWSAccount, `{
		"Budgets": [
			{"BudgetName": "Bedrock", "BudgetType": "COST",
			 "BudgetLimit": {"Amount": 25},
			 "CalculatedSpend": {"ActualSpend": {"Amount": 5}}}
		]}`))

	balance, err := probeAWSBudgets(context.Background(), "")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 20 || balance.Currency != "USD" || balance.Text != "$20.00" {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestAWSBudgetsUnavailableWhenTheCLIIsMissing(t *testing.T) {
	withAWSRunner(t, func(ctx context.Context, args ...string) ([]byte, error) {
		return nil, ErrAWSBudgetUnavailable
	})
	if _, err := probeAWSBudgets(context.Background(), ""); !errors.Is(err, ErrAWSBudgetUnavailable) {
		t.Fatalf("err = %v, want ErrAWSBudgetUnavailable", err)
	}
}

func TestAWSBudgetsUnavailableOnBadSTSOutput(t *testing.T) {
	cases := map[string]string{
		"not json":        `{"Account":`,
		"missing account": `{"UserId":"AIDAEXAMPLE"}`,
		"short account":   `{"Account":"12345"}`,
		"non-digit":       `{"Account":"12345678901x"}`,
		"empty":           ``,
	}
	for name, stdout := range cases {
		t.Run(name, func(t *testing.T) {
			withAWSRunner(t, func(ctx context.Context, args ...string) ([]byte, error) {
				if strings.HasPrefix(strings.Join(args, " "), "sts get-caller-identity") {
					return []byte(stdout), nil
				}
				t.Errorf("unexpected call %v", args)
				return nil, errors.New("unexpected call")
			})
			if _, err := probeAWSBudgets(context.Background(), ""); !errors.Is(err, ErrAWSBudgetUnavailable) {
				t.Fatalf("err = %v, want ErrAWSBudgetUnavailable", err)
			}
		})
	}
}

func TestAWSBudgetsUnavailableWhenDescribeBudgetsFails(t *testing.T) {
	withAWSRunner(t, func(ctx context.Context, args ...string) ([]byte, error) {
		if strings.HasPrefix(strings.Join(args, " "), "sts get-caller-identity") {
			return []byte(`{"Account":"` + testAWSAccount + `"}`), nil
		}
		return nil, errors.New("AccessDenied")
	})
	if _, err := probeAWSBudgets(context.Background(), ""); !errors.Is(err, ErrAWSBudgetUnavailable) {
		t.Fatalf("err = %v, want ErrAWSBudgetUnavailable", err)
	}
}

func TestAWSBudgetsUnavailableWithNoBudgets(t *testing.T) {
	cases := map[string]string{
		"empty list":    `{"Budgets": []}`,
		"missing field": `{}`,
		"invalid json":  `{"Budgets": [`,
		"only non-cost": `{"Budgets": [{"BudgetName": "Usage", "BudgetType": "USAGE", "BudgetLimit": {"Amount": "5"}}]}`,
		"zero limit":    `{"Budgets": [{"BudgetName": "Bedrock", "BudgetType": "COST", "BudgetLimit": {"Amount": "0"}}]}`,
	}
	for name, stdout := range cases {
		t.Run(name, func(t *testing.T) {
			withAWSRunner(t, fakeAWS(t, testAWSAccount, stdout))
			if _, err := probeAWSBudgets(context.Background(), ""); !errors.Is(err, ErrAWSBudgetUnavailable) {
				t.Fatalf("err = %v, want ErrAWSBudgetUnavailable", err)
			}
		})
	}
}

func TestAWSBudgetsRespectsContextCancellation(t *testing.T) {
	withAWSRunner(t, func(ctx context.Context, args ...string) ([]byte, error) {
		return nil, ctx.Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := probeAWSBudgets(ctx, ""); !errors.Is(err, ErrAWSBudgetUnavailable) {
		t.Fatalf("err = %v, want ErrAWSBudgetUnavailable", err)
	}
}

func TestIsAWSEndpointHost(t *testing.T) {
	positive := []string{
		"amazonaws.com",
		"AWS.AmazonAWS.com",
		"bedrock-runtime.us-east-1.amazonaws.com",
		"sts.us-west-2.amazonaws.com",
		"budgets.amazonaws.com.",
	}
	for _, host := range positive {
		if !isAWSEndpointHost(host) {
			t.Errorf("isAWSEndpointHost(%q) = false, want true", host)
		}
	}
	negative := []string{
		"",
		"example.com",
		"notamazonaws.com",
		"amazonaws.com.evil.example",
		"aws.amazonaws.co",
		"amazonaws.it",
		"localhost:8080",
	}
	for _, host := range negative {
		if isAWSEndpointHost(host) {
			t.Errorf("isAWSEndpointHost(%q) = true, want false", host)
		}
	}
}

func TestAWSBudgetsAmountAcceptsStringAndNumber(t *testing.T) {
	var budget awsBudget
	document := `{"BudgetLimit":{"Amount":` + strconv.Quote("12.5") + `,"Unit":"USD"},"CalculatedSpend":{"ActualSpend":{"Amount":2.5}}}`
	if err := json.Unmarshal([]byte(document), &budget); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if limit, ok := awsBudgetLimit(budget); !ok || limit != 12.5 {
		t.Fatalf("limit = %v, ok = %v", limit, ok)
	}
	if actual := awsBudgetActual(budget); actual != 2.5 {
		t.Fatalf("actual = %v", actual)
	}
}

func TestCloudBillingKeylessEntries(t *testing.T) {
	awsEntry, err := Prepare("AWS Bedrock", "https://bedrock-runtime.us-east-1.amazonaws.com", "")
	if err != nil {
		t.Fatalf("Prepare AWS keyless: %v", err)
	}
	if awsEntry.Preview != "CLI / Billing" {
		t.Fatalf("awsEntry.Preview = %q, want %q", awsEntry.Preview, "CLI / Billing")
	}

	gcpEntry, err := Prepare("Google Cloud Credits", "https://console.cloud.google.com/billing/credits", "")
	if err != nil {
		t.Fatalf("Prepare GCP keyless: %v", err)
	}
	if gcpEntry.Preview != "CLI / Billing" {
		t.Fatalf("gcpEntry.Preview = %q, want %q", gcpEntry.Preview, "CLI / Billing")
	}

	// Non-cloud endpoints must still reject an empty API key.
	if _, err := Prepare("OpenRouter", "https://openrouter.ai", ""); !errors.Is(err, ErrSecretRequired) {
		t.Fatalf("Prepare OpenRouter keyless err = %v, want ErrSecretRequired", err)
	}

	// Probing GCP without a key returns the paste-credits hint cleanly.
	if _, err := Probe(context.Background(), nil, gcpEntry.Endpoint, ""); !errors.Is(err, ErrGCPCreditsPasteNeeded) {
		t.Fatalf("Probe GCP keyless err = %v, want ErrGCPCreditsPasteNeeded", err)
	}
	if got := DescribeBalanceError(ErrGCPCreditsPasteNeeded); got != "paste GCP credits" {
		t.Fatalf("DescribeBalanceError = %q, want %q", got, "paste GCP credits")
	}
}

// creditsDocument wraps raw get-credits entries in the CLI's output shape.
func creditsDocument(credits ...string) string {
	return `{"credits":[` + strings.Join(credits, ",") + `]}`
}

// creditJSON is one USD get-credits entry. An empty amount omits that block.
func creditJSON(status, estimated, remaining string) string {
	amount := func(text string) string {
		if text == "" {
			return "null"
		}
		return `{"currencyCode":"USD","currencyAmount":"` + text + `"}`
	}
	return `{"creditId":"c","accountId":"` + testAWSAccount + `","creditType":"PROMOTIONAL",` +
		`"estimatedAmount":` + amount(estimated) + `,"remainingAmount":` + amount(remaining) +
		`,"creditStatus":"` + status + `"}`
}

// testAWSBudgets is the Budgets fallback document: $100 limit, $37.25 spent.
const testAWSBudgets = `{"Budgets": [{"BudgetName": "Bedrock", "BudgetType": "COST",
	"BudgetLimit": {"Amount": "100.00", "Unit": "USD"},
	"CalculatedSpend": {"ActualSpend": {"Amount": "37.25", "Unit": "USD"}}}]}`

func TestAWSCreditsSumsActiveCredits(t *testing.T) {
	billing := creditsDocument(
		creditJSON("ACTIVE", "20.00", "25.00"), // estimatedAmount wins
		creditJSON("active", "", "10.50"),      // no estimate -> remainingAmount
		creditJSON("EXPIRED", "100.00", "100.00"),
		creditJSON("EXHAUSTED", "50.00", "50.00"),
		creditJSON("CANCELLED", "", "80.00"),
		creditJSON("INACTIVE", "", "80.00"),
		creditJSON("ACTIVE", "0", "0"), // zero amount is skipped
		creditJSON("ACTIVE", "0", ""),  // missing amount is skipped
	)
	withAWSRunner(t, fakeAWSWithBilling(t, testAWSAccount, billing, nil, testAWSBudgets))

	balance, err := probeAWSBudgets(context.Background(), "")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if diff := balance.Amount - 30.5; diff > 1e-9 || diff < -1e-9 {
		t.Fatalf("balance = %+v, want 30.50", balance)
	}
	if balance.Text != "$30.50" || balance.Currency != "USD" || balance.Source != "aws-credits" {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestAWSCreditsFallsBackToRemainingAmount(t *testing.T) {
	billing := creditsDocument(
		creditJSON("ACTIVE", "not-a-number", "7.25"),
		creditJSON("ACTIVE", "0", "3.00"),
	)
	withAWSRunner(t, fakeAWSWithBilling(t, testAWSAccount, billing, nil, testAWSBudgets))

	balance, err := probeAWSBudgets(context.Background(), "")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Text != "$10.25" || balance.Source != "aws-credits" {
		t.Fatalf("balance = %+v, want $10.25 from aws-credits", balance)
	}
}

func TestAWSCreditsSumsOnlyTheDominantCurrency(t *testing.T) {
	billing := `{"credits": [
		{"creditStatus": "ACTIVE", "estimatedAmount": {"currencyCode": "USD", "currencyAmount": "10"}},
		{"creditStatus": "ACTIVE", "estimatedAmount": {"currencyCode": "USD", "currencyAmount": "10"}},
		{"creditStatus": "ACTIVE", "estimatedAmount": {"currencyCode": "EUR", "currencyAmount": "15"}}
	]}`
	withAWSRunner(t, fakeAWSWithBilling(t, testAWSAccount, billing, nil, testAWSBudgets))

	balance, err := probeAWSBudgets(context.Background(), "")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 20 || balance.Currency != "USD" || balance.Source != "aws-credits" {
		t.Fatalf("balance = %+v, want 20 USD (USD is the dominant currency)", balance)
	}
}

func TestAWSCreditsFallsBackToBudgetsOnBillingError(t *testing.T) {
	withAWSRunner(t, fakeAWSWithBilling(t, testAWSAccount, "", errors.New("AccessDeniedException"), testAWSBudgets))

	balance, err := probeAWSBudgets(context.Background(), "")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 62.75 || balance.Source != "aws-budgets" {
		t.Fatalf("balance = %+v, want the Budgets fallback", balance)
	}
}

func TestAWSCreditsFallsBackToBudgetsWithoutActiveCredits(t *testing.T) {
	cases := map[string]string{
		"empty list":    `{"credits": []}`,
		"missing field": `{}`,
		"invalid json":  `{"credits": [`,
		"all expired":   creditsDocument(creditJSON("EXPIRED", "10", "10")),
		"all exhausted": creditsDocument(creditJSON("EXHAUSTED", "10", "10")),
		"all cancelled": creditsDocument(creditJSON("CANCELLED", "", "10")),
		"all zero":      creditsDocument(creditJSON("ACTIVE", "0", "0")),
	}
	for name, billing := range cases {
		t.Run(name, func(t *testing.T) {
			withAWSRunner(t, fakeAWSWithBilling(t, testAWSAccount, billing, nil, testAWSBudgets))
			balance, err := probeAWSBudgets(context.Background(), "")
			if err != nil {
				t.Fatalf("probe: %v", err)
			}
			if balance.Amount != 62.75 || balance.Source != "aws-budgets" {
				t.Fatalf("balance = %+v, want the Budgets fallback", balance)
			}
		})
	}
}

func TestAWSCreditsPassesTheExpectedBillingArgs(t *testing.T) {
	fixed := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	previous := awsNow
	awsNow = func() time.Time { return fixed }
	t.Cleanup(func() { awsNow = previous })

	var billingArgs string
	withAWSRunner(t, func(ctx context.Context, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		switch {
		case strings.HasPrefix(joined, "sts get-caller-identity"):
			return []byte(`{"Account":"` + testAWSAccount + `"}`), nil
		case strings.HasPrefix(joined, "billing get-credits"):
			billingArgs = joined
			return []byte(`{"credits": []}`), nil
		default:
			return nil, errors.New("unexpected call")
		}
	})

	if _, err := probeAWSBudgets(context.Background(), ""); !errors.Is(err, ErrAWSBudgetUnavailable) {
		t.Fatalf("err = %v, want ErrAWSBudgetUnavailable", err)
	}
	want := "billing get-credits --region us-east-1 --account-id " + testAWSAccount +
		" --start-date " + strconv.FormatInt(fixed.AddDate(0, 0, -360).Unix(), 10) + " --output json"
	if billingArgs != want {
		t.Fatalf("billing args = %q, want %q", billingArgs, want)
	}
}
