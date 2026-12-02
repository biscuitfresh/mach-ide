import 'package:flutter/material.dart';

import '../theme/mach_tokens.dart';

/// Draggable splitter handle between Mach's persistent tool-window docks and
/// the central editor area.
class DockSplitter extends StatelessWidget {
  const DockSplitter({
    super.key,
    required this.axis,
    required this.onDelta,
    this.onDragEnd,
  });

  /// [Axis.vertical] draws a vertical bar resized horizontally;
  /// [Axis.horizontal] draws a horizontal bar resized vertically.
  final Axis axis;
  final ValueChanged<double> onDelta;
  final VoidCallback? onDragEnd;

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final bool isVertical = axis == Axis.vertical;
    return MouseRegion(
      cursor: isVertical
          ? SystemMouseCursors.resizeLeftRight
          : SystemMouseCursors.resizeUpDown,
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onHorizontalDragUpdate: isVertical ? (DragUpdateDetails d) => onDelta(d.delta.dx) : null,
        onHorizontalDragEnd: isVertical ? (_) => onDragEnd?.call() : null,
        onVerticalDragUpdate: !isVertical ? (DragUpdateDetails d) => onDelta(d.delta.dy) : null,
        onVerticalDragEnd: !isVertical ? (_) => onDragEnd?.call() : null,
        child: SizedBox(
          width: isVertical ? 6.0 : double.infinity,
          height: isVertical ? double.infinity : 6.0,
          child: Center(
            child: Container(
              width: isVertical ? 1.5 : double.infinity,
              height: isVertical ? double.infinity : 1.5,
              color: tokens.borderSubtle,
            ),
          ),
        ),
      ),
    );
  }
}

/// Floating overlay container used when a user detaches a tool window
/// (e.g. Flutter Inspector or Run dock) from the main docking grid.
class FloatingToolWindow extends StatefulWidget {
  const FloatingToolWindow({
    super.key,
    required this.title,
    required this.initialOffset,
    required this.width,
    required this.height,
    required this.onRedock,
    required this.child,
  });

  final String title;
  final Offset initialOffset;
  final double width;
  final double height;
  final VoidCallback onRedock;
  final Widget child;

  @override
  State<FloatingToolWindow> createState() => _FloatingToolWindowState();
}

class _FloatingToolWindowState extends State<FloatingToolWindow> {
  late Offset _offset;

  @override
  void initState() {
    super.initState();
    _offset = widget.initialOffset;
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    return Positioned(
      left: _offset.dx,
      top: _offset.dy,
      child: Material(
        color: tokens.panelBg,
        elevation: 8,
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        child: Container(
          width: widget.width,
          height: widget.height,
          decoration: BoxDecoration(
            color: tokens.panelBg,
            borderRadius: BorderRadius.circular(tokens.cornerRadius),
            border: Border.all(color: tokens.accent),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              GestureDetector(
                onPanUpdate: (DragUpdateDetails d) {
                  setState(() {
                    _offset = Offset(
                      (_offset.dx + d.delta.dx).clamp(8.0, 1600.0),
                      (_offset.dy + d.delta.dy).clamp(8.0, 900.0),
                    );
                  });
                },
                child: Container(
                  height: 30,
                  padding: const EdgeInsets.symmetric(horizontal: 8),
                  decoration: BoxDecoration(
                    color: tokens.headerBg,
                    borderRadius: BorderRadius.vertical(
                      top: Radius.circular(tokens.cornerRadius),
                    ),
                    border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
                  ),
                  child: Row(
                    children: <Widget>[
                      Icon(Icons.drag_indicator, size: 14, color: tokens.textSecondary),
                      const SizedBox(width: 4),
                      Expanded(
                        child: Text(
                          widget.title,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                            color: tokens.textPrimary,
                            fontSize: 11,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                      ),
                      IconButton(
                        tooltip: 'Re-dock ${widget.title}',
                        padding: EdgeInsets.zero,
                        constraints: const BoxConstraints(minWidth: 24, minHeight: 24),
                        icon: Icon(Icons.dock_outlined, size: 15, color: tokens.accent),
                        onPressed: widget.onRedock,
                      ),
                    ],
                  ),
                ),
              ),
              Expanded(
                child: Padding(
                  padding: const EdgeInsets.all(8),
                  child: widget.child,
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
