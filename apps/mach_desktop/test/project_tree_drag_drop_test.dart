import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets('Project Explorer supports dragging files into folders, dragging back to root, and dragging folders',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // 1. Drag root file `go.mod` onto folder `engine/text`.
    final Finder goModFinder = find.byKey(const Key('mach_tree_item_go.mod'));
    final Finder textDirDrop = find.byKey(const Key('mach_tree_drop_engine/text'));
    expect(goModFinder, findsOneWidget);
    expect(textDirDrop, findsOneWidget);

    final Offset startPos = tester.getCenter(goModFinder);
    final Offset destPos = tester.getCenter(textDirDrop);
    final TestGesture dragToFolder = await tester.startGesture(startPos);
    await tester.pump();
    await dragToFolder.moveTo(destPos);
    await tester.pump();
    await dragToFolder.up();
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('workspace.renameFile'));
    expect(find.byKey(const Key('mach_tree_item_engine/text/go.mod')), findsOneWidget);
    expect(find.byKey(const Key('mach_tree_item_go.mod')), findsNothing);

    // 2. Drag `engine/text/go.mod` back to the empty workspace root drop zone below the tree rows.
    final Finder movedGoMod = find.byKey(const Key('mach_tree_item_engine/text/go.mod'));
    final Finder rootDrop = find.byKey(const Key('mach_project_tree_root_drop'));
    final Rect rootRect = tester.getRect(rootDrop);
    final Offset emptyBottomRoot = Offset(rootRect.center.dx, rootRect.bottom - 20);

    final TestGesture dragToRoot = await tester.startGesture(tester.getCenter(movedGoMod));
    await tester.pump();
    await dragToRoot.moveTo(emptyBottomRoot);
    await tester.pump();
    await dragToRoot.up();
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('mach_tree_item_go.mod')), findsOneWidget);
    expect(find.byKey(const Key('mach_tree_item_engine/text/go.mod')), findsNothing);

    // 3. Drag folder `engine/text` onto folder `apps`.
    final Finder textDirDrag = find.byKey(const Key('mach_tree_item_engine/text'));
    final Finder appsDrop = find.byKey(const Key('mach_tree_drop_apps'));
    expect(textDirDrag, findsOneWidget);
    expect(appsDrop, findsOneWidget);

    final TestGesture dragDir = await tester.startGesture(tester.getCenter(textDirDrag));
    await tester.pump();
    await dragDir.moveTo(tester.getCenter(appsDrop));
    await tester.pump();
    await dragDir.up();
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('mach_tree_item_apps/text')), findsOneWidget);
    expect(find.byKey(const Key('mach_tree_item_engine/text')), findsNothing);
  });
}
