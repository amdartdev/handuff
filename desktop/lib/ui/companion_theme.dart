import 'package:flutter/material.dart';

const ink = Color(0xff221e2e);
const muted = Color(0xff625b70);
const sidebar = Color(0xff211c30);
const accent = Color(0xff6242aa);
const line = Color(0xffe2dce9);
const canvas = Color(0xfff7f5fa);
const lavender = Color(0xffeee7fa);

ThemeData companionTheme() {
  final base = ThemeData(
    useMaterial3: true,
    colorScheme: ColorScheme.fromSeed(seedColor: accent).copyWith(
      primary: accent,
      onPrimary: Colors.white,
      onSurface: ink,
      onSurfaceVariant: muted,
      outline: const Color(0xff81758d),
      outlineVariant: line,
      surface: Colors.white,
      surfaceContainerLowest: Colors.white,
    ),
    scaffoldBackgroundColor: canvas,
    fontFamily: 'Segoe UI',
  );
  final outline = OutlineInputBorder(
    borderRadius: BorderRadius.circular(9),
    borderSide: const BorderSide(color: line),
  );
  return base.copyWith(
    textTheme: base.textTheme
        .apply(bodyColor: ink, displayColor: ink)
        .copyWith(
          headlineLarge: const TextStyle(
            color: ink,
            fontSize: 36,
            fontWeight: FontWeight.w700,
            letterSpacing: -1.5,
            height: 1.12,
          ),
          titleLarge: const TextStyle(
            color: ink,
            fontSize: 21,
            fontWeight: FontWeight.w700,
            letterSpacing: -.4,
          ),
          bodyMedium: const TextStyle(color: ink, fontSize: 14, height: 1.45),
        ),
    cardTheme: CardThemeData(
      color: Colors.white,
      margin: EdgeInsets.zero,
      elevation: 0,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(16),
        side: const BorderSide(color: line),
      ),
    ),
    inputDecorationTheme: InputDecorationTheme(
      filled: true,
      fillColor: const Color(0xfffaf8fc),
      contentPadding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
      border: outline,
      enabledBorder: outline,
      disabledBorder: outline,
      focusedBorder: outline.copyWith(
        borderSide: const BorderSide(color: accent, width: 2),
      ),
    ),
    filledButtonTheme: FilledButtonThemeData(
      style: FilledButton.styleFrom(
        minimumSize: const Size(0, 42),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(9)),
      ),
    ),
    outlinedButtonTheme: OutlinedButtonThemeData(
      style: OutlinedButton.styleFrom(
        minimumSize: const Size(0, 42),
        side: const BorderSide(color: line),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(9)),
      ),
    ),
  );
}
