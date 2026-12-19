import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';
import 'package:mach_desktop/src/shell/agent_workspace_pane.dart';
import 'package:mach_desktop/src/theme/mach_tokens.dart';

void main() {
  testWidgets(
    'First-class Agent plane replaces code viewer, quick-adds detected agents, chats with tool cards, and jumps back to code',
    (WidgetTester tester) async {
      await tester.binding.setSurfaceSize(const Size(1440, 900));
      final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

      await tester.pumpWidget(MachApp(client: client));
      await tester.pumpAndSettle();

      // 1. Top bar exposes the first-class [Code | Agent] mode switcher.
      expect(find.byKey(const Key('mach_code_agent_mode_switcher')), findsOneWidget);
      expect(find.byKey(const Key('mach_mode_agent_btn')), findsOneWidget);

      // 2. Switch to Agent plane -> replaces center Codeviewer island.
      await tester.tap(find.byKey(const Key('mach_mode_agent_btn')));
      await tester.pumpAndSettle();

      expect(find.byKey(const Key('mach_agent_workspace_pane')), findsOneWidget);
      expect(client.dispatchedCommands, contains('agent.discover'));
      expect(client.dispatchedCommands, contains('agent.listThreads'));
      expect(find.text('Mach Agent Workspace'), findsOneWidget);

      // 3. Locally detected Gemini CLI shows a 1-click inline quick-add chip.
      expect(find.byKey(const Key('mach_agent_inline_add_gemini')), findsOneWidget);
      await tester.tap(find.byKey(const Key('mach_agent_inline_add_gemini')));
      await tester.pumpAndSettle();
      expect(client.dispatchedCommands, contains('agent.upsertProvider'));

      // 4. Open Manage / Quick Add Agents dialog and register a custom CLI agent.
      await tester.tap(find.byKey(const Key('mach_agent_add_btn')));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('mach_agent_setup_dialog')), findsOneWidget);
      expect(find.textContaining('Claude Code'), findsWidgets);
      expect(find.textContaining('Codex'), findsWidgets);

      await tester.tap(find.byKey(const Key('mach_agent_setup_tab_custom')));
      await tester.pumpAndSettle();
      await tester.enterText(find.byKey(const Key('mach_custom_agent_name')), 'Local Qwen');
      await tester.enterText(find.byKey(const Key('mach_custom_agent_bin')), '/usr/local/bin/qwen-code');
      final Finder saveBtn = find.byKey(const Key('mach_custom_agent_save_btn'));
      await tester.ensureVisible(saveBtn);
      await tester.pumpAndSettle();
      await tester.tap(saveBtn);
      await tester.pumpAndSettle();
      expect(find.textContaining('Local Qwen'), findsWidgets);

      await tester.tap(find.byKey(const Key('mach_agent_setup_done_btn')));
      await tester.pumpAndSettle();

      // 5. Attach active file and send a prompt in the Agent plane.
      final Finder attachActive = find.byKey(const Key('mach_agent_attach_active_btn'));
      if (attachActive.evaluate().isNotEmpty) {
        await tester.tap(attachActive);
        await tester.pumpAndSettle();
      }
      await tester.enterText(
        find.byKey(const Key('mach_agent_prompt_input')),
        'Explain how Mach commands are dispatched',
      );
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('mach_agent_send_btn')));
      await tester.pumpAndSettle();

      expect(client.dispatchedCommands, contains('agent.send'));
      expect(find.textContaining('Explain how Mach commands are dispatched'), findsWidgets);
      expect(find.text('Reasoning trace'), findsOneWidget);
      expect(find.text('Read'), findsOneWidget);

      // 6. Switch back to Code viewer via the Agent header's Code button.
      await tester.tap(find.byKey(const Key('mach_agent_back_to_code_btn')));
      await tester.pumpAndSettle();

      // Code viewer is back onstage and Agent workspace is offstage.
      expect(find.byKey(const Key('mach_agent_workspace_pane')), findsNothing);
    },
  );

  testWidgets(
    'Left stripe AI Agent Workspace icon toggles Agent plane without overflow on compact screens',
    (WidgetTester tester) async {
      await tester.binding.setSurfaceSize(const Size(960, 720));
      final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

      await tester.pumpWidget(MachApp(client: client));
      await tester.pumpAndSettle();

      await tester.tap(find.byKey(const Key('mach_mode_agent_btn')));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('mach_agent_workspace_pane')), findsOneWidget);

      // Switch back to Code viewer via the left rail mode switcher.
      await tester.tap(find.byKey(const Key('mach_mode_code_btn')));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('mach_agent_workspace_pane')), findsNothing);
    },
  );

  testWidgets(
    'Starters create editable drafts and the composer switches agents, models and permissions',
    (tester) async {
      final client = FallbackPreviewEngineClient();
      await showPane(tester, client);
      await tester.tap(find.text('Review changes'));
      await tester.pumpAndSettle();
      expect(client.dispatchedCommands, isNot(contains('agent.send')));
      final field = find.byKey(const Key('mach_agent_prompt_input'));
      expect(tester.widget<TextField>(field).controller!.text, contains('uncommitted changes'));

      Future<void> select(String menu, String option) async {
        await tester.tap(find.byKey(Key('mach_agent_${menu}_dropdown')));
        await tester.pumpAndSettle();
        await tester.tap(find.text(option).last);
        await tester.pumpAndSettle();
      }

      await select('provider', 'Codex');
      await select('model', 'GPT-6.2-Sol');
      await select('permission', 'Auto-edit');
      await tester.tap(field);
      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.pumpAndSettle();
      expect(client.dispatchedCommands.where((id) => id == 'agent.send'), hasLength(1));
      expect(find.text('GPT-6.2-Sol'), findsWidgets);
      expect(find.text('Auto-edit'), findsOneWidget);
      expect(tester.widget<TextField>(field).controller!.text, isEmpty);
    },
  );

  testWidgets('Compact history overlays the chat and reopens a previous conversation', (tester) async {
    final client = FallbackPreviewEngineClient();
    await showPane(tester, client, width: 340);
    final field = find.byKey(const Key('mach_agent_prompt_input'));
    await tester.tap(find.byKey(const Key('mach_agent_attach_active_btn')));
    await tester.pumpAndSettle();
    await tester.enterText(field, 'Review this file');
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_agent_send_btn')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_agent_new_thread_btn')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_agent_history_btn')));
    await tester.pumpAndSettle();
    expect(find.text('Chat history'), findsOneWidget);
    await tester.tap(find.text('Review this file'));
    await tester.pumpAndSettle();
    expect(find.text('Chat history'), findsNothing);
    expect(find.text('Reasoning trace'), findsOneWidget);
    expect(client.dispatchedCommands, contains('agent.getThread'));
  });

  testWidgets('An empty setup offers local agents before showing the composer', (tester) async {
    final client = FallbackPreviewEngineClient();
    for (final id in ['claude', 'codex']) {
      await client.dispatchCommand('agent.removeProvider', {'id': id});
    }
    await showPane(tester, client);
    expect(find.text('Connect a coding agent'), findsOneWidget);
    expect(find.byKey(const Key('mach_agent_prompt_input')), findsNothing);
    await tester.tap(find.byKey(const Key('mach_agent_inline_add_gemini')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_agent_prompt_input')), findsOneWidget);
    expect(find.text('Gemini CLI'), findsOneWidget);
  });

  testWidgets('Antigravity quick-add selects agy and sends with the chosen model', (tester) async {
    final client = FallbackPreviewEngineClient();
    await showPane(tester, client);
    await tester.tap(find.byKey(const Key('mach_agent_inline_add_antigravity')));
    await tester.pumpAndSettle();
    expect(find.text('Antigravity'), findsOneWidget);
    expect(find.text('Default model'), findsOneWidget);
    await tester.tap(find.byKey(const Key('mach_agent_model_dropdown')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('gemini-4-neon-high'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('mach_agent_prompt_input')), 'Explain this project');
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_agent_send_btn')));
    await tester.pumpAndSettle();
    expect(find.text('Antigravity'), findsNWidgets(2));
    expect(find.text('gemini-4-neon-high'), findsNWidgets(2));
  });

  for (final choice in ['Allow once', 'Deny', 'Stop reply']) {
    testWidgets('Antigravity permission request supports $choice', (tester) async {
      final client = _PermissionClient();
      await showPane(tester, client, width: 340);
      await tester.ensureVisible(find.byKey(const Key('mach_agent_inline_add_antigravity')));
      await tester.tap(find.byKey(const Key('mach_agent_inline_add_antigravity')));
      await tester.pumpAndSettle();
      await tester.enterText(find.byKey(const Key('mach_agent_prompt_input')), 'Review changes');
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('mach_agent_send_btn')));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 200));
      await tester.pump();
      expect(client.interactive, isTrue);
      expect(find.text('git status && git log -n 10 --oneline'), findsOneWidget);
      await tester.tap(find.text(choice));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 200));
      await tester.pumpAndSettle();
      if (choice == 'Stop reply') {
        expect(client.decisions, isEmpty);
        expect(client.dispatchedCommands, contains('agent.stop'));
      } else {
        expect(client.decisions, [
          {
            'threadId': client.threadId,
            'runId': 'run-1',
            'requestId': 'ask-1',
            'decision': choice == 'Allow once' ? 'allow-once' : 'deny',
          },
        ]);
      }
      expect(find.text('Allow once'), findsNothing);
      expect(find.byKey(const Key('mach_agent_prompt_input')), findsOneWidget);
    });
  }

  testWidgets('Model picker shows main models, expands overflow models, and sends chosen effort', (tester) async {
    final client = FallbackPreviewEngineClient();
    await showPane(tester, client);
    await tester.tap(find.byKey(const Key('mach_agent_model_dropdown')));
    await tester.pumpAndSettle();
    expect(find.text('Opus 5.5'), findsOneWidget);
    expect(find.text('Sonnet 5.5'), findsOneWidget);
    expect(find.text('Sonnet 4.6'), findsNothing);
    expect(find.text('More models (1)…'), findsOneWidget);

    await tester.tap(find.text('More models (1)…'));
    await tester.pumpAndSettle();
    expect(find.text('Sonnet 4.6'), findsOneWidget);
    await tester.tap(find.text('Opus 5.5'));
    await tester.pumpAndSettle();

    await tester.tap(find.byKey(const Key('mach_agent_effort_dropdown')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('High'));
    await tester.pumpAndSettle();

    await tester.enterText(find.byKey(const Key('mach_agent_prompt_input')), 'Deep dive');
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_agent_send_btn')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('agent.send'));
  });

  testWidgets('Failed sends retain the draft and its attached file', (tester) async {
    await showPane(tester, _FailingSendClient());
    final field = find.byKey(const Key('mach_agent_prompt_input'));
    await tester.tap(find.byKey(const Key('mach_agent_attach_active_btn')));
    await tester.pumpAndSettle();
    await tester.enterText(field, 'Check the error handling');
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_agent_send_btn')));
    await tester.pumpAndSettle();
    expect(find.textContaining('Send failed'), findsOneWidget);
    expect(tester.widget<TextField>(field).controller!.text, 'Check the error handling');
    expect(find.byTooltip('Remove $longPath'), findsOneWidget);
  });
}

const longPath = 'lib/features/workspace/this_is_a_very_long_filename_for_testing_agent_layouts.dart';

Future<void> showPane(WidgetTester tester, MachEngineClient client, {double width = 800}) async {
  await tester.binding.setSurfaceSize(Size(width, 580));
  addTearDown(() => tester.binding.setSurfaceSize(null));
  await tester.pumpWidget(
    MaterialApp(
      theme: MachTokens.islandsLight.toThemeData(),
      home: MachAgentWorkspacePane(
        client: client,
        workspaceDir: null,
        activeFilePath: longPath,
        workspaceFiles: const [longPath],
        uiFontSize: 14,
        onSwitchToCode: () {},
        onOpenFileInCode: (String path, {int? line}) async {},
      ),
    ),
  );
  await tester.pumpAndSettle();
}

class _FailingSendClient extends FallbackPreviewEngineClient {
  @override
  Future<dynamic> dispatchCommand(String id, Map<String, dynamic> params) {
    if (id == 'agent.send') throw StateError('Agent unavailable');
    return super.dispatchCommand(id, params);
  }
}

class _PermissionClient extends FallbackPreviewEngineClient {
  final decisions = <Map<String, dynamic>>[];
  bool interactive = false;
  String? threadId;

  @override
  Future<dynamic> dispatchCommand(String id, Map<String, dynamic> params) async {
    if (id == 'agent.respondPermission') {
      decisions.add(params);
      return {'decision': params['decision']};
    }
    final result = await super.dispatchCommand(id, params);
    if (id == 'agent.send' || (id == 'agent.poll' && decisions.isEmpty)) {
      if (id == 'agent.send') {
        interactive = params['interactivePermissions'] == true;
        threadId = result['thread']['id'] as String;
      }
      result['thread']['running'] = true;
      result['running'] = true;
      result['runId'] = 'run-1';
      if (id == 'agent.poll') {
        result['permission'] = <String, dynamic>{
          'id': 'ask-1',
          'details': 'git status && git log -n 10 --oneline',
          'canAllowOnce': true,
        };
      }
    }
    return result;
  }
}
