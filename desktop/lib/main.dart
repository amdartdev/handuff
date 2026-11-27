import 'dart:io';

import 'package:flutter/material.dart';

import 'data/local_handuff_repository.dart';
import 'platform/windows_platform.dart';
import 'ui/companion_app.dart';
import 'ui/companion_view_model.dart';

void main(List<String> args) {
  WidgetsFlutterBinding.ensureInitialized();
  final executable = args.isEmpty
      ? File.fromUri(
          Uri.file(Platform.resolvedExecutable).resolve('handuff.exe'),
        ).path
      : File(args.first).absolute.path;
  final platform = WindowsPlatform();
  final repository = LocalHanduffRepository(
    executable,
    platform.superviseProcess,
  );
  runApp(CompanionApp(viewModel: CompanionViewModel(repository, platform)));
}
