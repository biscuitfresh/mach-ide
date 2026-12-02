# UI design system

## Themes (`apps/mach_desktop/lib/src/theme/mach_tokens.dart`)

| Theme ID | Display Name | Intent |
|---|---|---|
| `islands-dark` | Islands Dark *(default)* | Modern JetBrains Islands-inspired dark workspace: deep slate canvas (`#16181D`), elevated rounded tool-window islands (`#1E2028`, `8 px` radius), crisp blue accent (`#4C8DFF`) |
| `darcula` | Darcula Classic | Classic IntelliJ/GoLand charcoal palette (`#1E1F22` editor, `#2B2D30` docks, `4 px` radius), warm amber/orange Go & Dart syntax tokens |
| `islands-light` | Islands Light | High-clarity daylight workspace: pure white editor (`#FFFFFF`) framed by cool grey tool islands (`#F4F6FA`) |
| `high-contrast` | High Contrast | Accessibility-first obsidian surfaces (`#090B0E`) with high-luminance borders and `> 12:1` text contrast |

Every theme is audited automatically by `apps/mach_desktop/test/theme_contrast_test.dart`: **both `textPrimary` and `textSecondary` MUST maintain `≥ 4.5:1` WCAG 2.1 contrast** against `canvasBg`, `panelBg`, `headerBg`, `statusBarBg`, and `activeLineBg`.

## Rules

1. **Zero hardcoded colors in widgets.** Always read `final tokens = MachTokens.of(context);`.
2. **Code rendering uses `CodeCanvas` (`LeafRenderObjectWidget`), never `TextField`.** `CodeCanvasRenderBox` lays out only visible `DisplayLineDto` rows through `ui.ParagraphBuilder` and exposes `SemanticsConfiguration` with explicit `TextDirection.ltr`.
3. **IntelliJ layout grammar:**
   - **Top Header Bar (`42 pt`):** Brand mark, workspace + active SDK summary (`Go 1.26 + Flutter 3.44`), Run Configuration selector (including Compound Go + Flutter stacks), Run `▶`, Hot Reload `⚡`, Search Everywhere, and Theme switcher.
   - **Left Tool Stripe (`36 pt`) + Project Dock:** Polyglot module tree (`Alt+1`).
   - **Center Island:** Tab strip + `CodeCanvas` with a `68 pt` line-number and actionable run-icon gutter.
   - **Right Dock:** Flutter Widget Inspector (`Widget Tree ↔ Source`).
   - **Bottom Dock (`Alt+4`) + Status Bar (`24 pt`):** Run/Problems/Local History output, `machd` connection indicator, `Ln:Col`, encoding, and active theme.
4. **Commands only:** Toolbar buttons, menu items, and keyboard shortcuts (`Ctrl+Shift+A` Search Everywhere, `Alt+1` Project, `Alt+4` Run) dispatch canonical `CommandId`s.
