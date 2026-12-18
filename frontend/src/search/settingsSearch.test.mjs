// Runs with plain `node settingsSearch.test.mjs` (Node >= 22.15 for
// module.registerHooks). Type stripping is native in Node 24; the resolve hook
// only teaches Node the extensionless TS imports used by the Vite app.
import assert from "node:assert/strict";
import { registerHooks } from "node:module";

registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier.startsWith(".") && !/\.[a-z]+$/i.test(specifier)) {
      try {
        return nextResolve(`${specifier}.ts`, context);
      } catch {
        // fall through to the default resolver
      }
    }
    return nextResolve(specifier, context);
  },
});

const { searchSettings, highlightMatches } = await import("./settingsSearch.ts");
const { SETTINGS_CATALOG } = await import("./settingsCatalog.ts");

const EN = { isItalian: false };
const IT = { isItalian: true };

const top = (query, opts = {}) => searchSettings(query, { ...EN, ...opts })[0];
const ids = (query, opts = {}) => searchSettings(query, { ...EN, ...opts }).map((hit) => hit.anchorId);

let checks = 0;
function check(name, fn) {
  fn();
  checks += 1;
  console.log(`  ok  ${name}`);
}

const CONTRACT_ANCHORS = [
  "general.display", "general.language", "general.datetime", "general.theme", "general.displayMode",
  "general.barStyle", "general.behavior", "general.refresh", "general.launchAtLogin", "general.menubar",
  "general.pace", "general.remote", "general.onboarding",
  "providers.usage", "providers.order", "providers.connections", "providers.conn.claude",
  "providers.conn.codex", "providers.conn.antigravity", "providers.conn.grok", "providers.conn.opencode",
  "providers.conn.tokenharbor", "providers.conn.sideren", "providers.conn.opendesign",
  "providers.conn.bedrock", "providers.conn.vertex", "providers.colors",
  "wallet.section", "wallet.add", "wallet.list", "wallet.biometric",
  "ai.toggle", "ai.level.free", "ai.level.vault", "ai.level.local", "ai.level.cloud", "ai.model", "ai.privacy",
  "alerts.section", "alerts.threshold", "alerts.notifications",
  "about.version", "about.guide", "about.credits", "about.quit",
];

console.log("settingsSearch");

check("catalog covers every contract anchorId exactly once", () => {
  const actual = SETTINGS_CATALOG.map((entry) => entry.anchorId);
  assert.equal(new Set(actual).size, actual.length, "duplicate anchorId in catalog");
  assert.deepEqual([...actual].sort(), [...CONTRACT_ANCHORS].sort());
});

check("every catalog entry is bilingual and beginner-explainable", () => {
  for (const entry of SETTINGS_CATALOG) {
    assert.ok(entry.title.it && entry.title.en, `missing bilingual title: ${entry.anchorId}`);
    assert.ok(entry.section.it && entry.section.en, `missing bilingual section: ${entry.anchorId}`);
    assert.ok(entry.description.it && entry.description.en, `missing bilingual description: ${entry.anchorId}`);
    assert.ok(entry.keywords.length >= 3, `too few keywords: ${entry.anchorId}`);
    assert.ok(entry.concepts.length >= 1, `no concepts: ${entry.anchorId}`);
  }
});

check("exact title/keyword match", () => {
  assert.equal(top("Touch ID")?.anchorId, "wallet.biometric");
  assert.equal(top("Refresh interval")?.anchorId, "general.refresh");
});

check("bilingual IT/EN queries reach the same rows", () => {
  assert.equal(top("Language", EN)?.anchorId, "general.language");
  assert.equal(top("Lingua", IT)?.anchorId, "general.language");
  assert.equal(top("tema scuro", IT)?.anchorId, "general.theme");
  assert.equal(top("dark theme", EN)?.anchorId, "general.theme");
});

check("semantic: soldi -> wallet", () => {
  assert.equal(top("soldi")?.tab, "wallet");
  assert.ok(ids("fatturazione").some((id) => id.startsWith("wallet.")));
});

check("semantic: oauth google -> vertex", () => {
  assert.equal(top("oauth google")?.anchorId, "providers.conn.vertex");
});

check("semantic: telefono -> remote web", () => {
  assert.equal(top("telefono")?.anchorId, "general.remote");
});

check("semantic: quando finisce -> usage pace", () => {
  assert.equal(top("quando finisce")?.anchorId, "general.pace");
});

check("typo tolerance", () => {
  assert.equal(top("bedrok")?.anchorId, "providers.conn.bedrock");
  assert.equal(top("notfiche")?.anchorId, "alerts.notifications");
  assert.equal(top("vertes")?.anchorId, "providers.conn.vertex");
  assert.ok(ids("portafoglo").includes("wallet.section"), "portafoglo should reach the wallet");
});

check("accent folding", () => {
  assert.equal(top("modalita")?.anchorId, "general.displayMode");
  assert.equal(top("modalità")?.anchorId, "general.displayMode");
});

check("dynamicItems rank like catalog entries", () => {
  const dynamicItems = [
    {
      id: "wallet:deepseek",
      title: "DeepSeek",
      subtitle: "API key · $4.20",
      tab: "wallet",
      anchorId: "wallet.list",
      keywords: ["deepseek", "saldo"],
    },
  ];
  const deepseek = searchSettings("deepseek", { ...IT, dynamicItems });
  assert.equal(deepseek[0]?.dynamic?.id, "wallet:deepseek");
  assert.equal(deepseek[0]?.anchorId, "wallet.list");

  const saldo = searchSettings("saldo", { ...IT, dynamicItems });
  assert.ok(saldo.some((hit) => hit.dynamic?.id === "wallet:deepseek"));
});

check("empty query and limit behave", () => {
  assert.deepEqual(searchSettings("", EN), []);
  assert.ok(searchSettings("wallet", { ...EN, limit: 3 }).length <= 3);
});

check("highlightMatches marks accents and merges tokens", () => {
  assert.deepEqual(highlightMatches("Touch ID", "touch"), [
    { text: "Touch", match: true },
    { text: " ID", match: false },
  ]);
  const accented = highlightMatches("Modalità vista", "modalita");
  assert.equal(accented[0].match, true);
  assert.equal(accented[0].text, "Modalità");
  assert.deepEqual(highlightMatches("Nothing here", "zzz"), [{ text: "Nothing here", match: false }]);
});

console.log(`\nAll ${checks} checks passed.`);
