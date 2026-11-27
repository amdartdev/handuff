import 'dart:async';

import 'package:flutter/material.dart';

import 'companion_view.dart';
import 'companion_view_model.dart';
import 'companion_theme.dart';

class CompanionApp extends StatefulWidget {
  const CompanionApp({super.key, required this.viewModel});
  final CompanionViewModel viewModel;

  @override
  State<CompanionApp> createState() => _CompanionAppState();
}

class _CompanionAppState extends State<CompanionApp> {
  @override
  void initState() {
    super.initState();
    unawaited(widget.viewModel.initialize());
  }

  @override
  void dispose() {
    widget.viewModel.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => MaterialApp(
    title: 'Handuff Companion',
    debugShowCheckedModeBanner: false,
    theme: companionTheme(),
    home: CompanionView(model: widget.viewModel),
  );
}
