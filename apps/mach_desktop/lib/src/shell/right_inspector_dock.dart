import 'package:flutter/material.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';
import 'ide_navigation_dialogs.dart';

/// Available panels in Mach's context-aware Right Inspector Dock.
enum RightDockTab {
  flutter,
  gradle,
  maven,
  goTools,
  structure,
}

/// Computes the ordered list of right-dock panels relevant to [activePath] and
/// the current workspace. Flutter Widget Inspector is strictly omitted unless
/// viewing Dart/Flutter code (or inside a Flutter-only workspace).
List<RightDockTab> computeRightDockTabs({
  required String activePath,
  required Set<String> workspaceFacets,
  required List<Map<String, dynamic>> treeEntries,
}) {
  final String lowerPath = activePath.replaceAll('\\', '/').toLowerCase();
  final String baseName = lowerPath.contains('/') ? lowerPath.split('/').last : lowerPath;

  bool hasTreeFile(bool Function(String name) test) {
    for (final Map<String, dynamic> e in treeEntries) {
      if (e['isDir'] == true) continue;
      final String n = ((e['name'] as String?) ?? '').toLowerCase();
      if (test(n)) return true;
    }
    return false;
  }

  final bool hasGradle = workspaceFacets.contains('java.gradle') ||
      hasTreeFile(
        (String n) =>
            n == 'build.gradle' ||
            n == 'build.gradle.kts' ||
            n == 'settings.gradle' ||
            n == 'settings.gradle.kts',
      );
  final bool hasMaven =
      workspaceFacets.contains('java.maven') || hasTreeFile((String n) => n == 'pom.xml');
  final bool hasGo = workspaceFacets.contains('go.module') ||
      hasTreeFile((String n) => n == 'go.mod' || n == 'go.work' || n.endsWith('.go'));
  final bool hasFlutter = workspaceFacets.contains('flutter.app') ||
      workspaceFacets.contains('dart.package') ||
      hasTreeFile((String n) => n == 'pubspec.yaml');

  // 1. Active Dart/Flutter file -> Flutter Widget Inspector + Structure.
  if (lowerPath.endsWith('.dart') || baseName == 'pubspec.yaml') {
    return const <RightDockTab>[RightDockTab.flutter, RightDockTab.structure];
  }

  // 2. Active Java / Gradle / Maven file -> Gradle/Maven + Structure.
  if (baseName == 'build.gradle' ||
      baseName == 'build.gradle.kts' ||
      baseName == 'settings.gradle' ||
      baseName == 'settings.gradle.kts') {
    return const <RightDockTab>[RightDockTab.gradle, RightDockTab.structure];
  }
  if (baseName == 'pom.xml') {
    return const <RightDockTab>[RightDockTab.maven, RightDockTab.structure];
  }
  if (lowerPath.endsWith('.java')) {
    if (hasGradle) {
      return const <RightDockTab>[RightDockTab.gradle, RightDockTab.structure];
    }
    if (hasMaven) {
      return const <RightDockTab>[RightDockTab.maven, RightDockTab.structure];
    }
    return const <RightDockTab>[RightDockTab.structure];
  }

  // 3. Active Go file -> Structure + Go Module Tools.
  if (lowerPath.endsWith('.go') || baseName == 'go.mod' || baseName == 'go.work') {
    return const <RightDockTab>[RightDockTab.structure, RightDockTab.goTools];
  }

  // 4. Other files (Markdown, JSON, YAML, etc.) or empty editor -> Structure + workspace tool.
  if (hasGradle) {
    return const <RightDockTab>[RightDockTab.structure, RightDockTab.gradle];
  }
  if (hasMaven) {
    return const <RightDockTab>[RightDockTab.structure, RightDockTab.maven];
  }
  if (hasGo) {
    return const <RightDockTab>[RightDockTab.structure, RightDockTab.goTools];
  }
  if (hasFlutter) {
    return const <RightDockTab>[RightDockTab.flutter, RightDockTab.structure];
  }
  return const <RightDockTab>[RightDockTab.structure];
}

/// Short tab pill label for each right-dock panel.
String rightDockTabLabel(RightDockTab tab) {
  switch (tab) {
    case RightDockTab.flutter:
      return 'WIDGETS';
    case RightDockTab.gradle:
      return 'GRADLE';
    case RightDockTab.maven:
      return 'MAVEN';
    case RightDockTab.goTools:
      return 'GO';
    case RightDockTab.structure:
      return 'STRUCTURE';
  }
}

/// Full window/tooltip title for each right-dock panel.
String rightDockFullTitle(RightDockTab tab) {
  switch (tab) {
    case RightDockTab.flutter:
      return 'Flutter Widget Inspector';
    case RightDockTab.gradle:
      return 'Gradle';
    case RightDockTab.maven:
      return 'Maven';
    case RightDockTab.goTools:
      return 'Go Module & Tests';
    case RightDockTab.structure:
      return 'Structure';
  }
}

/// Icon representing a right-dock context on the activity stripe & collapsed rail.
IconData rightDockTabIcon(RightDockTab tab) {
  switch (tab) {
    case RightDockTab.flutter:
      return Icons.widgets_outlined;
    case RightDockTab.gradle:
      return Icons.construction_outlined;
    case RightDockTab.maven:
      return Icons.inventory_2_outlined;
    case RightDockTab.goTools:
      return Icons.code;
    case RightDockTab.structure:
      return Icons.account_tree_outlined;
  }
}

/// Context-aware Right Inspector Dock supporting Gradle, Maven, Go Tools,
/// Structure (Outline), and Flutter Widget Inspector (only for Dart/Flutter).
class MachRightInspectorDock extends StatelessWidget {
  const MachRightInspectorDock({
    super.key,
    required this.width,
    required this.availableTabs,
    required this.activeTab,
    required this.onSelectTab,
    required this.onDetach,
    required this.onCollapse,
    // Structure data
    required this.activeFileName,
    required this.activeLine1,
    required this.outlineSymbols,
    required this.onJumpToSymbol,
    required this.onRunOutlineSymbol,
    // Gradle data
    required this.gradleProject,
    required this.loadingGradle,
    required this.onRefreshGradle,
    required this.onRunGradleTask,
    // Maven / Java data
    required this.javaToolchain,
    required this.javaTargets,
    required this.onRefreshJavaInspector,
    required this.onRunJavaTarget,
    required this.onOpenSdkSettings,
    // Go data
    required this.goToolchain,
    required this.goLspAttached,
    required this.goTargets,
    required this.onRefreshGoInspector,
    required this.onRunGoTarget,
    required this.onRunGoAllTests,
    // Flutter data
    required this.vmInspectorAttached,
    required this.flutterDevices,
    required this.liveWidgetRoot,
    required this.onRefreshFlutterInspector,
    required this.onDebugFlutter,
    required this.onSelectWidgetNode,
  });

  final double width;
  final List<RightDockTab> availableTabs;
  final RightDockTab activeTab;
  final ValueChanged<RightDockTab> onSelectTab;
  final VoidCallback onDetach;
  final VoidCallback onCollapse;

  final String activeFileName;
  final int activeLine1;
  final List<FileSymbolEntry> outlineSymbols;
  final ValueChanged<FileSymbolEntry> onJumpToSymbol;
  final ValueChanged<FileSymbolEntry>? onRunOutlineSymbol;

  final Map<String, dynamic>? gradleProject;
  final bool loadingGradle;
  final VoidCallback onRefreshGradle;
  final ValueChanged<String> onRunGradleTask;

  final Map<String, dynamic>? javaToolchain;
  final List<Map<String, dynamic>> javaTargets;
  final VoidCallback onRefreshJavaInspector;
  final void Function(String target, String kind) onRunJavaTarget;
  final VoidCallback onOpenSdkSettings;

  final Map<String, dynamic>? goToolchain;
  final bool goLspAttached;
  final List<Map<String, dynamic>> goTargets;
  final VoidCallback onRefreshGoInspector;
  final void Function(String target, String kind) onRunGoTarget;
  final VoidCallback onRunGoAllTests;

  final bool vmInspectorAttached;
  final List<FlutterDeviceDto> flutterDevices;
  final WidgetInspectorNodeDto? liveWidgetRoot;
  final VoidCallback onRefreshFlutterInspector;
  final VoidCallback onDebugFlutter;
  final ValueChanged<WidgetInspectorNodeDto> onSelectWidgetNode;

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final ButtonStyle miniIcon = IconButton.styleFrom(
      minimumSize: const Size(22, 22),
      padding: EdgeInsets.zero,
      tapTargetSize: MaterialTapTargetSize.shrinkWrap,
    );

    return Container(
      key: const Key('mach_right_inspector_dock'),
      width: width,
      margin: const EdgeInsets.fromLTRB(0, 6, 6, 6),
      padding: const EdgeInsets.fromLTRB(10, 10, 10, 8),
      decoration: BoxDecoration(
        color: tokens.panelBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        border: Border.all(color: tokens.borderSubtle),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          Row(
            children: <Widget>[
              Expanded(
                child: SingleChildScrollView(
                  scrollDirection: Axis.horizontal,
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: <Widget>[
                      for (final RightDockTab tab in availableTabs)
                        Padding(
                          padding: const EdgeInsets.only(right: 4),
                          child: InkWell(
                            key: Key('mach_right_tab_${tab.name}'),
                            borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                            onTap: () => onSelectTab(tab),
                            child: Container(
                              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                              decoration: BoxDecoration(
                                color: activeTab == tab
                                    ? tokens.accent.withValues(alpha: 0.16)
                                    : Colors.transparent,
                                borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                                border: activeTab == tab
                                    ? Border.all(color: tokens.accent.withValues(alpha: 0.45))
                                    : null,
                              ),
                              child: Text(
                                rightDockTabLabel(tab),
                                style: TextStyle(
                                  color: activeTab == tab ? tokens.accent : tokens.textSecondary,
                                  fontSize: 10.5,
                                  fontWeight: FontWeight.w700,
                                  letterSpacing: 0.3,
                                ),
                              ),
                            ),
                          ),
                        ),
                    ],
                  ),
                ),
              ),
              ..._contextualActions(tokens, miniIcon),
              IconButton(
                style: miniIcon,
                tooltip: 'Detach Inspector',
                icon: Icon(Icons.open_in_new, size: 14, color: tokens.textSecondary),
                onPressed: onDetach,
              ),
              IconButton(
                style: miniIcon,
                tooltip: 'Collapse Inspector Island',
                icon: Icon(Icons.chevron_right, size: 15, color: tokens.textSecondary),
                onPressed: onCollapse,
              ),
            ],
          ),
          const SizedBox(height: 6),
          Expanded(child: _buildActiveBody(tokens)),
        ],
      ),
    );
  }

  List<Widget> _contextualActions(MachTokens tokens, ButtonStyle miniIcon) {
    switch (activeTab) {
      case RightDockTab.flutter:
        return <Widget>[
          IconButton(
            style: miniIcon,
            tooltip: 'Refresh Live Widget Tree',
            icon: Icon(Icons.refresh, size: 14, color: tokens.accent),
            onPressed: onRefreshFlutterInspector,
          ),
          IconButton(
            style: miniIcon,
            tooltip: 'Debug Flutter / Dart Target',
            icon: Icon(Icons.bug_report_outlined, size: 14, color: tokens.runGreen),
            onPressed: onDebugFlutter,
          ),
        ];
      case RightDockTab.gradle:
        return <Widget>[
          IconButton(
            key: const Key('mach_gradle_sync_btn'),
            style: miniIcon,
            tooltip: 'Sync Gradle Project',
            icon: Icon(Icons.refresh, size: 14, color: tokens.accent),
            onPressed: onRefreshGradle,
          ),
        ];
      case RightDockTab.maven:
        return <Widget>[
          IconButton(
            style: miniIcon,
            tooltip: 'Refresh Maven / Java Targets',
            icon: Icon(Icons.refresh, size: 14, color: tokens.accent),
            onPressed: onRefreshJavaInspector,
          ),
        ];
      case RightDockTab.goTools:
        return <Widget>[
          IconButton(
            style: miniIcon,
            tooltip: 'Refresh Go Toolchain & Targets',
            icon: Icon(Icons.refresh, size: 14, color: tokens.accent),
            onPressed: onRefreshGoInspector,
          ),
        ];
      case RightDockTab.structure:
        return const <Widget>[];
    }
  }

  Widget _buildActiveBody(MachTokens tokens) {
    switch (activeTab) {
      case RightDockTab.gradle:
        return _buildGradleBody(tokens);
      case RightDockTab.maven:
        return _buildMavenBody(tokens);
      case RightDockTab.goTools:
        return _buildGoBody(tokens);
      case RightDockTab.flutter:
        return _buildFlutterBody(tokens);
      case RightDockTab.structure:
        return _buildStructureBody(tokens);
    }
  }

  Widget _sectionLabel(MachTokens tokens, String text) {
    return Padding(
      padding: const EdgeInsets.only(top: 8, bottom: 4),
      child: Text(
        text,
        style: TextStyle(
          color: tokens.textSecondary,
          fontSize: 10,
          fontWeight: FontWeight.w700,
          letterSpacing: 0.4,
        ),
      ),
    );
  }

  Widget _buildGradleBody(MachTokens tokens) {
    if (loadingGradle && gradleProject == null) {
      return Center(
        key: const Key('mach_right_gradle_panel'),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            SizedBox(
              width: 18,
              height: 18,
              child: CircularProgressIndicator(strokeWidth: 2, color: tokens.accent),
            ),
            const SizedBox(height: 8),
            Text(
              'Inspecting Gradle project…',
              style: TextStyle(color: tokens.textSecondary, fontSize: 11),
            ),
          ],
        ),
      );
    }

    final Map<String, dynamic> proj = gradleProject ?? const <String, dynamic>{};
    final String rootName = (proj['rootName'] as String?) ?? 'Gradle Project';
    final bool wrapperFound = proj['wrapperFound'] == true;
    final String javaVer = (proj['javaVersion'] as String?) ?? '';
    final List<String> plugins = (proj['plugins'] as List<dynamic>? ?? const <dynamic>[])
        .whereType<String>()
        .toList(growable: false);
    final List<String> subprojects = (proj['subprojects'] as List<dynamic>? ?? const <dynamic>[])
        .whereType<String>()
        .toList(growable: false);
    final List<Map<String, dynamic>> tasks = (proj['tasks'] as List<dynamic>? ?? const <dynamic>[])
        .whereType<Map<String, dynamic>>()
        .toList(growable: false);
    final List<Map<String, dynamic>> deps =
        (proj['dependencies'] as List<dynamic>? ?? const <dynamic>[])
            .whereType<Map<String, dynamic>>()
            .toList(growable: false);

    final List<Map<String, dynamic>> effectiveTasks = tasks.isNotEmpty
        ? tasks
        : const <Map<String, dynamic>>[
            <String, dynamic>{'name': 'run', 'group': 'application', 'description': 'Run application'},
            <String, dynamic>{'name': 'build', 'group': 'build', 'description': 'Assemble and test'},
            <String, dynamic>{'name': 'test', 'group': 'verification', 'description': 'Run unit tests'},
            <String, dynamic>{'name': 'clean', 'group': 'build', 'description': 'Delete build directory'},
          ];

    return ListView(
      key: const Key('mach_right_gradle_panel'),
      children: <Widget>[
        Container(
          padding: const EdgeInsets.all(8),
          decoration: BoxDecoration(
            color: tokens.canvasBg,
            borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
            border: Border.all(color: tokens.borderSubtle),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Text(
                rootName,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  color: tokens.textPrimary,
                  fontSize: 12,
                  fontWeight: FontWeight.w600,
                ),
              ),
              const SizedBox(height: 3),
              Text(
                '${wrapperFound ? './gradlew wrapper' : 'Gradle (configured / managed)'}'
                '${javaVer.isNotEmpty ? ' · Java $javaVer' : ''}',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(color: tokens.textSecondary, fontSize: 10.5),
              ),
              if (plugins.isNotEmpty) ...<Widget>[
                const SizedBox(height: 4),
                Wrap(
                  spacing: 4,
                  runSpacing: 4,
                  children: plugins.take(4).map((String p) {
                    return Container(
                      padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
                      decoration: BoxDecoration(
                        color: tokens.panelBg,
                        borderRadius: BorderRadius.circular(4),
                        border: Border.all(color: tokens.borderSubtle),
                      ),
                      child: Text(
                        p,
                        style: TextStyle(
                          color: tokens.textSecondary,
                          fontFamily: kMachCodeFontFamily,
                          fontSize: 9.5,
                        ),
                      ),
                    );
                  }).toList(growable: false),
                ),
              ],
            ],
          ),
        ),
        _sectionLabel(tokens, 'TASKS (${effectiveTasks.length})'),
        for (final Map<String, dynamic> task in effectiveTasks)
          _buildTaskRow(
            tokens,
            key: Key('mach_gradle_task_run_${task['name']}'),
            title: (task['name'] as String?) ?? '',
            subtitle: (task['group'] as String?) ?? '',
            onRun: () => onRunGradleTask((task['name'] as String?) ?? 'build'),
          ),
        if (subprojects.isNotEmpty) ...<Widget>[
          _sectionLabel(tokens, 'SUBPROJECTS (${subprojects.length})'),
          for (final String sub in subprojects)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 2, horizontal: 4),
              child: Row(
                children: <Widget>[
                  Icon(Icons.folder_outlined, size: 13, color: tokens.accent),
                  const SizedBox(width: 6),
                  Expanded(
                    child: Text(
                      sub,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontFamily: kMachCodeFontFamily,
                        fontSize: 11,
                      ),
                    ),
                  ),
                ],
              ),
            ),
        ],
        if (deps.isNotEmpty) ...<Widget>[
          _sectionLabel(tokens, 'DEPENDENCIES (${deps.length})'),
          for (final Map<String, dynamic> d in deps.take(25))
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 2, horizontal: 4),
              child: Text(
                (d['notation'] as String?) ?? '',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  color: tokens.textSecondary,
                  fontFamily: kMachCodeFontFamily,
                  fontSize: 10.5,
                ),
              ),
            ),
        ],
      ],
    );
  }

  Widget _buildMavenBody(MachTokens tokens) {
    final bool jdkFound = javaToolchain?['jdkFound'] == true;
    final bool mavenFound = javaToolchain?['mavenFound'] == true;
    final Map<String, dynamic>? active = javaToolchain?['active'] as Map<String, dynamic>?;
    final String jdkVersion = (active?['version'] as String?) ?? '';

    return ListView(
      key: const Key('mach_right_maven_panel'),
      children: <Widget>[
        Container(
          padding: const EdgeInsets.all(8),
          decoration: BoxDecoration(
            color: tokens.canvasBg,
            borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
            border: Border.all(color: tokens.borderSubtle),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Text(
                'Maven / Java Project',
                style: TextStyle(
                  color: tokens.textPrimary,
                  fontSize: 12,
                  fontWeight: FontWeight.w600,
                ),
              ),
              const SizedBox(height: 3),
              Text(
                'JDK: ${jdkFound ? (jdkVersion.isNotEmpty ? jdkVersion : 'found') : 'missing'} · '
                'Maven: ${mavenFound ? 'found' : 'missing'}',
                style: TextStyle(
                  color: (jdkFound && mavenFound) ? tokens.runGreen : tokens.textSecondary,
                  fontSize: 10.5,
                ),
              ),
              if (!jdkFound || !mavenFound) ...<Widget>[
                const SizedBox(height: 6),
                TextButton.icon(
                  style: TextButton.styleFrom(
                    backgroundColor: tokens.accent.withValues(alpha: 0.16),
                    foregroundColor: tokens.accent,
                    padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                    minimumSize: const Size(0, 24),
                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  ),
                  onPressed: onOpenSdkSettings,
                  icon: const Icon(Icons.build_circle_outlined, size: 13),
                  label: const Text('Setup SDKs…', style: TextStyle(fontSize: 11)),
                ),
              ],
            ],
          ),
        ),
        _sectionLabel(tokens, 'JAVA TARGETS (${javaTargets.length})'),
        if (javaTargets.isEmpty)
          Padding(
            padding: const EdgeInsets.symmetric(vertical: 4, horizontal: 4),
            child: Text(
              'Open a .java file with main() or @Test methods, or click Refresh.',
              style: TextStyle(color: tokens.textSecondary, fontSize: 11),
            ),
          )
        else
          for (final Map<String, dynamic> t in javaTargets)
            _buildTaskRow(
              tokens,
              title: (t['name'] as String?) ?? '',
              subtitle: (t['kind'] as String?) ?? 'main',
              onRun: () => onRunJavaTarget(
                (t['name'] as String?) ?? '',
                ((t['kind'] as String?) ?? '').contains('test') ? 'test' : 'main',
              ),
            ),
      ],
    );
  }

  Widget _buildGoBody(MachTokens tokens) {
    final String goVer = (goToolchain?['version'] as String?) ?? '';
    return ListView(
      key: const Key('mach_right_go_panel'),
      children: <Widget>[
        Container(
          padding: const EdgeInsets.all(8),
          decoration: BoxDecoration(
            color: tokens.canvasBg,
            borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
            border: Border.all(color: tokens.borderSubtle),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Text(
                goVer.isNotEmpty ? 'Go $goVer' : 'Go Workspace',
                style: TextStyle(
                  color: tokens.textPrimary,
                  fontSize: 12,
                  fontWeight: FontWeight.w600,
                ),
              ),
              const SizedBox(height: 3),
              Text(
                'gopls: ${goLspAttached ? 'attached' : 'unattached'}',
                style: TextStyle(
                  color: goLspAttached ? tokens.runGreen : tokens.textSecondary,
                  fontSize: 10.5,
                ),
              ),
              const SizedBox(height: 6),
              SizedBox(
                width: double.infinity,
                child: OutlinedButton.icon(
                  key: const Key('mach_go_run_all_tests_btn'),
                  style: OutlinedButton.styleFrom(
                    foregroundColor: tokens.textPrimary,
                    side: BorderSide(color: tokens.borderSubtle),
                    padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 5),
                    minimumSize: const Size(0, 26),
                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  ),
                  onPressed: onRunGoAllTests,
                  icon: Icon(Icons.play_arrow, size: 14, color: tokens.runGreen),
                  label: const Text('Run Package Tests', style: TextStyle(fontSize: 11)),
                ),
              ),
            ],
          ),
        ),
        _sectionLabel(tokens, 'DISCOVERED TARGETS (${goTargets.length})'),
        if (goTargets.isEmpty)
          Padding(
            padding: const EdgeInsets.symmetric(vertical: 4, horizontal: 4),
            child: Text(
              'Click Refresh to scan Go main(), Test*, and Benchmark* targets.',
              style: TextStyle(color: tokens.textSecondary, fontSize: 11),
            ),
          )
        else
          for (final Map<String, dynamic> t in goTargets)
            _buildTaskRow(
              tokens,
              title: (t['name'] as String?) ?? '',
              subtitle: (t['kind'] as String?) ?? 'go.test',
              onRun: () => onRunGoTarget(
                (t['name'] as String?) ?? '',
                (t['kind'] as String?) ?? 'go.test',
              ),
            ),
      ],
    );
  }

  Widget _buildStructureBody(MachTokens tokens) {
    FileSymbolEntry? enclosing;
    for (final FileSymbolEntry s in outlineSymbols) {
      if (s.line1 <= activeLine1) {
        enclosing = s;
      } else {
        break;
      }
    }

    return Column(
      key: const Key('mach_right_structure_panel'),
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        Text(
          activeFileName.isEmpty
              ? 'No open file'
              : '$activeFileName · ${outlineSymbols.length} symbol${outlineSymbols.length == 1 ? '' : 's'}',
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          style: TextStyle(color: tokens.textSecondary, fontSize: 10.5),
        ),
        const SizedBox(height: 6),
        Expanded(
          child: outlineSymbols.isEmpty
              ? Text(
                  'No outline symbols in current file.',
                  style: TextStyle(color: tokens.textSecondary, fontSize: 11),
                )
              : ListView.builder(
                  itemCount: outlineSymbols.length,
                  itemBuilder: (BuildContext ctx, int i) {
                    final FileSymbolEntry sym = outlineSymbols[i];
                    final bool isCurrent =
                        enclosing != null && enclosing.line1 == sym.line1 && enclosing.name == sym.name;
                    final bool runnable = sym.kind == 'test' || sym.name == 'main';
                    return InkWell(
                      key: Key('mach_structure_sym_${sym.name}_${sym.line1}'),
                      borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                      onTap: () => onJumpToSymbol(sym),
                      child: Container(
                        padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 3),
                        decoration: BoxDecoration(
                          color: isCurrent ? tokens.activeLineBg : Colors.transparent,
                          borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                        ),
                        child: Row(
                          children: <Widget>[
                            _symbolBadge(tokens, sym.kind),
                            const SizedBox(width: 6),
                            Expanded(
                              child: Text(
                                sym.name,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: TextStyle(
                                  color: isCurrent ? tokens.accent : tokens.textPrimary,
                                  fontFamily: kMachCodeFontFamily,
                                  fontSize: 11.5,
                                  fontWeight: isCurrent ? FontWeight.w600 : FontWeight.w400,
                                ),
                              ),
                            ),
                            Text(
                              ':${sym.line1}',
                              style: TextStyle(
                                color: tokens.textSecondary,
                                fontFamily: kMachCodeFontFamily,
                                fontSize: 10,
                              ),
                            ),
                            if (runnable && onRunOutlineSymbol != null) ...<Widget>[
                              const SizedBox(width: 4),
                              InkWell(
                                borderRadius: BorderRadius.circular(3),
                                onTap: () => onRunOutlineSymbol!(sym),
                                child: Icon(Icons.play_arrow, size: 13, color: tokens.runGreen),
                              ),
                            ],
                          ],
                        ),
                      ),
                    );
                  },
                ),
        ),
      ],
    );
  }

  Widget _symbolBadge(MachTokens tokens, String kind) {
    final (String letter, Color color) = switch (kind) {
      'class' => ('C', tokens.accent),
      'struct' => ('S', tokens.accent),
      'interface' => ('I', tokens.accent),
      'test' => ('T', tokens.runGreen),
      'method' => ('M', tokens.textSecondary),
      'heading' => ('#', tokens.accent),
      _ => ('f', tokens.textSecondary),
    };
    return Container(
      width: 16,
      height: 16,
      alignment: Alignment.center,
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(3),
        border: Border.all(color: color.withValues(alpha: 0.4)),
      ),
      child: Text(
        letter,
        style: TextStyle(
          color: color,
          fontFamily: kMachCodeFontFamily,
          fontSize: 9.5,
          fontWeight: FontWeight.w700,
        ),
      ),
    );
  }

  Widget _buildTaskRow(
    MachTokens tokens, {
    Key? key,
    required String title,
    required String subtitle,
    required VoidCallback onRun,
  }) {
    return InkWell(
      key: key,
      borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
      onTap: onRun,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 4),
        child: Row(
          children: <Widget>[
            Icon(Icons.play_arrow, size: 14, color: tokens.runGreen),
            const SizedBox(width: 6),
            Expanded(
              child: Text(
                title,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  color: tokens.textPrimary,
                  fontFamily: kMachCodeFontFamily,
                  fontSize: 11.5,
                ),
              ),
            ),
            if (subtitle.isNotEmpty)
              Text(
                subtitle,
                style: TextStyle(color: tokens.textSecondary, fontSize: 10),
              ),
          ],
        ),
      ),
    );
  }

  Widget _buildFlutterBody(MachTokens tokens) {
    final WidgetInspectorNodeDto? liveRoot = liveWidgetRoot;
    return Column(
      key: const Key('mach_right_flutter_panel'),
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        Text(
          vmInspectorAttached
              ? 'VM Service: attached · ${flutterDevices.length} device(s)'
              : 'VM Service: unattached · ${flutterDevices.length} device(s)',
          style: TextStyle(color: tokens.textSecondary, fontSize: 10.5),
        ),
        const SizedBox(height: 6),
        Expanded(
          child: (vmInspectorAttached && liveRoot != null)
              ? _buildLiveWidgetTree(tokens, liveRoot)
              : Text(
                  'VM Service not attached.\n\n'
                  'Launch or debug a Flutter target, then click Refresh to inspect the live widget tree.',
                  style: TextStyle(
                    color: tokens.textSecondary,
                    fontSize: 11,
                  ),
                ),
        ),
      ],
    );
  }

  Widget _buildLiveWidgetTree(MachTokens tokens, WidgetInspectorNodeDto liveRoot) {
    final List<(WidgetInspectorNodeDto, int)> flattened = <(WidgetInspectorNodeDto, int)>[];
    void visit(WidgetInspectorNodeDto n, int depth) {
      flattened.add((n, depth));
      for (final WidgetInspectorNodeDto ch in n.children) {
        visit(ch, depth + 1);
      }
    }

    visit(liveRoot, 0);
    return ListView.builder(
      itemCount: flattened.length,
      itemBuilder: (BuildContext ctx, int idx) {
        final (WidgetInspectorNodeDto node, int depth) = flattened[idx];
        return InkWell(
          onTap: () => onSelectWidgetNode(node),
          child: Padding(
            padding: EdgeInsets.only(left: depth * 12.0, top: 2, bottom: 2),
            child: Text(
              '${node.widgetType}${node.line > 0 ? ' :${node.line}' : ''}',
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                color: tokens.textPrimary,
                fontFamily: kMachCodeFontFamily,
                fontSize: 11.5,
              ),
            ),
          ),
        );
      },
    );
  }
}
