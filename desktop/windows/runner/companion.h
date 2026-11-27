#ifndef RUNNER_COMPANION_H_
#define RUNNER_COMPANION_H_

#include <flutter/method_channel.h>
#include <flutter/standard_method_codec.h>
#include <windows.h>

#include <map>
#include <memory>
#include <optional>
#include <string>

class Companion {
 public:
  Companion(HWND owner, flutter::BinaryMessenger* messenger);
  ~Companion();
  std::optional<LRESULT> Handle(UINT message, WPARAM wparam, LPARAM lparam);

 private:
  struct Link {
    int64_t id;
    DWORD process;
    std::wstring workspace;
    std::string agent;
  };

  using Value = flutter::EncodableValue;
  using Result = flutter::MethodResult<Value>;
  void Call(const flutter::MethodCall<Value>& call, std::unique_ptr<Result> result);
  void Refresh();
  void AddTray();
  void TrayMenu();
  void QuickMenu();
  void Notify(const std::string& event, const Value& value = Value());
  void Reveal();
  static LRESULT CALLBACK OverlayProc(HWND window, UINT message, WPARAM wparam, LPARAM lparam);
  static void CALLBACK DestroyEvent(HWINEVENTHOOK, DWORD, HWND, LONG, LONG, DWORD, DWORD);

  HWND owner_;
  HWND overlay_ = nullptr;
  HWND target_ = nullptr;
  HANDLE job_ = nullptr;
  HWINEVENTHOOK destroy_hook_ = nullptr;
  UINT taskbar_created_ = 0;
  bool tray_ready_ = false;
  bool enabled_ = false;
  bool paused_ = false;
  bool menu_open_ = false;
  bool quitting_ = false;
  int64_t next_link_ = 1;
  std::map<HWND, Link> links_;
  std::unique_ptr<flutter::MethodChannel<Value>> channel_;
};

#endif
