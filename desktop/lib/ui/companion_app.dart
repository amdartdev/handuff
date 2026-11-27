import 'dart:async';

import 'package:flutter/material.dart';

import 'companion_view.dart';
import 'companion_view_model.dart';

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
    theme: ThemeData(
      colorScheme: ColorScheme.fromSeed(seedColor: const Color(0xff22684f)),
      scaffoldBackgroundColor: const Color(0xfff4f6f1),
      useMaterial3: true,
      cardTheme: const CardThemeData(
        color: Colors.white,
        margin: EdgeInsets.zero,
      ),
    ),
    home: CompanionView(model: widget.viewModel),
  );
}
