// Labels that exist only in the web shell (settings tab names and the short
// display-size words). The Go catalog has no keys for them, so they are
// translated here per shipped locale and fall back to English for anything
// newer than this build.
export interface UiLabels {
  general: string;
  providers: string;
  alerts: string;
  about: string;
  size: string;
  normal: string;
  compact: string;
  nano: string;
  colors: string;
  order: string;
  orderHint: string;
  claudeAccounts: string;
  codexAccounts: string;
}

export const UI_LABELS: Record<string, UiLabels> = {
  en: { general: "General", providers: "Providers", alerts: "Alerts", about: "About", size: "Size", normal: "Normal", compact: "Compact", nano: "Nano", colors: "Colors", order: "Lane order", orderHint: "Drag a card in the widget, or move it here.", claudeAccounts: "Claude accounts", codexAccounts: "Codex accounts" },
  de: { general: "Allgemein", providers: "Anbieter", alerts: "Warnungen", about: "Info", size: "Größe", normal: "Normal", compact: "Kompakt", nano: "Nano", colors: "Farben", order: "Reihenfolge", orderHint: "Ziehe eine Karte im Widget oder verschiebe sie hier.", claudeAccounts: "Claude-Konten", codexAccounts: "Codex-Konten" },
  "es-419": { general: "General", providers: "Proveedores", alerts: "Alertas", about: "Acerca de", size: "Tamaño", normal: "Normal", compact: "Compacto", nano: "Nano", colors: "Colores", order: "Orden", orderHint: "Arrastra una tarjeta en el widget o muévela aquí.", claudeAccounts: "Cuentas de Claude", codexAccounts: "Cuentas de Codex" },
  "es-ES": { general: "General", providers: "Proveedores", alerts: "Alertas", about: "Acerca de", size: "Tamaño", normal: "Normal", compact: "Compacto", nano: "Nano", colors: "Colores", order: "Orden", orderHint: "Arrastra una tarjeta en el widget o muévela aquí.", claudeAccounts: "Cuentas de Claude", codexAccounts: "Cuentas de Codex" },
  fr: { general: "Général", providers: "Fournisseurs", alerts: "Alertes", about: "À propos", size: "Taille", normal: "Normal", compact: "Compact", nano: "Nano", colors: "Couleurs", order: "Ordre", orderHint: "Faites glisser une carte dans le widget ou déplacez-la ici.", claudeAccounts: "Comptes Claude", codexAccounts: "Comptes Codex" },
  id: { general: "Umum", providers: "Penyedia", alerts: "Peringatan", about: "Tentang", size: "Ukuran", normal: "Normal", compact: "Kompak", nano: "Nano", colors: "Warna", order: "Urutan", orderHint: "Seret kartu di widget atau pindahkan di sini.", claudeAccounts: "Akun Claude", codexAccounts: "Akun Codex" },
  it: { general: "Generale", providers: "Provider", alerts: "Avvisi", about: "Info", size: "Dimensione", normal: "Normale", compact: "Compatta", nano: "Nano", colors: "Colori", order: "Ordine", orderHint: "Trascina una scheda nel widget o spostala qui.", claudeAccounts: "Account Claude", codexAccounts: "Account Codex" },
  ja: { general: "一般", providers: "プロバイダー", alerts: "通知", about: "情報", size: "サイズ", normal: "通常", compact: "コンパクト", nano: "ナノ", colors: "カラー", order: "並び順", orderHint: "ウィジェットでカードをドラッグするか、ここで移動します。", claudeAccounts: "Claude アカウント", codexAccounts: "Codex アカウント" },
  ko: { general: "일반", providers: "공급자", alerts: "알림", about: "정보", size: "크기", normal: "일반", compact: "컴팩트", nano: "나노", colors: "색상", order: "순서", orderHint: "위젯에서 카드를 끌거나 여기서 이동하세요.", claudeAccounts: "Claude 계정", codexAccounts: "Codex 계정" },
  "pt-BR": { general: "Geral", providers: "Provedores", alerts: "Alertas", about: "Sobre", size: "Tamanho", normal: "Normal", compact: "Compacto", nano: "Nano", colors: "Cores", order: "Ordem", orderHint: "Arraste um cartão no widget ou mova-o aqui.", claudeAccounts: "Contas Claude", codexAccounts: "Contas Codex" },
  "zh-Hans": { general: "通用", providers: "提供商", alerts: "提醒", about: "关于", size: "尺寸", normal: "标准", compact: "紧凑", nano: "迷你", colors: "颜色", order: "顺序", orderHint: "在小组件中拖动卡片，或在此处移动。", claudeAccounts: "Claude 账户", codexAccounts: "Codex 账户" },
  "zh-Hant": { general: "一般", providers: "供應商", alerts: "提醒", about: "關於", size: "尺寸", normal: "標準", compact: "緊湊", nano: "迷你", colors: "顏色", order: "順序", orderHint: "在小工具中拖曳卡片，或在此處移動。", claudeAccounts: "Claude 帳戶", codexAccounts: "Codex 帳戶" },
};

export function uiLabels(language: string): UiLabels {
  return UI_LABELS[language] ?? UI_LABELS.en;
}
