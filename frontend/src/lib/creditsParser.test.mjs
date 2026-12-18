import { test } from "node:test";
import assert from "node:assert/strict";
import {
  parseCloudCreditsText,
  formatCreditMoney,
} from "./creditsParser.ts";

/* ------------------------------------------------------------------ */
/* 1. GCP tab-separated table (EN)                                      */
/* ------------------------------------------------------------------ */

const GCP_EN = [
  "Name\tStatus\tOriginal value\tRemaining value\tStart date\tEnd date",
  "Free Trial Credit\tActive\t$300.00\t$241.50\tDec 1, 2026\tMar 1, 2027",
  "Startup Promo Credit\tActive\t$1,000.00\t$758.50\tNov 15, 2026\tNov 15, 2027",
  "Old Trial\tExpired\t$300.00\t$0.00\tJan 1, 2025\tApr 1, 2025",
].join("\n");

test("GCP EN tab-separated table", () => {
  const result = parseCloudCreditsText(GCP_EN);
  assert.ok(result);
  assert.equal(result.total, 1000.0);
  assert.equal(result.currency, "USD");
  assert.equal(result.items.length, 2);
  assert.equal(result.skippedCount, 1);
  assert.equal(result.mixedCurrencies, false);
  assert.equal(result.source, "gcp-credits");
  assert.equal(result.items[0].name, "Free Trial Credit");
  assert.equal(result.items[0].amount, 241.5);
  assert.equal(result.items[0].originalAmount, 300);
  assert.equal(result.items[1].amount, 758.5);
});

/* ------------------------------------------------------------------ */
/* 2. GCP Italian console table                                         */
/* ------------------------------------------------------------------ */

const GCP_IT = [
  "Nome\tStato\tValore originale\tValore rimanente\tData di inizio\tData di scadenza",
  "Credito prova gratuita\tAttivo\t276,40 €\t210,15 €\t1 dic 2026\t1 mar 2027",
  "Credito promo Cloud\tAttivo\t€ 500,00\t€ 389,85\t10 dic 2026\t10 dic 2027",
  "Vecchio credito\tScaduto\t100,00 €\t0,00 €\t1 gen 2025\t1 apr 2025",
].join("\n");

test("GCP Italian tab-separated table", () => {
  const result = parseCloudCreditsText(GCP_IT);
  assert.ok(result);
  assert.equal(result.total, 600.0);
  assert.equal(result.currency, "EUR");
  assert.equal(result.items.length, 2);
  assert.equal(result.skippedCount, 1);
  assert.equal(result.items[0].amount, 210.15);
  assert.equal(result.items[1].amount, 389.85);
});

/* ------------------------------------------------------------------ */
/* 3. One cell per line (Safari / Chrome paste)                         */
/* ------------------------------------------------------------------ */

const MULTILINE = [
  "Free Trial Credit",
  "Active",
  "$300.00",
  "$185.20",
  "Dec 1, 2026",
  "Mar 1, 2027",
  "GenAI Builder Grant",
  "Active",
  "US$500.00",
  "US$414.80",
].join("\n");

test("multi-line paste, one cell per line", () => {
  const result = parseCloudCreditsText(MULTILINE);
  assert.ok(result);
  assert.equal(result.total, 600.0);
  assert.equal(result.currency, "USD");
  assert.equal(result.items.length, 2);
  assert.equal(result.skippedCount, 0);
  assert.equal(result.items[0].amount, 185.2);
  assert.equal(result.items[1].amount, 414.8);
});

/* ------------------------------------------------------------------ */
/* 4. AWS Billing credits table                                        */
/* ------------------------------------------------------------------ */

const AWS = [
  "Credit Name\tStatus\tAmount Remaining\tExpiration Date",
  "AWS Activate\tActive\t$420.00\t2027-06-30",
  "Bedrock Promo\tActive\t$80.00\t2027-03-31",
  "Expired Credit\tExpired\t$50.00\t2025-12-31",
].join("\n");

test("AWS credits table", () => {
  const result = parseCloudCreditsText(AWS);
  assert.ok(result);
  assert.equal(result.total, 500.0);
  assert.equal(result.currency, "USD");
  assert.equal(result.items.length, 2);
  assert.equal(result.skippedCount, 1);
  assert.equal(result.source, "aws-credits");
});

test("AWS table with explicit hint", () => {
  const result = parseCloudCreditsText(AWS, "aws");
  assert.ok(result);
  assert.equal(result.source, "aws-credits");
  assert.equal(result.total, 500.0);
});

/* ------------------------------------------------------------------ */
/* 5. Single summary lines                                             */
/* ------------------------------------------------------------------ */

test("single summary line in EUR", () => {
  const result = parseCloudCreditsText("Remaining credits: €276,40");
  assert.ok(result);
  assert.equal(result.total, 276.4);
  assert.equal(result.currency, "EUR");
  assert.equal(result.items.length, 1);
});

test("single summary line in USD (Italian label)", () => {
  const result = parseCloudCreditsText("Valore rimanente: $125.50");
  assert.ok(result);
  assert.equal(result.total, 125.5);
  assert.equal(result.currency, "USD");
  assert.equal(result.items.length, 1);
});

/* ------------------------------------------------------------------ */
/* European vs US decimals                                             */
/* ------------------------------------------------------------------ */

function singleTotal(text) {
  const result = parseCloudCreditsText(text);
  assert.ok(result, `expected a result for ${JSON.stringify(text)}`);
  return result;
}

test("European decimals", () => {
  assert.equal(singleTotal("1.234,56 €").total, 1234.56);
  assert.equal(singleTotal("1.234,56 €").currency, "EUR");
  assert.equal(singleTotal("276,40 €").total, 276.4);
  assert.equal(singleTotal("€ 500").total, 500);
  assert.equal(singleTotal("€ 500").currency, "EUR");
});

test("US decimals", () => {
  assert.equal(singleTotal("$1,234.56").total, 1234.56);
  assert.equal(singleTotal("$1,234.56").currency, "USD");
  assert.equal(singleTotal("US$ 241,50").total, 241.5);
  assert.equal(singleTotal("US$ 241,50").currency, "USD");
});

test("explicit currency codes", () => {
  assert.equal(singleTotal("EUR 120.50").total, 120.5);
  assert.equal(singleTotal("EUR 120.50").currency, "EUR");
  assert.equal(singleTotal("CHF 40.00").total, 40);
  assert.equal(singleTotal("CHF 40.00").currency, "CHF");
  assert.equal(singleTotal("£50.00").currency, "GBP");
  assert.equal(singleTotal("¥100.00").currency, "CNY");
});

/* ------------------------------------------------------------------ */
/* Skipping                                                            */
/* ------------------------------------------------------------------ */

test("zero-remaining rows are skipped even without a status", () => {
  const text = [
    "Name\tStatus\tRemaining value",
    "Credit A\tActive\t$10.00",
    "Credit B\t\t$0.00",
  ].join("\n");
  const result = parseCloudCreditsText(text);
  assert.ok(result);
  assert.equal(result.items.length, 1);
  assert.equal(result.skippedCount, 1);
  assert.equal(result.total, 10);
});

test("returns null when every row is expired or zero", () => {
  const text = [
    "Name\tStatus\tRemaining value",
    "Old\tExpired\t$10.00",
    "Empty\tActive\t$0.00",
  ].join("\n");
  assert.equal(parseCloudCreditsText(text), null);
});

/* ------------------------------------------------------------------ */
/* Mixed currencies                                                    */
/* ------------------------------------------------------------------ */

test("mixed currencies: sum the dominant one and flag it", () => {
  const text = [
    "Name\tStatus\tRemaining value",
    "Credit A\tActive\t$100.00",
    "Credit B\tActive\t$50.00",
    "Credit C\tActive\t€30.00",
  ].join("\n");
  const result = parseCloudCreditsText(text);
  assert.ok(result);
  assert.equal(result.mixedCurrencies, true);
  assert.equal(result.currency, "USD");
  assert.equal(result.total, 150);
  assert.equal(result.items.length, 3);
});

/* ------------------------------------------------------------------ */
/* Rounding                                                            */
/* ------------------------------------------------------------------ */

test("rounds floating point artifacts", () => {
  const text = ["Name\tStatus\tRemaining value", "A\tActive\t$0.10", "B\tActive\t$0.20"].join("\n");
  const result = parseCloudCreditsText(text);
  assert.ok(result);
  assert.equal(result.total, 0.3);
});

/* ------------------------------------------------------------------ */
/* No credit data                                                      */
/* ------------------------------------------------------------------ */

test("non-credit prose returns null", () => {
  assert.equal(parseCloudCreditsText("Hello, this is just some text about billing."), null);
  assert.equal(parseCloudCreditsText(""), null);
  assert.equal(parseCloudCreditsText("   \n  "), null);
});

test("dates and IDs are not mistaken for money", () => {
  const text = "2027-06-30\nDec 1, 2026\n01A2B3-4C5D6E";
  assert.equal(parseCloudCreditsText(text), null);
});

/* ------------------------------------------------------------------ */
/* Formatting                                                          */
/* ------------------------------------------------------------------ */

test("formatCreditMoney", () => {
  assert.equal(formatCreditMoney(1000, "USD"), "$1,000.00");
  assert.equal(formatCreditMoney(600, "EUR"), "€600.00");
  assert.equal(formatCreditMoney(50, "GBP"), "£50.00");
  assert.equal(formatCreditMoney(100, "CNY"), "¥100.00");
  assert.equal(formatCreditMoney(40, "CHF"), "CHF 40.00");
  assert.equal(formatCreditMoney(-12.5, "USD"), "-$12.50");
  assert.equal(formatCreditMoney(1234.5, "USD"), "$1,234.50");
  assert.equal(formatCreditMoney(0, "EUR"), "€0.00");
});

/* ------------------------------------------------------------------ */
/* Real console pastes (Italian)                                      */
/* ------------------------------------------------------------------ */

// Google Cloud Console -> Fatturazione -> Crediti, pasted one cell per line.
// "Disponibile" / "Scaduto" are statuses, "92%" is the remaining percentage
// column, and "264,00 €\tOccasionale\t" is the original-value cell + type cell
// belonging to the credit above it.
const GCP_CREDITS_IT_REAL = `Logo della console
Cerca (/) risorse, documenti, prodotti e altro

Fatturazione
/
/
Fatturazione
Account di fatturazione

Il mio account di fatturazione
Crediti
Per visualizzare e gestire il saldo dell'API Gemini, vai ad AI Studio .
Visualizza e scarica i dettagli sui crediti qui. Gli sconti per impegno di utilizzo attivi non sono inclusi qui e possono essere visualizzati nella pagina Impegni.

Filtra
Nome credito
Stato
Percentuale rimanente
Valore rimanente
Valore originale
Tipo
ID accredito
Ambito di utilizzo
Data di inizio
Data di fine
Tipo di applicazione del credito
Credito di benvenuto
 Disponibile\t
92%
241,64 €

264,00 €\tOccasionale\t
FreeTrialUpgrade:CreditId-FreeTrial:Credit-016F39-E99E24-1CBAB3
Solo per determinati utilizzi. Visualizza i termini della prova gratuita.
26 ottobre 2026\t25 gennaio 2027\tPrezzo netto\t\t
Google Developer Program premium benefit - CREDIT_TYPE_MONTHLY
 Disponibile\t
100%
9,11 €

9,11 €\tOccasionale\t
221328e0-0918-40ec-bba0-ef2e160f418a-CREDIT_TYPE_MONTHLY-82abb97c-e1b3-4e02-be41-1ed432675e90
Servizi seguenti: tutta la piattaforma Google Cloud e API di Google Maps.
7 dicembre 2026\t8 dicembre 2027\tPrezzo di listino\t\t
Google Developer Program premium benefit - CREDIT_TYPE_MONTHLY
 Disponibile\t
100%
8,99 €

8,99 €\tOccasionale\t
221328e0-0918-40ec-bba0-ef2e160f418a-CREDIT_TYPE_MONTHLY-6d1d346b-9d12-44dd-bdee-5f8018f6b20f
Servizi seguenti: tutta la piattaforma Google Cloud e API di Google Maps.
7 novembre 2026\t8 novembre 2027\tPrezzo di listino\t\t
Google Developer Program premium benefit - CREDIT_TYPE_MONTHLY
 Disponibile\t
100%
8,80 €

8,80 €\tOccasionale\t
221328e0-0918-40ec-bba0-ef2e160f418a-CREDIT_TYPE_MONTHLY-e89a6aa9-83ed-4aaf-a0e1-e0da44a9f257
Servizi seguenti: tutta la piattaforma Google Cloud e API di Google Maps.
28 ottobre 2026\t8 ottobre 2027\tPrezzo di listino\t\t
Google Developer Program premium benefit - CREDIT_TYPE_MONTHLY
 Disponibile\t
100%
8,79 €

8,80 €\tOccasionale\t
221328e0-0918-40ec-bba0-ef2e160f418a-CREDIT_TYPE_MONTHLY-434fecf9-5158-46a0-a26e-55e08bc160ff
Servizi seguenti: tutta la piattaforma Google Cloud e API di Google Maps.
28 ottobre 2026\t8 settembre 2027\tPrezzo di listino\t\t
Credito di benvenuto
 Scaduto\t
264,00 €

264,00 €\tOccasionale\t
FreeTrial:Credit-016F39-E99E24-1CBAB3
Solo per determinati utilizzi. Visualizza i termini della prova gratuita.
26 ottobre 2026\t26 ottobre 2026\tPrezzo netto`;

test("real paste: Google Cloud Console Credits (Italian)", () => {
  const result = parseCloudCreditsText(GCP_CREDITS_IT_REAL);
  assert.ok(result);
  assert.equal(result.total, 277.33);
  assert.equal(result.currency, "EUR");
  assert.equal(result.items.length, 5);
  assert.equal(result.skippedCount, 1);

  assert.equal(result.items[0].name, "Credito di benvenuto");
  assert.equal(result.items[0].amount, 241.64);
  assert.equal(result.items[0].originalAmount, 264);

  assert.equal(result.items[1].name, "Google Developer Program premium benefit - CREDIT_TYPE_MONTHLY");
  assert.equal(result.items[1].amount, 9.11);
  assert.equal(result.items[1].originalAmount, 9.11);

  assert.equal(result.items[2].amount, 8.99);
  assert.equal(result.items[3].amount, 8.8);
  assert.equal(result.items[4].amount, 8.79);
  assert.equal(result.items[4].originalAmount, 8.8);

  const names = result.items.map((i) => i.name);
  assert.ok(!names.includes("Occasionale"), "the type cell must not become a credit name");
  assert.ok(!names.some((n) => n.startsWith("Logo della console")));
  assert.ok(!result.items.some((i) => i.amount === 264), "the expired 264,00 € must not be counted");
});

// AWS Console -> Billing -> Credits, full page: the "Riepilogo" totals every
// active credit across all table pages, so it wins over the paginated table.
const AWS_CREDITS_FULL_IT_REAL = `Riepilogo
Total available credit
199,86 USD
Quantità totale utilizzata
0,14 USD
Importo totale stimato rimanente
199,85 USD
Importo totale stimato usato
0,15 USD

Crediti
Nome credito\tStato\tImporto originale\tImporto utilizzato\tImporto disponibile\tImporto stimato utilizzato\tImporto stimato rimanente\tData di scadenza
Explore AWS: $20 credit\tDisponibile\t20,00 USD\t0,00 USD\t20,00 USD\t0,00 USD\t20,00 USD\t31 dicembre 2027
Explore AWS: $20 credit\tDisponibile\t20,00 USD\t0,00 USD\t20,00 USD\t0,00 USD\t20,00 USD\t31 dicembre 2027`;

test("real paste: AWS Credits full page (Italian summary)", () => {
  const result = parseCloudCreditsText(AWS_CREDITS_FULL_IT_REAL);
  assert.ok(result);
  assert.equal(result.total, 199.85);
  assert.equal(result.currency, "USD");
  assert.equal(result.items.length, 1);
  assert.equal(result.source, "aws-credits");
});

// AWS Credits table only, one cell per line, 5 money lines per row:
// [original, used, available, estimated used, estimated remaining].
const AWS_CREDITS_TABLE_IT_REAL = `Nome credito
Stato
Importo originale
Importo utilizzato
Importo disponibile
Importo stimato utilizzato
Importo stimato rimanente
Data di scadenza
Explore AWS: $20 credit
 Disponibile\t
20,00 USD
0,00 USD
20,00 USD
0,00 USD
20,00 USD
31 dicembre 2027
Explore AWS: $20 credit
 Disponibile\t
20,00 USD
0,00 USD
20,00 USD
0,00 USD
20,00 USD
31 dicembre 2027
Explore AWS: $20 credit
 Disponibile\t
20,00 USD
0,00 USD
20,00 USD
0,00 USD
20,00 USD
31 dicembre 2027
Explore AWS: $20 credit
 Disponibile\t
20,00 USD
0,00 USD
20,00 USD
0,00 USD
20,00 USD
31 dicembre 2027
Explore AWS: $20 credit
 Disponibile\t
20,00 USD
0,00 USD
20,00 USD
0,00 USD
20,00 USD
31 dicembre 2027`;

test("real paste: AWS Credits table only (5 rows)", () => {
  const result = parseCloudCreditsText(AWS_CREDITS_TABLE_IT_REAL);
  assert.ok(result);
  assert.equal(result.total, 100);
  assert.equal(result.currency, "USD");
  assert.equal(result.items.length, 5);
  assert.equal(result.source, "aws-credits");
  assert.ok(result.items.every((i) => i.name.startsWith("Explore AWS:")), JSON.stringify(result.items.map((i) => i.name)));
  assert.ok(result.items.every((i) => i.amount === 20));
});
