# UI design system

## Themes (`apps/mach_desktop/lib/src/theme/mach_tokens.dart`)

| Theme ID | Display Name | Intent |
|---|---|---|
| `islands-dark` | Islands Dark *(default)* | Modern JetBrains Islands-inspired dark workspace: deep slate canvas (`#16181D`), elevated rounded tool-window islands (`#1E2028`, `8 px` radius), crisp blue accent (`#4C8DFF`) |
| `darcula` | Darcula Classic | Classic IntelliJ/GoLand charcoal palette (`#1E1F22` editor, `#2B2D30` docks, `4 px` radius), warm amber/orange Go & Dart syntax tokens |
| `islands-light` | Islands Light | High-clarity daylight workspace: pure white editor (`#FFFFFF`) framed by cool grey tool islands (`#F4F6FA`) |
| `high-contrast` | High Contrast | Accessibility-first obsidian surfaces (`#090B0E`) with high-luminance borders and `> 12:1` text contrast |

Every theme is audited automatically by `apps/mach_desktop/test/theme_contrast_test.dart`: **both `textPrimary` and `textSecondary` MUST maintain `≥ 4.5:1` WCAG 2.1 contrast** against `canvasBg`, `panelBg`, `headerBg`, `statusBarBg`, `activeLineBg`, `selectionBg`, and `foldBadgeBg`.

## Rules

1. **Zero hardcoded colors in widgets.** Always read `final tokens = MachTokens.of(context);`.
2. **Code rendering uses `InteractiveCodeEditor` + `CodeCanvas` (`LeafRenderObjectWidget`), never `TextField`.** `CodeCanvasRenderBox` lays out only visible `DisplayLineDto` rows through an LRU-cached `ui.ParagraphBuilder` pipeline (`<= 8 ms` p99 on `50,000`-line buffers), supports desktop IME `TextInputClient`, multi-cursor carets, rectangular selections, vector fold chevrons, and soft wrap, and exposes `SemanticsConfiguration` with explicit `TextDirection.ltr` and zero keyboard focus traps (`Tab`/`Shift+Tab` traverse normally; `Esc` exits editor focus).
3. **IntelliJ layout grammar (persisted in `.mach/layout.json`):**
   - **Top Header Bar (`42 pt`):** Brand mark, workspace + active SDK summary (`Go 1.26 + Flutter 3.44`), Run Configuration selector (including Compound Go + Flutter stacks), Run `▶`, Hot Reload `⚡`, Vertical Split (`Ctrl+Shift+\`), Search Everywhere, and Theme switcher.
   - **Left Tool Stripe (`36 pt`) + Resizable Project Dock:** Clickable polyglot workspace tree (`Alt+1`).
   - **Center Island:** Tab strip with live Soft Wrap (`0` ↔ `80`) toggle + single or side-by-side vertically split `InteractiveCodeEditor` panes with an `84 pt` line-number, fold-chevron, and actionable run-icon gutter.
   - **Right Dock (Resizable & Detachable):** Flutter Widget Inspector (`Widget Tree ↔ Source`) with one-click floating detach/re-dock.
   - **Bottom Dock (Resizable & Detachable, `Alt+4`) + Status Bar (`24 pt`):** Run/Problems/Local History output, `machd` connection indicator, caret count / `Ln:Col`, encoding, and active theme.
4. **Commands only:** Toolbar buttons, menu items, and keyboard shortcuts (`Ctrl+Shift+A` Search Everywhere, `Alt+1` Project, `Alt+4` Run) dispatch canonical `CommandId`s.
