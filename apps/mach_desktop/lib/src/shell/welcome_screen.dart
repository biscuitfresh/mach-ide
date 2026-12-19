import 'package:flutter/material.dart';

import '../theme/mach_tokens.dart';

/// Current Mach IDE display version shown in the Welcome Screen, splash, and headers.
const String kMachVersion = '1.10.0';

String projectMonogram(String name) {
  final parts = name.trim().split(RegExp(r'[-_\s.]+')).where((p) => p.isNotEmpty).take(2).toList();
  if (parts.isEmpty) return 'MA';
  final letters = parts.length == 1
      ? parts.first.characters.take(2).toString()
      : parts.map((part) => part.characters.first).join();
  return letters.toUpperCase();
}

/// Reusable Mach supersonic wing logo framed in an obsidian badge so the
/// glowing emblem always stays crisp across light and dark themes.
Widget buildMachLogo(MachTokens tokens, {double height = 24, bool framed = true}) {
  final double pad = framed ? (height * 0.14).clamp(2.5, 9.0) : 0.0;
  final double innerSize = (height - pad * 2).clamp(10.0, height);
  final Widget mark = Image.asset(
    'assets/logo.png',
    width: innerSize,
    height: innerSize,
    fit: BoxFit.contain,
    filterQuality: FilterQuality.high,
    errorBuilder: (_, _, _) =>
        Icon(Icons.bolt, size: innerSize, color: framed ? tokens.brandTileAccent : tokens.accent),
  );
  if (!framed) return mark;
  final double radius = (height * 0.25).clamp(tokens.cornerRadius / 2, tokens.cornerRadius + 4);
  return Container(
    width: height,
    height: height,
    padding: EdgeInsets.all(pad),
    decoration: BoxDecoration(
      gradient: LinearGradient(
        begin: Alignment.topLeft,
        end: Alignment.bottomRight,
        colors: <Color>[tokens.brandTileBg, tokens.brandTileBgEnd],
      ),
      borderRadius: BorderRadius.circular(radius),
      border: Border.all(color: tokens.brandTileBorder),
      boxShadow: <BoxShadow>[
        BoxShadow(
          color: tokens.brandTileBg.withValues(alpha: 0.28),
          blurRadius: (height * 0.22).clamp(3.0, 12.0),
          offset: const Offset(0, 1.5),
        ),
      ],
    ),
    child: Center(child: mark),
  );
}

/// Canonical Mach brand lockup: `<Logo> Mach v1.10.0` with optional subtitle.
///
/// Renders cleanly on both light/dark themed surfaces (`onDarkSurface: false`)
/// and dedicated obsidian hero cards (`onDarkSurface: true`).
class MachBrandLockup extends StatelessWidget {
  const MachBrandLockup({
    super.key,
    this.title = 'Mach',
    this.version = kMachVersion,
    this.subtitle,
    this.logoSize = 36,
    this.fontSize = 20,
    this.showVersion = true,
    this.showDivider = false,
    this.onDarkSurface = false,
    this.framedLogo = true,
    this.logoGlow = false,
    this.mainAxisSize = MainAxisSize.min,
  });

  final String title;
  final String version;
  final String? subtitle;
  final double logoSize;
  final double fontSize;
  final bool showVersion;
  final bool showDivider;
  final bool onDarkSurface;
  final bool framedLogo;
  final bool logoGlow;
  final MainAxisSize mainAxisSize;

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final Color titleColor = onDarkSurface ? tokens.brandTileText : tokens.textPrimary;
    final Color subtitleColor = onDarkSurface ? tokens.brandTileMuted : tokens.textSecondary;
    final Color dividerColor = onDarkSurface ? tokens.brandTileBorder : tokens.borderSubtle;
    final Color pillBg = onDarkSurface
        ? tokens.brandTileAccent.withValues(alpha: 0.14)
        : tokens.accent.withValues(alpha: 0.12);
    final Color pillBorder = onDarkSurface
        ? tokens.brandTileAccent.withValues(alpha: 0.45)
        : tokens.accent.withValues(alpha: 0.40);
    final Color pillText = onDarkSurface ? tokens.brandTileAccent : tokens.textPrimary;
    final double gap = showDivider
        ? (logoSize * 0.28).clamp(7.0, 14.0)
        : (logoSize * 0.34).clamp(10.0, 22.0);
    final double dividerHeight = (logoSize * 0.72).clamp(14.0, 44.0);
    final double versionFontSize = (fontSize * 0.52).clamp(10.0, 13.0);

    Widget logoWidget = buildMachLogo(tokens, height: logoSize, framed: framedLogo);
    if (logoGlow) {
      logoWidget = Container(
        width: logoSize * 1.18,
        height: logoSize * 1.18,
        decoration: BoxDecoration(
          shape: BoxShape.circle,
          gradient: RadialGradient(
            colors: <Color>[
              tokens.brandTileAccent.withValues(alpha: 0.20),
              tokens.brandTileAccent.withValues(alpha: 0.05),
              tokens.brandTileBg.withValues(alpha: 0.0),
            ],
            stops: const <double>[0.0, 0.55, 1.0],
          ),
        ),
        child: Center(child: logoWidget),
      );
    }

    return Row(
      mainAxisSize: mainAxisSize,
      crossAxisAlignment: CrossAxisAlignment.center,
      children: <Widget>[
        logoWidget,
        SizedBox(width: gap),
        if (showDivider) ...<Widget>[
          Container(width: 1, height: dividerHeight, color: dividerColor),
          SizedBox(width: gap),
        ],
        Flexible(
          fit: mainAxisSize == MainAxisSize.max ? FlexFit.tight : FlexFit.loose,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Wrap(
                spacing: 9,
                runSpacing: 4,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: <Widget>[
                  Text(
                    title,
                    style: TextStyle(
                      color: titleColor,
                      fontSize: fontSize,
                      fontWeight: FontWeight.w700,
                      letterSpacing: -0.45,
                      height: 1.12,
                    ),
                  ),
                  if (showVersion)
                    Container(
                      padding: EdgeInsets.symmetric(
                        horizontal: (versionFontSize * 0.65).clamp(5.0, 9.0),
                        vertical: 2,
                      ),
                      decoration: BoxDecoration(
                        color: pillBg,
                        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                        border: Border.all(color: pillBorder),
                      ),
                      child: Text(
                        'v$version',
                        style: TextStyle(
                          color: pillText,
                          fontFamily: kMachCodeFontFamily,
                          fontSize: versionFontSize,
                          fontWeight: FontWeight.w600,
                          height: 1.2,
                        ),
                      ),
                    ),
                ],
              ),
              if (subtitle != null && subtitle!.isNotEmpty) ...<Widget>[
                const SizedBox(height: 4),
                Text(
                  subtitle!,
                  style: TextStyle(
                    color: subtitleColor,
                    fontSize: (fontSize * 0.50).clamp(11.5, 13.5),
                    height: 1.3,
                  ),
                ),
              ],
            ],
          ),
        ),
      ],
    );
  }
}

/// Sleek always-dark obsidian brand card housing `<Logo> Mach v1.10.0`
/// for high-impact surfaces (Settings header, Empty Editor state, Startup Splash).
class MachBrandBanner extends StatelessWidget {
  const MachBrandBanner({
    super.key,
    this.title = 'Mach',
    this.version = kMachVersion,
    this.subtitle,
    this.logoSize = 40,
    this.fontSize = 20,
    this.padding = const EdgeInsets.symmetric(horizontal: 20, vertical: 16),
    this.expand = false,
    this.trailing,
  });

  final String title;
  final String version;
  final String? subtitle;
  final double logoSize;
  final double fontSize;
  final EdgeInsetsGeometry padding;
  final bool expand;
  final Widget? trailing;

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final bool fillWidth = expand || trailing != null;
    final double radius = tokens.cornerRadius + 4;
    return Container(
      width: fillWidth ? double.infinity : null,
      decoration: BoxDecoration(
        gradient: LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: <Color>[tokens.brandTileBg, tokens.brandTileBgEnd],
        ),
        borderRadius: BorderRadius.circular(radius),
        border: Border.all(color: tokens.brandTileBorder),
        boxShadow: <BoxShadow>[
          BoxShadow(
            color: tokens.brandTileBg.withValues(alpha: 0.45),
            blurRadius: 24,
            offset: const Offset(0, 10),
          ),
        ],
      ),
      child: Container(
        padding: padding,
        decoration: BoxDecoration(
          borderRadius: BorderRadius.circular(radius - 1),
          gradient: LinearGradient(
            begin: Alignment.topCenter,
            end: Alignment.bottomCenter,
            colors: <Color>[
              tokens.brandTileText.withValues(alpha: 0.05),
              tokens.brandTileBg.withValues(alpha: 0.0),
            ],
            stops: const <double>[0.0, 0.35],
          ),
        ),
        child: Row(
          mainAxisSize: fillWidth ? MainAxisSize.max : MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.center,
          children: <Widget>[
            Flexible(
              fit: fillWidth ? FlexFit.tight : FlexFit.loose,
              child: MachBrandLockup(
                title: title,
                version: version,
                subtitle: subtitle,
                logoSize: logoSize,
                fontSize: fontSize,
                onDarkSurface: true,
                framedLogo: false,
                logoGlow: true,
                mainAxisSize: fillWidth ? MainAxisSize.max : MainAxisSize.min,
              ),
            ),
            if (trailing != null) ...<Widget>[const SizedBox(width: 12), trailing!],
          ],
        ),
      ),
    );
  }
}

/// JetBrains-inspired first-time installer & project hub Welcome Screen.
///
/// Shown on fresh launches when no workspace is specified and no recent
/// projects exist yet, or anytime the user chooses "Welcome Screen" from the
/// Project Switcher menu.
class MachWelcomeScreen extends StatefulWidget {
  const MachWelcomeScreen({
    super.key,
    required this.recentProjects,
    required this.zoom,
    required this.hasOpenWorkspace,
    this.version = kMachVersion,
    required this.onNewProject,
    required this.onOpenFolder,
    required this.onCloneRepository,
    required this.onOpenProject,
    required this.onRemoveRecentProject,
    required this.onSelectTheme,
    required this.onAdjustZoom,
    required this.onResetZoom,
    required this.onOpenSettings,
    required this.onReturnToEditor,
  });

  final List<Map<String, dynamic>> recentProjects;
  final double zoom;
  final bool hasOpenWorkspace;
  final String version;
  final VoidCallback onNewProject;
  final VoidCallback onOpenFolder;
  final VoidCallback onCloneRepository;
  final ValueChanged<String> onOpenProject;
  final ValueChanged<String> onRemoveRecentProject;
  final ValueChanged<String> onSelectTheme;
  final ValueChanged<double> onAdjustZoom;
  final VoidCallback onResetZoom;
  final VoidCallback onOpenSettings;
  final VoidCallback onReturnToEditor;

  @override
  State<MachWelcomeScreen> createState() => _MachWelcomeScreenState();
}

class _MachWelcomeScreenState extends State<MachWelcomeScreen> {
  String _section = 'projects';

  @override
  Widget build(BuildContext context) {
    final tokens = MachTokens.of(context);
    final compact = MediaQuery.sizeOf(context).width < 780;
    return Scaffold(
      key: const Key('mach_welcome_screen'),
      backgroundColor: tokens.canvasBg,
      body: Row(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Material(
            color: tokens.panelBg,
            child: SizedBox(
              width: compact ? 64 : 220,
              child: Padding(
                padding: EdgeInsets.symmetric(horizontal: compact ? 10 : 16),
                child: CustomScrollView(
                  primary: false,
                  slivers: [
                    SliverPadding(
                      padding: const EdgeInsets.only(top: 24),
                      sliver: SliverList.list(
                        children: [
                          if (compact)
                            Center(child: buildMachLogo(tokens, height: 36))
                          else
                            MachBrandLockup(version: widget.version, logoSize: 38, fontSize: 19),
                          const SizedBox(height: 30),
                          for (final (section, label, icon) in const [
                            ('projects', 'Projects', Icons.folder_outlined),
                            ('customize', 'Customize', Icons.palette_outlined),
                            ('shortcuts', 'Shortcuts & Tips', Icons.keyboard_outlined),
                          ])
                            _navItem(
                              tokens,
                              compact,
                              icon,
                              label,
                              () => setState(() => _section = section),
                              active: _section == section,
                            ),
                        ],
                      ),
                    ),
                    SliverFillRemaining(
                      hasScrollBody: false,
                      child: Column(
                        mainAxisAlignment: MainAxisAlignment.end,
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        children: [
                          Divider(color: tokens.borderSubtle, height: 24),
                          _navItem(
                            tokens,
                            compact,
                            Icons.settings_outlined,
                            'All Settings…',
                            widget.onOpenSettings,
                          ),
                          if (widget.hasOpenWorkspace)
                            _navItem(
                              tokens,
                              compact,
                              Icons.arrow_back,
                              'Back to Editor',
                              widget.onReturnToEditor,
                            ),
                          const SizedBox(height: 14),
                        ],
                      ),
                    ),
                  ],
                ),
              ),
            ),
          ),
          VerticalDivider(width: 1, color: tokens.borderSubtle),
          Expanded(
            child: SingleChildScrollView(
              key: ValueKey(_section),
              padding: EdgeInsets.symmetric(horizontal: compact ? 20 : 40, vertical: compact ? 24 : 48),
              child: Align(
                alignment: Alignment.topCenter,
                child: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 820),
                  child: switch (_section) {
                    'customize' => _buildCustomizeSection(tokens),
                    'shortcuts' => _buildShortcutsSection(tokens),
                    _ => _buildProjectsSection(tokens),
                  },
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _navItem(
    MachTokens tokens,
    bool compact,
    IconData icon,
    String label,
    VoidCallback onTap, {
    bool active = false,
  }) {
    final radius = BorderRadius.circular(tokens.cornerRadius * 0.75);
    return Padding(
      padding: const EdgeInsets.only(bottom: 4),
      child: Semantics(
        selected: active,
        button: true,
        child: Tooltip(
          message: compact ? label : '',
          child: Ink(
            decoration: BoxDecoration(color: active ? tokens.selectionBg : null, borderRadius: radius),
            child: InkWell(
              onTap: onTap,
              borderRadius: radius,
              child: Padding(
                padding: const EdgeInsets.all(10),
                child: Row(
                  mainAxisAlignment: MainAxisAlignment.center,
                  children: [
                    Icon(icon, size: 18, color: active ? tokens.textPrimary : tokens.textSecondary),
                    if (!compact) ...[
                      const SizedBox(width: 10),
                      Expanded(
                        child: Text(
                          label,
                          style: TextStyle(
                            color: active ? tokens.textPrimary : tokens.textSecondary,
                            fontWeight: active ? FontWeight.w600 : FontWeight.w500,
                            fontSize: 13,
                          ),
                        ),
                      ),
                    ],
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildProjectsSection(MachTokens tokens) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          'Welcome to Mach',
          style: TextStyle(
            color: tokens.textPrimary,
            fontSize: 28,
            fontWeight: FontWeight.w700,
            letterSpacing: -0.7,
          ),
        ),
        const SizedBox(height: 4),
        Text(
          'Go, Flutter and Java workspaces',
          style: TextStyle(color: tokens.textSecondary, fontSize: 14),
        ),
        const SizedBox(height: 26),
        LayoutBuilder(
          builder: (context, constraints) {
            final stacked = constraints.maxWidth < 570;
            final actions = [
              (
                Icons.add_rounded,
                tokens.accent,
                'New Project',
                'Start from a template',
                widget.onNewProject,
              ),
              (
                Icons.folder_open_outlined,
                tokens.runGreen,
                'Open Folder',
                'Browse local files',
                widget.onOpenFolder,
              ),
              (
                Icons.cloud_download_outlined,
                tokens.syntaxType,
                'Clone Repository',
                'Use a Git URL',
                widget.onCloneRepository,
              ),
            ];
            return Wrap(
              spacing: 12,
              runSpacing: 10,
              children: [
                for (final (icon, color, title, subtitle, action) in actions)
                  SizedBox(
                    width: stacked ? constraints.maxWidth : (constraints.maxWidth - 24) / 3,
                    child: _actionCard(tokens, icon, color, title, subtitle, action, stacked),
                  ),
              ],
            );
          },
        ),
        const SizedBox(height: 32),
        if (widget.recentProjects.isNotEmpty)
          _RecentProjects(
            projects: widget.recentProjects,
            onOpen: widget.onOpenProject,
            onRemove: widget.onRemoveRecentProject,
          )
        else ...[
          Text(
            'GETTING STARTED',
            style: TextStyle(
              fontSize: 11,
              color: tokens.textSecondary,
              fontWeight: FontWeight.w600,
              letterSpacing: 0.7,
            ),
          ),
          const SizedBox(height: 16),
          _onboardingBullet(
            tokens,
            Icons.terminal,
            'Open a project from the terminal',
            'Run mach . in the folder you want to edit.',
          ),
          const SizedBox(height: 16),
          _onboardingBullet(
            tokens,
            Icons.search,
            'Find files, symbols and actions',
            'Press Ctrl+Shift+A in the editor to open Search Everywhere.',
          ),
          const SizedBox(height: 16),
          _onboardingBullet(
            tokens,
            Icons.palette_outlined,
            'Make Mach your own',
            'Choose a theme and adjust the interface size in Customize.',
          ),
        ],
      ],
    );
  }

  Widget _actionCard(
    MachTokens tokens,
    IconData icon,
    Color color,
    String title,
    String subtitle,
    VoidCallback action,
    bool stacked,
  ) {
    final radius = BorderRadius.circular(tokens.cornerRadius);
    final labels = Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      mainAxisSize: MainAxisSize.min,
      children: [
        Text(
          title,
          style: TextStyle(color: tokens.textPrimary, fontSize: 14, fontWeight: FontWeight.w600),
        ),
        const SizedBox(height: 2),
        Text(subtitle, style: TextStyle(color: tokens.textSecondary, fontSize: 12)),
      ],
    );
    final mark = Container(
      width: 34,
      height: 34,
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.12),
        borderRadius: BorderRadius.circular(tokens.cornerRadius * 0.8),
      ),
      child: Icon(icon, size: 21, color: color),
    );
    final arrow = Icon(Icons.arrow_forward_rounded, size: 16, color: tokens.textSecondary);
    return Material(
      color: tokens.panelBg,
      shape: RoundedRectangleBorder(
        borderRadius: radius,
        side: BorderSide(color: tokens.borderSubtle),
      ),
      child: InkWell(
        borderRadius: radius,
        onTap: action,
        hoverColor: tokens.accent.withValues(alpha: 0.08),
        child: Padding(
          padding: EdgeInsets.all(stacked ? 12 : 18),
          child: stacked
              ? Row(
                  children: [
                    mark,
                    const SizedBox(width: 14),
                    Expanded(child: labels),
                    arrow,
                  ],
                )
              : Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(children: [mark, const Spacer(), arrow]),
                    const SizedBox(height: 16),
                    labels,
                  ],
                ),
        ),
      ),
    );
  }

  Widget _onboardingBullet(MachTokens tokens, IconData icon, String title, String desc) {
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        Icon(icon, size: 16, color: tokens.accent),
        const SizedBox(width: 10),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Text(
                title,
                style: TextStyle(color: tokens.textPrimary, fontSize: 12.5, fontWeight: FontWeight.w600),
              ),
              const SizedBox(height: 2),
              Text(desc, style: TextStyle(color: tokens.textSecondary, fontSize: 11.5)),
            ],
          ),
        ),
      ],
    );
  }

  Widget _themePreview(MachTokens theme, MachTokens tokens) {
    final selected = theme.id == tokens.id;
    final radius = BorderRadius.circular(tokens.cornerRadius);
    Widget stroke(double width, Color color) => Container(
      width: width,
      height: 5,
      margin: const EdgeInsets.only(right: 5),
      decoration: BoxDecoration(
        color: color,
        borderRadius: BorderRadius.circular(theme.cornerRadius / 3),
      ),
    );

    return Semantics(
      selected: selected,
      button: true,
      child: Material(
        clipBehavior: Clip.antiAlias,
        color: theme.panelBg,
        shape: RoundedRectangleBorder(
          borderRadius: radius,
          side: BorderSide(
            color: selected ? tokens.accent : tokens.borderSubtle,
            width: selected ? 2 : 1,
          ),
        ),
        child: InkWell(
          onTap: () => widget.onSelectTheme(theme.id),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Ink(
                color: theme.canvasBg,
                height: 82,
                child: Row(
                  children: [
                    Container(
                      width: 30,
                      color: theme.headerBg,
                      child: Column(
                        mainAxisAlignment: MainAxisAlignment.center,
                        children: [
                          Icon(Icons.folder_outlined, size: 14, color: theme.accent),
                          const SizedBox(height: 10),
                          Icon(Icons.play_arrow_outlined, size: 14, color: theme.textSecondary),
                        ],
                      ),
                    ),
                    Expanded(
                      child: FittedBox(
                        alignment: Alignment.centerLeft,
                        fit: BoxFit.scaleDown,
                        child: Padding(
                          padding: const EdgeInsets.symmetric(horizontal: 12),
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Row(
                                children: [
                                  stroke(22, theme.syntaxKeyword),
                                  stroke(36, theme.syntaxFunction),
                                ],
                              ),
                              const SizedBox(height: 8),
                              Row(
                                children: [
                                  const SizedBox(width: 12),
                                  stroke(28, theme.syntaxType),
                                  stroke(44, theme.syntaxString),
                                ],
                              ),
                              const SizedBox(height: 8),
                              Row(
                                children: [
                                  const SizedBox(width: 12),
                                  stroke(24, theme.syntaxKeyword),
                                  stroke(18, theme.syntaxNumber),
                                ],
                              ),
                              const SizedBox(height: 8),
                              stroke(10, theme.textSecondary),
                            ],
                          ),
                        ),
                      ),
                    ),
                  ],
                ),
              ),
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
                child: Row(
                  children: [
                    Expanded(
                      child: Text(
                        theme.displayName,
                        style: TextStyle(
                          color: theme.textPrimary,
                          fontSize: 13,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                    ),
                    if (selected) Icon(Icons.check_circle, color: theme.accent, size: 16),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _buildCustomizeSection(MachTokens tokens) {
    final label = TextStyle(
      color: tokens.textSecondary,
      fontSize: 11,
      fontWeight: FontWeight.w600,
      letterSpacing: 0.7,
    );
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(
          'Customize Appearance',
          style: TextStyle(
            color: tokens.textPrimary,
            fontSize: 26,
            fontWeight: FontWeight.w700,
            letterSpacing: -0.6,
          ),
        ),
        const SizedBox(height: 30),
        Text('COLOR THEME', style: label),
        const SizedBox(height: 12),
        LayoutBuilder(
          builder: (context, constraints) {
            final columns = constraints.maxWidth >= 720
                ? 4
                : constraints.maxWidth >= 340
                ? 2
                : 1;
            return Wrap(
              spacing: 12,
              runSpacing: 12,
              children: [
                for (final theme in MachTokens.all)
                  SizedBox(
                    width: (constraints.maxWidth - (columns - 1) * 12) / columns,
                    child: _themePreview(theme, tokens),
                  ),
              ],
            );
          },
        ),
        const SizedBox(height: 30),
        Text('INTERFACE ZOOM', style: label),
        const SizedBox(height: 12),
        Wrap(
          spacing: 12,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
            Material(
              color: tokens.panelBg,
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(tokens.cornerRadius),
                side: BorderSide(color: tokens.borderSubtle),
              ),
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  IconButton(
                    tooltip: 'Zoom Out',
                    onPressed: () => widget.onAdjustZoom(-0.10),
                    icon: Icon(Icons.remove, color: tokens.textPrimary, size: 18),
                  ),
                  SizedBox(
                    width: 60,
                    child: Text(
                      '${(widget.zoom * 100).round()}%',
                      textAlign: TextAlign.center,
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontFamily: kMachCodeFontFamily,
                        fontSize: 13,
                      ),
                    ),
                  ),
                  IconButton(
                    tooltip: 'Zoom In',
                    onPressed: () => widget.onAdjustZoom(0.10),
                    icon: Icon(Icons.add, color: tokens.textPrimary, size: 18),
                  ),
                ],
              ),
            ),
            TextButton(
              onPressed: widget.onResetZoom,
              child: Text('Reset', style: TextStyle(color: tokens.textPrimary)),
            ),
          ],
        ),
      ],
    );
  }

  Widget _buildShortcutsSection(MachTokens tokens) {
    const List<(String, String)> shortcuts = <(String, String)>[
      ('Ctrl+Shift+A', 'Search Everywhere (Commands, Files, Symbols)'),
      ('Ctrl+Shift+F', 'Find in Files across workspace'),
      ('Ctrl+K', 'Commit staged Git changes'),
      ('Ctrl+Alt+S', 'Open Settings dialog'),
      ('Ctrl+Alt+L', 'Format active buffer (gofmt / Dart)'),
      ('Alt+Enter', 'Quick Fix / Context Actions (Organize Imports, etc.)'),
      ('Ctrl+B', 'Go to Declaration'),
      ('Shift+F6 / F2', 'Rename Symbol across files'),
      ('Alt+1 / Alt+4 / Alt+F12', 'Collapse / expand Project, Bottom, Terminal islands'),
      ('Ctrl+Shift+F12', 'Hide / Restore All Islands'),
    ];
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        Text(
          'Keyboard Shortcuts & Tips',
          style: TextStyle(color: tokens.textPrimary, fontSize: 20, fontWeight: FontWeight.w700),
        ),
        const SizedBox(height: 6),
        Text(
          'Supports IntelliJ, VS Code, GoLand, and Eclipse keymap presets (customizable via Ctrl+Alt+K).',
          style: TextStyle(color: tokens.textSecondary, fontSize: 12.5),
        ),
        const SizedBox(height: 16),
        Container(
          decoration: BoxDecoration(
            color: tokens.panelBg,
            borderRadius: BorderRadius.circular(tokens.cornerRadius),
            border: Border.all(color: tokens.borderSubtle),
          ),
          child: Column(
            children: <Widget>[
              for (int i = 0; i < shortcuts.length; i++)
                Container(
                  padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 9),
                  decoration: BoxDecoration(
                    border: i > 0 ? Border(top: BorderSide(color: tokens.borderSubtle)) : null,
                  ),
                  child: Row(
                    children: <Widget>[
                      SizedBox(
                        width: 180,
                        child: Text(
                          shortcuts[i].$1,
                          style: TextStyle(
                            color: tokens.textPrimary,
                            fontFamily: kMachCodeFontFamily,
                            fontSize: 11.5,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                      ),
                      Expanded(
                        child: Text(
                          shortcuts[i].$2,
                          style: TextStyle(color: tokens.textPrimary, fontSize: 12),
                        ),
                      ),
                    ],
                  ),
                ),
            ],
          ),
        ),
      ],
    );
  }
}

class _RecentProjects extends StatefulWidget {
  const _RecentProjects({required this.projects, required this.onOpen, required this.onRemove});

  final List<Map<String, dynamic>> projects;
  final ValueChanged<String> onOpen;
  final ValueChanged<String> onRemove;

  @override
  State<_RecentProjects> createState() => _RecentProjectsState();
}

class _RecentProjectsState extends State<_RecentProjects> {
  final _filter = TextEditingController();

  @override
  void dispose() {
    _filter.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final tokens = MachTokens.of(context);
    final query = _filter.text.trim().toLowerCase();
    final projects = <(String, String)>[];
    for (final project in widget.projects) {
      final path = project['path'];
      if (path is! String || path.isEmpty) continue;
      final name = project['name'] as String? ?? path.replaceAll('\\', '/').split('/').last;
      if (name.toLowerCase().contains(query) || path.toLowerCase().contains(query)) {
        projects.add((name, path));
      }
    }
    final radius = BorderRadius.circular(tokens.cornerRadius);
    final border = OutlineInputBorder(
      borderRadius: radius,
      borderSide: BorderSide(color: tokens.borderSubtle),
    );
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Row(
          children: [
            Expanded(
              child: Text(
                'Recent projects',
                style: TextStyle(color: tokens.textPrimary, fontSize: 16, fontWeight: FontWeight.w600),
              ),
            ),
            const SizedBox(width: 12),
            Expanded(
              child: Align(
                alignment: Alignment.centerRight,
                child: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 252),
                  child: TextField(
                    key: const Key('mach_recent_project_filter'),
                    controller: _filter,
                    onChanged: (_) => setState(() {}),
                    onSubmitted: (_) {
                      if (projects.isNotEmpty) widget.onOpen(projects.first.$2);
                    },
                    style: TextStyle(color: tokens.textPrimary, fontSize: 13),
                    decoration: InputDecoration(
                      hintText: 'Filter projects',
                      hintStyle: TextStyle(color: tokens.textSecondary),
                      contentPadding: const EdgeInsets.symmetric(vertical: 9),
                      isDense: true,
                      enabledBorder: border,
                      focusedBorder: border.copyWith(borderSide: BorderSide(color: tokens.accent)),
                      prefixIconConstraints: const BoxConstraints(minWidth: 34),
                      prefixIcon: Icon(Icons.search, color: tokens.textSecondary, size: 17),
                      suffixIconConstraints: const BoxConstraints(maxWidth: 34, maxHeight: 32),
                      suffixIcon: _filter.text.isEmpty
                          ? null
                          : IconButton(
                              tooltip: 'Clear filter',
                              onPressed: () => setState(_filter.clear),
                              icon: Icon(Icons.close, size: 16, color: tokens.textSecondary),
                            ),
                    ),
                  ),
                ),
              ),
            ),
          ],
        ),
        const SizedBox(height: 12),
        Material(
          color: tokens.panelBg,
          shape: RoundedRectangleBorder(
            borderRadius: radius,
            side: BorderSide(color: tokens.borderSubtle),
          ),
          clipBehavior: Clip.antiAlias,
          child: Column(
            children: [
              if (projects.isEmpty)
                Padding(
                  padding: const EdgeInsets.all(22),
                  child: Text(
                    'No matching projects',
                    style: TextStyle(color: tokens.textSecondary, fontSize: 13),
                  ),
                ),
              for (final (i, (name, path)) in projects.indexed) ...[
                if (i > 0) Divider(height: 1, color: tokens.borderSubtle),
                InkWell(
                  onTap: () => widget.onOpen(path),
                  child: Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
                    child: Row(
                      children: [
                        Container(
                          width: 36,
                          height: 36,
                          alignment: Alignment.center,
                          decoration: BoxDecoration(color: tokens.selectionBg, borderRadius: radius),
                          child: Text(
                            projectMonogram(name),
                            style: TextStyle(
                              color: tokens.textPrimary,
                              fontSize: 12,
                              fontWeight: FontWeight.w700,
                            ),
                          ),
                        ),
                        const SizedBox(width: 14),
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(
                                name,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: TextStyle(
                                  color: tokens.textPrimary,
                                  fontSize: 14,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                              const SizedBox(height: 2),
                              Tooltip(
                                message: path,
                                child: Text(
                                  path,
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: TextStyle(
                                    color: tokens.textSecondary,
                                    fontFamily: kMachCodeFontFamily,
                                    fontSize: 12,
                                  ),
                                ),
                              ),
                            ],
                          ),
                        ),
                        IconButton(
                          tooltip: 'Remove from Recent Projects',
                          icon: Icon(Icons.close, size: 16, color: tokens.textSecondary),
                          onPressed: () => widget.onRemove(path),
                        ),
                      ],
                    ),
                  ),
                ),
              ],
            ],
          ),
        ),
      ],
    );
  }
}
