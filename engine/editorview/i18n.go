package editorview

import "sort"

// LocaleBundle holds clean-room localized UI and menu labels for one locale.
type LocaleBundle struct {
	Locale      string            `json:"locale"`
	DisplayName string            `json:"displayName"`
	Strings     map[string]string `json:"strings"`
}

var localeCatalog = map[string]LocaleBundle{
	"en": {
		Locale:      "en",
		DisplayName: "English",
		Strings: map[string]string{
			"menu.file":        "File",
			"menu.edit":        "Edit",
			"menu.view":        "View",
			"menu.navigate":    "Navigate",
			"menu.code":        "Code",
			"menu.refactor":    "Refactor",
			"menu.run":         "Run",
			"menu.vcs":         "VCS",
			"menu.tools":       "Tools",
			"menu.help":        "Help",
			"dock.project":     "PROJECT — POLYGLOT MODULES",
			"dock.run":         "RUN · OUTPUT",
			"dock.problems":    "PROBLEMS",
			"dock.debug":       "DEBUG (DELVE)",
			"dock.polyglot":    "POLYGLOT",
			"dock.git":         "GIT",
			"dock.terminal":    "TERMINAL",
			"dock.profiler":    "PROFILER",
			"dock.tools":       "HTTP / DB",
			"dock.inspector":   "FLUTTER WIDGET INSPECTOR",
			"action.run":       "Run Selected Configuration",
			"action.hotReload": "Flutter Stateful Hot Reload",
			"action.search":    "Search Everywhere",
			"action.plugins":   "Plug-ins & AI Integrations",
			"status.ready":     "Ready",
		},
	},
	"es": {
		Locale:      "es",
		DisplayName: "Español",
		Strings: map[string]string{
			"menu.file":        "Archivo",
			"menu.edit":        "Editar",
			"menu.view":        "Ver",
			"menu.navigate":    "Navegar",
			"menu.code":        "Código",
			"menu.refactor":    "Refactorizar",
			"menu.run":         "Ejecutar",
			"menu.vcs":         "Control de versiones",
			"menu.tools":       "Herramientas",
			"menu.help":        "Ayuda",
			"dock.project":     "PROYECTO — MÓDULOS POLÍGLOTAS",
			"dock.run":         "EJECUCIÓN · SALIDA",
			"dock.problems":    "PROBLEMAS",
			"dock.debug":       "DEPURAR (DELVE)",
			"dock.polyglot":    "POLÍGLOTA",
			"dock.git":         "GIT",
			"dock.terminal":    "TERMINAL",
			"dock.profiler":    "PERFILADOR",
			"dock.tools":       "HTTP / BD",
			"dock.inspector":   "INSPECTOR DE WIDGETS FLUTTER",
			"action.run":       "Ejecutar configuración",
			"action.hotReload": "Recarga en caliente Flutter",
			"action.search":    "Buscar en todas partes",
			"action.plugins":   "Complementos e IA",
			"status.ready":     "Listo",
		},
	},
	"de": {
		Locale:      "de",
		DisplayName: "Deutsch",
		Strings: map[string]string{
			"menu.file":        "Datei",
			"menu.edit":        "Bearbeiten",
			"menu.view":        "Ansicht",
			"menu.navigate":    "Navigieren",
			"menu.code":        "Code",
			"menu.refactor":    "Refaktorieren",
			"menu.run":         "Ausführen",
			"menu.vcs":         "VCS",
			"menu.tools":       "Werkzeuge",
			"menu.help":        "Hilfe",
			"dock.project":     "PROJEKT — POLYGLOTT-MODULE",
			"dock.run":         "AUSFÜHREN · AUSGABE",
			"dock.problems":    "PROBLEME",
			"dock.debug":       "DEBUG (DELVE)",
			"dock.polyglot":    "POLYGLOTT",
			"dock.git":         "GIT",
			"dock.terminal":    "TERMINAL",
			"dock.profiler":    "PROFILER",
			"dock.tools":       "HTTP / DB",
			"dock.inspector":   "FLUTTER WIDGET-INSPEKTOR",
			"action.run":       "Konfiguration ausführen",
			"action.hotReload": "Flutter Hot Reload",
			"action.search":    "Überall suchen",
			"action.plugins":   "Plug-ins & KI-Integrationen",
			"status.ready":     "Bereit",
		},
	},
	"ja": {
		Locale:      "ja",
		DisplayName: "日本語",
		Strings: map[string]string{
			"menu.file":        "ファイル",
			"menu.edit":        "編集",
			"menu.view":        "表示",
			"menu.navigate":    "ナビゲート",
			"menu.code":        "コード",
			"menu.refactor":    "リファクタリング",
			"menu.run":         "実行",
			"menu.vcs":         "VCS",
			"menu.tools":       "ツール",
			"menu.help":        "ヘルプ",
			"dock.project":     "プロジェクト — マルチ言語モジュール",
			"dock.run":         "実行 · 出力",
			"dock.problems":    "問題",
			"dock.debug":       "デバッグ (DELVE)",
			"dock.polyglot":    "ポリグロット",
			"dock.git":         "GIT",
			"dock.terminal":    "ターミナル",
			"dock.profiler":    "プロファイラ",
			"dock.tools":       "HTTP / DB",
			"dock.inspector":   "FLUTTER ウィジェットインスペクタ",
			"action.run":       "選択した構成を実行",
			"action.hotReload": "Flutter ホットリロード",
			"action.search":    "すべてを検索",
			"action.plugins":   "プラグインと AI 連携",
			"status.ready":     "準備完了",
		},
	},
	"zh-Hans": {
		Locale:      "zh-Hans",
		DisplayName: "简体中文",
		Strings: map[string]string{
			"menu.file":        "文件",
			"menu.edit":        "编辑",
			"menu.view":        "视图",
			"menu.navigate":    "导航",
			"menu.code":        "代码",
			"menu.refactor":    "重构",
			"menu.run":         "运行",
			"menu.vcs":         "版本控制",
			"menu.tools":       "工具",
			"menu.help":        "帮助",
			"dock.project":     "项目 — 多语言模块",
			"dock.run":         "运行 · 输出",
			"dock.problems":    "问题",
			"dock.debug":       "调试 (DELVE)",
			"dock.polyglot":    "跨语言桥接",
			"dock.git":         "GIT",
			"dock.terminal":    "终端",
			"dock.profiler":    "性能分析",
			"dock.tools":       "HTTP / 数据库",
			"dock.inspector":   "FLUTTER 组件检查器",
			"action.run":       "运行所选配置",
			"action.hotReload": "Flutter 热重载",
			"action.search":    "随处搜索",
			"action.plugins":   "插件与 AI 集成",
			"status.ready":     "就绪",
		},
	},
}

// SupportedLocales returns the sorted list of built-in Mach locale codes.
func SupportedLocales() []string {
	out := make([]string, 0, len(localeCatalog))
	for k := range localeCatalog {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// IsSupportedLocale checks whether code exists in the built-in i18n catalog.
func IsSupportedLocale(code string) bool {
	_, ok := localeCatalog[code]
	return ok
}

// BundleForLocale returns a copy of the LocaleBundle for locale (falling back to "en").
func BundleForLocale(locale string) LocaleBundle {
	base := localeCatalog["en"]
	target, ok := localeCatalog[locale]
	if !ok {
		target = base
	}
	merged := make(map[string]string, len(base.Strings))
	for k, v := range base.Strings {
		merged[k] = v
	}
	for k, v := range target.Strings {
		merged[k] = v
	}
	return LocaleBundle{
		Locale:      target.Locale,
		DisplayName: target.DisplayName,
		Strings:     merged,
	}
}

// Translate returns the localized string for key in locale, falling back to English and then key.
func Translate(locale, key string) string {
	if b, ok := localeCatalog[locale]; ok {
		if v, exists := b.Strings[key]; exists {
			return v
		}
	}
	if v, exists := localeCatalog["en"].Strings[key]; exists {
		return v
	}
	return key
}
