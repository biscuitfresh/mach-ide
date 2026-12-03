/// Clean-room i18n lookup helper synced with Mach Engine's `i18n.getCatalog`.
class MachL10n {
  const MachL10n({
    this.locale = 'en',
    this.strings = _defaultEnglish,
  });

  final String locale;
  final Map<String, String> strings;

  static const List<String> cycleOrder = <String>['en', 'es', 'de', 'ja', 'zh-Hans'];

  static const Map<String, String> _defaultEnglish = <String, String>{
    'dock.project': 'PROJECT — POLYGLOT MODULES',
    'status.ready': 'Ready',
  };

  String t(String key, String fallback) => strings[key] ?? fallback;

  factory MachL10n.fromCatalogResponse(Map<String, dynamic> raw) {
    final String loc = (raw['activeLocale'] as String?) ?? 'en';
    final Map<String, dynamic>? bundle = raw['bundle'] as Map<String, dynamic>?;
    final Map<String, dynamic>? strMap = bundle?['strings'] as Map<String, dynamic>?;
    final Map<String, String> resolved = Map<String, String>.from(_defaultEnglish);
    if (strMap != null) {
      for (final MapEntry<String, dynamic> e in strMap.entries) {
        if (e.value is String) {
          resolved[e.key] = e.value as String;
        }
      }
    }
    return MachL10n(locale: loc, strings: resolved);
  }
}
