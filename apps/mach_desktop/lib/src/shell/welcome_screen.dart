import 'package:flutter/material.dart';

import '../theme/mach_tokens.dart';

/// Current Mach IDE display version shown in the Welcome Screen, splash, and headers.
const String kMachVersion = '0.2.0';

/// Reusable Mach supersonic wing logo framed in an obsidian badge so the
/// glowing emblem always stays crisp across light and dark themes.
Widget buildMachLogo(
  MachTokens tokens, {
  double height = 24,
  bool framed = true,
}) {
  final double pad = framed ? (height * 0.14).clamp(2.5, 9.0) : 0.0;
  final double innerSize = (height - pad * 2).clamp(10.0, height);
  final Widget mark = Image.asset(
    'assets/logo.png',
    width: innerSize,
    height: innerSize,
    fit: BoxFit.contain,
    filterQuality: FilterQuality.high,
    errorBuilder: (_, _, _) => Icon(
      Icons.bolt,
      size: innerSize,
      color: framed ? tokens.brandTileAccent : tokens.accent,
    ),
  );
  if (!framed) return mark;
  final double radius = (height * 0.25).clamp(5.0, 14.0);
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

/// Canonical Mach brand lockup: `<Logo> Mach v0.2.0` with optional subtitle.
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
    final Color dividerColor = onDarkSurface
        ? tokens.brandTileBorder
        : tokens.borderSubtle;
    final Color pillBg = onDarkSurface
        ? tokens.brandTileAccent.withValues(alpha: 0.14)
        : tokens.accent.withValues(alpha: 0.12);
    final Color pillBorder = onDarkSurface
        ? tokens.brandTileAccent.withValues(alpha: 0.45)
        : tokens.accent.withValues(alpha: 0.40);
    final Color pillText = onDarkSurface ? tokens.brandTileAccent : tokens.accent;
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
          Container(
            width: 1,
            height: dividerHeight,
            color: dividerColor,
          ),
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
                        borderRadius: BorderRadius.circular(5),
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

/// Sleek always-dark obsidian brand card housing `<Logo> Mach v0.2.0`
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
            if (trailing != null) ...<Widget>[
              const SizedBox(width: 12),
              trailing!,
            ],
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
  String _section = 'projects'; // 'projects' | 'customize' | 'shortcuts'

  static String _monogram(String name) {
    final List<String> parts =
        name.trim().split(RegExp(r'[\s_\-]+')).where((String p) => p.isNotEmpty).toList();
    if (parts.length >= 2) {
      return '${parts[0][0]}${parts[1][0]}'.toUpperCase();
    }
    if (name.length >= 2) return name.substring(0, 2).toUpperCase();
    return name.isEmpty ? 'MA' : name.toUpperCase();
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    return Scaffold(
      key: const Key('mach_welcome_screen'),
      backgroundColor: tokens.canvasBg,
      body: Row(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          // ── Left Navigation Sidebar ────────────────────────────────────
          Container(
            width: 224,
            decoration: BoxDecoration(
              color: tokens.panelBg,
              border: Border(right: BorderSide(color: tokens.borderSubtle)),
            ),
            padding: const EdgeInsets.all(16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: <Widget>[
                MachBrandLockup(
                  version: widget.version,
                  subtitle: 'Go & Flutter IDE',
                  logoSize: 32,
                  fontSize: 15,
                  mainAxisSize: MainAxisSize.max,
                ),
                const SizedBox(height: 22),
                _navItem(
                  tokens,
                  id: 'projects',
                  icon: Icons.folder_outlined,
                  label: 'Projects',
                ),
                const SizedBox(height: 4),
                _navItem(
                  tokens,
                  id: 'customize',
                  icon: Icons.palette_outlined,
                  label: 'Customize',
                ),
                const SizedBox(height: 4),
                _navItem(
                  tokens,
                  id: 'shortcuts',
                  icon: Icons.keyboard_outlined,
                  label: 'Shortcuts & Tips',
                ),
                const Spacer(),
                Divider(color: tokens.borderSubtle, height: 16),
                InkWell(
                  borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                  onTap: widget.onOpenSettings,
                  child: Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 7),
                    child: Row(
                      children: <Widget>[
                        Icon(Icons.settings_outlined, size: 15, color: tokens.textSecondary),
                        const SizedBox(width: 8),
                        Expanded(
                          child: Text(
                            'All Settings…',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(color: tokens.textSecondary, fontSize: 12),
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
                if (widget.hasOpenWorkspace) ...<Widget>[
                  const SizedBox(height: 4),
                  InkWell(
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                    onTap: widget.onReturnToEditor,
                    child: Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 7),
                      child: Row(
                        children: <Widget>[
                          Icon(Icons.arrow_back, size: 15, color: tokens.accent),
                          const SizedBox(width: 8),
                          Expanded(
                            child: Text(
                              'Back to Editor',
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: TextStyle(
                                color: tokens.accent,
                                fontSize: 12,
                                fontWeight: FontWeight.w600,
                              ),
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ],
              ],
            ),
          ),

          // ── Main Content Pane ──────────────────────────────────────────
          Expanded(
            child: SingleChildScrollView(
              padding: const EdgeInsets.symmetric(horizontal: 36, vertical: 30),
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
        ],
      ),
    );
  }

  Widget _navItem(
    MachTokens tokens, {
    required String id,
    required IconData icon,
    required String label,
  }) {
    final bool active = _section == id;
    return InkWell(
      borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.5),
      onTap: () => setState(() => _section = id),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
        decoration: BoxDecoration(
          color: active ? tokens.selectionBg : Colors.transparent,
          borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.5),
          border: Border.all(color: active ? tokens.accent.withValues(alpha: 0.6) : Colors.transparent),
        ),
        child: Row(
          children: <Widget>[
            Icon(icon, size: 16, color: active ? tokens.accent : tokens.textSecondary),
            const SizedBox(width: 9),
            Expanded(
              child: Text(
                label,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  color: active ? tokens.textPrimary : tokens.textSecondary,
                  fontSize: 12.5,
                  fontWeight: active ? FontWeight.w600 : FontWeight.w500,
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildProjectsSection(MachTokens tokens) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        MachBrandBanner(
          title: 'Welcome to Mach',
          version: widget.version,
          subtitle:
              'Native Go & Flutter workspace with instant AST intelligence, 120 Hz canvas, and built-in Git 3-way merge.',
          logoSize: 52,
          fontSize: 22,
          padding: const EdgeInsets.symmetric(horizontal: 22, vertical: 16),
          expand: true,
        ),
        const SizedBox(height: 22),

        // Primary Action Cards
        Wrap(
          spacing: 12,
          runSpacing: 12,
          children: <Widget>[
            _actionCard(
              tokens,
              icon: Icons.add_box_outlined,
              iconColor: tokens.accent,
              title: 'New Project',
              subtitle: 'Go CLI, HTTP API, Flutter app, or polyglot workspace',
              onTap: widget.onNewProject,
            ),
            _actionCard(
              tokens,
              icon: Icons.folder_open_outlined,
              iconColor: tokens.runGreen,
              title: 'Open Folder',
              subtitle: 'Open an existing Go module, Flutter app, or repo',
              onTap: widget.onOpenFolder,
            ),
            _actionCard(
              tokens,
              icon: Icons.cloud_download_outlined,
              iconColor: tokens.accent,
              title: 'Clone Repository',
              subtitle: 'Clone a Git repository URL into a local workspace',
              onTap: widget.onCloneRepository,
            ),
          ],
        ),
        const SizedBox(height: 28),

        Text(
          widget.recentProjects.isNotEmpty ? 'RECENT PROJECTS' : 'GETTING STARTED',
          style: TextStyle(
            color: tokens.textSecondary,
            fontSize: 11,
            fontWeight: FontWeight.w600,
            letterSpacing: 0.5,
          ),
        ),
        const SizedBox(height: 10),

        if (widget.recentProjects.isEmpty)
          Container(
            padding: const EdgeInsets.all(16),
            decoration: BoxDecoration(
              color: tokens.panelBg,
              borderRadius: BorderRadius.circular(tokens.cornerRadius),
              border: Border.all(color: tokens.borderSubtle),
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                _onboardingBullet(
                  tokens,
                  Icons.terminal,
                  'Launch from any terminal',
                  'Run `mach .` inside any Go or Flutter directory to open it immediately.',
                ),
                const SizedBox(height: 10),
                _onboardingBullet(
                  tokens,
                  Icons.auto_fix_high,
                  'Go & Flutter ready out of the box',
                  'Auto-formats Go on save, organizes imports, and auto-discovers tests & Flutter targets.',
                ),
                const SizedBox(height: 10),
                _onboardingBullet(
                  tokens,
                  Icons.merge_type,
                  'Built-in Git studio',
                  'Inspect hunks, switch/merge branches from the top bar, and resolve 3-way merge conflicts visually.',
                ),
              ],
            ),
          )
        else
          Column(
            children: <Widget>[
              for (final Map<String, dynamic> proj in widget.recentProjects)
                _recentProjectCard(tokens, proj),
            ],
          ),
      ],
    );
  }

  Widget _actionCard(
    MachTokens tokens, {
    required IconData icon,
    required Color iconColor,
    required String title,
    required String subtitle,
    required VoidCallback onTap,
  }) {
    return SizedBox(
      width: 248,
      child: InkWell(
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        onTap: onTap,
        child: Container(
          padding: const EdgeInsets.all(14),
          decoration: BoxDecoration(
            color: tokens.panelBg,
            borderRadius: BorderRadius.circular(tokens.cornerRadius),
            border: Border.all(color: tokens.borderSubtle),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Container(
                width: 32,
                height: 32,
                alignment: Alignment.center,
                decoration: BoxDecoration(
                  color: iconColor.withValues(alpha: 0.14),
                  borderRadius: BorderRadius.circular(7),
                ),
                child: Icon(icon, size: 18, color: iconColor),
              ),
              const SizedBox(height: 10),
              Text(
                title,
                style: TextStyle(
                  color: tokens.textPrimary,
                  fontSize: 13.5,
                  fontWeight: FontWeight.w600,
                ),
              ),
              const SizedBox(height: 4),
              Text(
                subtitle,
                style: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
              ),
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
                style: TextStyle(
                  color: tokens.textPrimary,
                  fontSize: 12.5,
                  fontWeight: FontWeight.w600,
                ),
              ),
              const SizedBox(height: 2),
              Text(desc, style: TextStyle(color: tokens.textSecondary, fontSize: 11.5)),
            ],
          ),
        ),
      ],
    );
  }

  Widget _recentProjectCard(MachTokens tokens, Map<String, dynamic> proj) {
    final String path = (proj['path'] as String?) ?? '';
    final String name = (proj['name'] as String?) ?? path.split('/').last;
    return Container(
      margin: const EdgeInsets.only(bottom: 8),
      decoration: BoxDecoration(
        color: tokens.panelBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.5),
        border: Border.all(color: tokens.borderSubtle),
      ),
      child: InkWell(
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.5),
        onTap: () => widget.onOpenProject(path),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
          child: Row(
            children: <Widget>[
              Container(
                width: 30,
                height: 30,
                alignment: Alignment.center,
                decoration: BoxDecoration(
                  color: tokens.accent.withValues(alpha: 0.16),
                  borderRadius: BorderRadius.circular(6),
                ),
                child: Text(
                  _monogram(name),
                  style: TextStyle(
                    color: tokens.accent,
                    fontSize: 11,
                    fontWeight: FontWeight.w700,
                  ),
                ),
              ),
              const SizedBox(width: 12),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    Text(
                      name,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontSize: 13,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                    Text(
                      path,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: tokens.textSecondary,
                        fontFamily: kMachCodeFontFamily,
                        fontSize: 11,
                      ),
                    ),
                  ],
                ),
              ),
              IconButton(
                tooltip: 'Remove from Recent Projects',
                padding: EdgeInsets.zero,
                constraints: const BoxConstraints(minWidth: 26, minHeight: 26),
                icon: Icon(Icons.close, size: 15, color: tokens.textSecondary),
                onPressed: () => widget.onRemoveRecentProject(path),
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _buildCustomizeSection(MachTokens tokens) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        Text(
          'Customize Appearance',
          style: TextStyle(
            color: tokens.textPrimary,
            fontSize: 20,
            fontWeight: FontWeight.w700,
          ),
        ),
        const SizedBox(height: 6),
        Text(
          'Pick a color theme and UI scale. Every theme enforces >= 4.5:1 WCAG contrast.',
          style: TextStyle(color: tokens.textSecondary, fontSize: 12.5),
        ),
        const SizedBox(height: 18),
        Text(
          'COLOR THEME',
          style: TextStyle(
            color: tokens.textSecondary,
            fontSize: 11,
            fontWeight: FontWeight.w600,
          ),
        ),
        const SizedBox(height: 8),
        Wrap(
          spacing: 10,
          runSpacing: 10,
          children: <Widget>[
            for (final MachTokens theme in MachTokens.all)
              InkWell(
                borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.5),
                onTap: () => widget.onSelectTheme(theme.id),
                child: Container(
                  width: 175,
                  padding: const EdgeInsets.all(10),
                  decoration: BoxDecoration(
                    color: theme.panelBg,
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.5),
                    border: Border.all(
                      width: theme.id == tokens.id ? 2 : 1,
                      color: theme.id == tokens.id ? tokens.accent : tokens.borderSubtle,
                    ),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: <Widget>[
                      Row(
                        children: <Widget>[
                          Container(
                            width: 12,
                            height: 12,
                            decoration: BoxDecoration(
                              color: theme.canvasBg,
                              shape: BoxShape.circle,
                              border: Border.all(color: theme.borderSubtle),
                            ),
                          ),
                          const SizedBox(width: 5),
                          Container(
                            width: 12,
                            height: 12,
                            decoration: BoxDecoration(
                              color: theme.accent,
                              shape: BoxShape.circle,
                            ),
                          ),
                          const SizedBox(width: 5),
                          Container(
                            width: 12,
                            height: 12,
                            decoration: BoxDecoration(
                              color: theme.runGreen,
                              shape: BoxShape.circle,
                            ),
                          ),
                        ],
                      ),
                      const SizedBox(height: 8),
                      Text(
                        theme.displayName,
                        style: TextStyle(
                          color: theme.textPrimary,
                          fontSize: 12,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                    ],
                  ),
                ),
              ),
          ],
        ),
        const SizedBox(height: 22),
        Text(
          'INTERFACE ZOOM',
          style: TextStyle(
            color: tokens.textSecondary,
            fontSize: 11,
            fontWeight: FontWeight.w600,
          ),
        ),
        const SizedBox(height: 8),
        Row(
          children: <Widget>[
            OutlinedButton(
              onPressed: () => widget.onAdjustZoom(-0.10),
              child: Text('−', style: TextStyle(color: tokens.textPrimary)),
            ),
            const SizedBox(width: 10),
            Text(
              '${(widget.zoom * 100).round()}%',
              style: TextStyle(
                color: tokens.textPrimary,
                fontFamily: kMachCodeFontFamily,
                fontSize: 13,
                fontWeight: FontWeight.w600,
              ),
            ),
            const SizedBox(width: 10),
            OutlinedButton(
              onPressed: () => widget.onAdjustZoom(0.10),
              child: Text('+', style: TextStyle(color: tokens.textPrimary)),
            ),
            const SizedBox(width: 10),
            TextButton(
              onPressed: widget.onResetZoom,
              child: Text('Reset', style: TextStyle(color: tokens.accent)),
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
          style: TextStyle(
            color: tokens.textPrimary,
            fontSize: 20,
            fontWeight: FontWeight.w700,
          ),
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
                            color: tokens.accent,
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
