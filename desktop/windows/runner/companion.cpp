#include "companion.h"

#include <dwmapi.h>
#include <shellapi.h>
#include <shobjidl.h>

#include <algorithm>
#include <array>
#include <cwctype>
#include <utility>

namespace {
constexpr UINT kTrayEvent = WM_APP + 40;
constexpr UINT kWindowDestroyed = WM_APP + 41;
constexpr UINT_PTR kOverlayTimer = 13;
constexpr wchar_t kOverlayClass[] = L"HanduffFloatingButton";
HWND event_owner = nullptr;

std::string Utf8(const std::wstring& text) {
  if (text.empty()) return {};
  const int n = WideCharToMultiByte(CP_UTF8, 0, text.data(),
                                    static_cast<int>(text.size()), nullptr, 0, nullptr, nullptr);
  std::string result(n, '\0');
  WideCharToMultiByte(CP_UTF8, 0, text.data(), static_cast<int>(text.size()),
                      result.data(), n, nullptr, nullptr);
  return result;
}

std::wstring Wide(const std::string& text) {
  if (text.empty()) return {};
  const int n = MultiByteToWideChar(CP_UTF8, 0, text.data(),
                                    static_cast<int>(text.size()), nullptr, 0);
  std::wstring result(n, L'\0');
  MultiByteToWideChar(CP_UTF8, 0, text.data(), static_cast<int>(text.size()), result.data(), n);
  return result;
}

DWORD ProcessId(HWND window) {
  DWORD pid = 0;
  GetWindowThreadProcessId(window, &pid);
  return pid;
}

std::string AgentForWindow(HWND window) {
  DWORD pid = ProcessId(window);
  if (!pid || pid == GetCurrentProcessId()) return {};
  HANDLE process = OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, FALSE, pid);
  if (!process) return {};
  std::array<wchar_t, 32768> path{};
  DWORD length = static_cast<DWORD>(path.size());
  const BOOL ok = QueryFullProcessImageNameW(process, 0, path.data(), &length);
  CloseHandle(process);
  if (!ok) return {};
  std::wstring executable(path.data(), length);
  executable = executable.substr(executable.find_last_of(L"\\/") + 1);
  std::transform(executable.begin(), executable.end(), executable.begin(),
                 [](wchar_t character) { return static_cast<wchar_t>(std::towlower(character)); });
  if (executable == L"codex.exe") return "codex";
  if (executable == L"cursor.exe") return "cursor";
  if (executable == L"code.exe" || executable == L"code - insiders.exe") return "copilot";
  if (executable == L"antigravity.exe" || executable == L"antigravity ide.exe") return "antigravity";
  if (executable == L"gemini.exe") return "gemini-cli";
  if (executable == L"opencode.exe") return "opencode";
  if (executable == L"claude.exe" || executable == L"windowsterminal.exe" ||
      executable == L"conhost.exe" || executable == L"openconsole.exe" ||
      executable == L"wezterm-gui.exe" || executable == L"alacritty.exe") return "claude";
  return {};
}

bool Cloaked(HWND window) {
  DWORD value = 0;
  return SUCCEEDED(DwmGetWindowAttribute(window, DWMWA_CLOAKED, &value, sizeof(value))) && value != 0;
}

NOTIFYICONDATAW TrayData(HWND owner) {
  NOTIFYICONDATAW data{};
  data.cbSize = sizeof(data);
  data.hWnd = owner;
  data.uID = 1;
  return data;
}

std::optional<int64_t> Integer(const flutter::EncodableValue* value) {
  if (!value) return std::nullopt;
  if (const auto* n = std::get_if<int64_t>(value)) return *n;
  if (const auto* n = std::get_if<int32_t>(value)) return *n;
  return std::nullopt;
}
}  // namespace

Companion::Companion(HWND owner, flutter::BinaryMessenger* messenger) : owner_(owner) {
  channel_ = std::make_unique<flutter::MethodChannel<Value>>(
      messenger, "handuff/windows", &flutter::StandardMethodCodec::GetInstance());
  channel_->SetMethodCallHandler([this](const auto& call, auto result) {
    Call(call, std::move(result));
  });
  taskbar_created_ = RegisterWindowMessageW(L"TaskbarCreated");
  AddTray();
  job_ = CreateJobObjectW(nullptr, nullptr);
  if (job_) {
    JOBOBJECT_EXTENDED_LIMIT_INFORMATION limits{};
    limits.BasicLimitInformation.LimitFlags = JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE;
    if (!SetInformationJobObject(job_, JobObjectExtendedLimitInformation, &limits, sizeof(limits))) {
      CloseHandle(job_);
      job_ = nullptr;
    }
  }
  WNDCLASSW window_class{};
  window_class.hInstance = GetModuleHandleW(nullptr);
  window_class.lpszClassName = kOverlayClass;
  window_class.lpfnWndProc = OverlayProc;
  window_class.hCursor = LoadCursor(nullptr, IDC_HAND);
  RegisterClassW(&window_class);
  overlay_ = CreateWindowExW(WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE | WS_EX_TOPMOST,
      kOverlayClass, L"Handuff quick menu", WS_POPUP,
      0, 0, 80, 32, nullptr, nullptr, window_class.hInstance, this);
  event_owner = owner_;
  destroy_hook_ = SetWinEventHook(EVENT_OBJECT_DESTROY, EVENT_OBJECT_DESTROY, nullptr,
      DestroyEvent, 0, 0, WINEVENT_OUTOFCONTEXT | WINEVENT_SKIPOWNPROCESS);
}

Companion::~Companion() {
  KillTimer(owner_, kOverlayTimer);
  if (destroy_hook_) UnhookWinEvent(destroy_hook_);
  event_owner = nullptr;
  if (overlay_) DestroyWindow(overlay_);
  auto data = TrayData(owner_);
  Shell_NotifyIconW(NIM_DELETE, &data);
  if (job_) CloseHandle(job_);
}

void Companion::AddTray() {
  auto data = TrayData(owner_);
  data.uFlags = NIF_ICON | NIF_MESSAGE | NIF_TIP;
  data.uCallbackMessage = kTrayEvent;
  data.hIcon = LoadIcon(nullptr, IDI_APPLICATION);
  wcscpy_s(data.szTip, L"Handuff");
  tray_ready_ = Shell_NotifyIconW(NIM_ADD, &data) != FALSE;
}

void Companion::Notify(const std::string& event, const Value& value) {
  channel_->InvokeMethod(event, std::make_unique<Value>(value));
}

void Companion::Reveal() {
  ShowWindow(owner_, IsIconic(owner_) ? SW_RESTORE : SW_SHOW);
  SetForegroundWindow(owner_);
}

void Companion::TrayMenu() {
  HMENU menu = CreatePopupMenu();
  AppendMenuW(menu, MF_STRING, 1, L"Open Handuff");
  AppendMenuW(menu, MF_STRING | (enabled_ ? MF_ENABLED : MF_GRAYED), 2,
              paused_ ? L"Resume floating companion" : L"Pause floating companion");
  AppendMenuW(menu, MF_SEPARATOR, 0, nullptr);
  AppendMenuW(menu, MF_STRING, 3, L"Quit Handuff");
  POINT point{};
  GetCursorPos(&point);
  SetForegroundWindow(owner_);
  const UINT action = TrackPopupMenu(menu, TPM_RETURNCMD | TPM_NONOTIFY,
      point.x, point.y, 0, owner_, nullptr);
  DestroyMenu(menu);
  PostMessage(owner_, WM_NULL, 0, 0);
  if (action == 1) Reveal();
  if (action == 2) {
    paused_ = !paused_;
    Refresh();
    Notify("paused", Value(paused_));
  }
  if (action == 3 && !quitting_) {
    quitting_ = true;
    Refresh();
    Notify("quit");
    SetTimer(owner_, kOverlayTimer, 4000, nullptr);
  }
}

void Companion::QuickMenu() {
  auto item = links_.find(target_);
  if (item == links_.end() || GetForegroundWindow() != target_) return;
  const HWND source = target_;
  const Link link = item->second;
  HMENU menu = CreatePopupMenu();
  AppendMenuW(menu, MF_STRING | MF_GRAYED, 0, link.workspace.c_str());
  const auto agent = Wide(link.agent);
  AppendMenuW(menu, MF_STRING | MF_GRAYED, 0, agent.c_str());
  AppendMenuW(menu, MF_SEPARATOR, 0, nullptr);
  AppendMenuW(menu, MF_STRING, 1, L"Preview handoff");
  AppendMenuW(menu, MF_STRING, 2, L"Copy handoff");
  AppendMenuW(menu, MF_STRING, 3, L"View quota");
  RECT rect{};
  GetWindowRect(overlay_, &rect);
  menu_open_ = true;
  SetForegroundWindow(overlay_);
  const UINT action = TrackPopupMenu(menu, TPM_RETURNCMD | TPM_NONOTIFY | TPM_RIGHTALIGN,
      rect.right, rect.bottom, 0, overlay_, nullptr);
  DestroyMenu(menu);
  menu_open_ = false;
  if (GetForegroundWindow() == overlay_ && IsWindow(source)) SetForegroundWindow(source);
  if (action && links_.contains(source) && links_.at(source).id == link.id) {
    if (action != 2) Reveal();
    Notify("action", Value(flutter::EncodableMap{
        {Value("id"), Value(link.id)},
        {Value("action"), Value(action == 1 ? "preview" : action == 2 ? "copy" : "quota")}}));
  }
  Refresh();
}

void Companion::Refresh() {
  if (!overlay_ || menu_open_) return;
  const HWND next = GetForegroundWindow();
  const auto found = links_.find(next);
  RECT frame{};
  MONITORINFO monitor{sizeof(MONITORINFO)};
  if (!enabled_ || paused_ || quitting_ || found == links_.end() ||
      ProcessId(next) != found->second.process || IsIconic(next) || Cloaked(next) ||
      !IsWindowVisible(next) || !GetWindowRect(next, &frame) ||
      !GetMonitorInfoW(MonitorFromWindow(next, MONITOR_DEFAULTTONEAREST), &monitor)) {
    target_ = nullptr;
    ShowWindow(overlay_, SW_HIDE);
    return;
  }
  const bool fills_monitor = frame.left <= monitor.rcMonitor.left &&
      frame.top <= monitor.rcMonitor.top && frame.right >= monitor.rcMonitor.right &&
      frame.bottom >= monitor.rcMonitor.bottom;
  if (fills_monitor && (!IsZoomed(next) || !(GetWindowLongPtrW(next, GWL_STYLE) & WS_CAPTION))) {
    target_ = nullptr;
    ShowWindow(overlay_, SW_HIDE);
    return;
  }
  const int dpi = static_cast<int>(GetDpiForWindow(next));
  const int width = MulDiv(93, dpi, 96);
  const int height = MulDiv(32, dpi, 96);
  const int margin = MulDiv(12, dpi, 96);
  const int x = std::clamp<int>(frame.right - width - margin, monitor.rcWork.left,
                              monitor.rcWork.right - width);
  const int y = std::clamp<int>(frame.top + MulDiv(44, dpi, 96), monitor.rcWork.top,
                              monitor.rcWork.bottom - height);
  target_ = next;
  SetWindowPos(overlay_, HWND_TOPMOST, x, y, width, height, SWP_NOACTIVATE | SWP_SHOWWINDOW);
}

void CALLBACK Companion::DestroyEvent(HWINEVENTHOOK, DWORD, HWND window, LONG object,
                                      LONG child, DWORD, DWORD) {
  if (event_owner && object == OBJID_WINDOW && child == CHILDID_SELF) {
    PostMessageW(event_owner, kWindowDestroyed, reinterpret_cast<WPARAM>(window), 0);
  }
}

LRESULT CALLBACK Companion::OverlayProc(HWND window, UINT message, WPARAM wparam, LPARAM lparam) {
  if (message == WM_NCCREATE) {
    auto* create = reinterpret_cast<CREATESTRUCTW*>(lparam);
    SetWindowLongPtrW(window, GWLP_USERDATA, reinterpret_cast<LONG_PTR>(create->lpCreateParams));
  }
  auto* companion = reinterpret_cast<Companion*>(GetWindowLongPtrW(window, GWLP_USERDATA));
  if (message == WM_MOUSEACTIVATE) return MA_NOACTIVATE;
  if (message == WM_LBUTTONUP && companion) {
    companion->QuickMenu();
    return 0;
  }
  if (message == WM_PAINT) {
    PAINTSTRUCT paint{};
    HDC dc = BeginPaint(window, &paint);
    RECT rect{};
    GetClientRect(window, &rect);
    HBRUSH background = CreateSolidBrush(RGB(98, 66, 170));
    FillRect(dc, &rect, background);
    DeleteObject(background);
    SetTextColor(dc, RGB(255, 255, 255));
    SetBkMode(dc, TRANSPARENT);
    HFONT font = CreateFontW(-MulDiv(14, GetDpiForWindow(window), 96), 0, 0, 0, FW_SEMIBOLD,
        FALSE, FALSE, FALSE, DEFAULT_CHARSET, 0, 0, CLEARTYPE_QUALITY, 0, L"Segoe UI");
    const auto previous = SelectObject(dc, font);
    DrawTextW(dc, L"Handuff", -1, &rect, DT_CENTER | DT_VCENTER | DT_SINGLELINE);
    SelectObject(dc, previous);
    DeleteObject(font);
    EndPaint(window, &paint);
    return 0;
  }
  return DefWindowProcW(window, message, wparam, lparam);
}

std::optional<LRESULT> Companion::Handle(UINT message, WPARAM wparam, LPARAM lparam) {
  if (message == WM_CLOSE && !quitting_ && tray_ready_) {
    ShowWindow(owner_, SW_HIDE);
    return 0;
  }
  if (message == taskbar_created_) AddTray();
  if (message == kTrayEvent) {
    if (lparam == WM_RBUTTONUP || lparam == WM_CONTEXTMENU) TrayMenu();
    if (lparam == WM_LBUTTONUP) Reveal();
    return 0;
  }
  if (message == kWindowDestroyed) {
    auto found = links_.find(reinterpret_cast<HWND>(wparam));
    if (found != links_.end()) {
      Notify("unlinked", Value(found->second.id));
      links_.erase(found);
      Refresh();
    }
    return 0;
  }
  if (message == WM_TIMER && wparam == kOverlayTimer) {
    if (quitting_) DestroyWindow(owner_);
    else Refresh();
    return 0;
  }
  return std::nullopt;
}

void Companion::Call(const flutter::MethodCall<Value>& call, std::unique_ptr<Result> result) {
  const auto& method = call.method_name();
  if (method == "windows") {
    flutter::EncodableList windows;
    EnumWindows([](HWND window, LPARAM output) -> BOOL {
      if (!IsWindowVisible(window) || Cloaked(window)) return TRUE;
      const auto agent = AgentForWindow(window);
      if (agent.empty()) return TRUE;
      std::array<wchar_t, 512> title{};
      if (!GetWindowTextW(window, title.data(), static_cast<int>(title.size()))) return TRUE;
      auto& list = *reinterpret_cast<flutter::EncodableList*>(output);
      list.emplace_back(flutter::EncodableMap{
        {Value("handle"), Value(reinterpret_cast<int64_t>(window))},
        {Value("pid"), Value(static_cast<int64_t>(ProcessId(window)))},
        {Value("title"), Value(Utf8(title.data()))}, {Value("agent"), Value(agent)}});
      return TRUE;
    }, reinterpret_cast<LPARAM>(&windows));
    result->Success(Value(windows));
  } else if (method == "link") {
    const auto* args = std::get_if<flutter::EncodableMap>(call.arguments());
    if (!args || !args->contains(Value("handle")) || !args->contains(Value("pid")) ||
        !args->contains(Value("workspace")) || !args->contains(Value("agent"))) {
      result->Error("invalid", "Select a window and workspace.");
      return;
    }
    const auto hwnd = Integer(&args->at(Value("handle")));
    const auto pid = Integer(&args->at(Value("pid")));
    const auto* workspace = std::get_if<std::string>(&args->at(Value("workspace")));
    const auto* agent = std::get_if<std::string>(&args->at(Value("agent")));
    const HWND window = hwnd ? reinterpret_cast<HWND>(*hwnd) : nullptr;
    if (!destroy_hook_ || !overlay_ || !window || !pid || !workspace || !agent ||
        ProcessId(window) != *pid || AgentForWindow(window) != *agent) {
      result->Error("window", "This window cannot be linked. Refresh the window list and try again.");
      return;
    }
    if (auto old = links_.find(window); old != links_.end()) Notify("unlinked", Value(old->second.id));
    const auto id = next_link_++;
    links_.insert_or_assign(window, Link{id, static_cast<DWORD>(*pid), Wide(*workspace), *agent});
    Refresh();
    result->Success(Value(id));
  } else if (method == "chooseFolder") {
    IFileOpenDialog* dialog = nullptr;
    std::wstring folder;
    if (SUCCEEDED(CoCreateInstance(CLSID_FileOpenDialog, nullptr, CLSCTX_INPROC_SERVER,
                                   IID_PPV_ARGS(&dialog)))) {
      dialog->SetOptions(FOS_PICKFOLDERS | FOS_FORCEFILESYSTEM | FOS_PATHMUSTEXIST);
      if (SUCCEEDED(dialog->Show(owner_))) {
        IShellItem* item = nullptr;
        if (SUCCEEDED(dialog->GetResult(&item))) {
          PWSTR name = nullptr;
          if (SUCCEEDED(item->GetDisplayName(SIGDN_FILESYSPATH, &name))) {
            folder = name;
            CoTaskMemFree(name);
          }
          item->Release();
        }
      }
      dialog->Release();
    }
    result->Success(folder.empty() ? Value() : Value(Utf8(folder)));
  } else if (method == "enabled") {
    const auto* enabled = std::get_if<bool>(call.arguments());
    const DWORD saved = enabled && *enabled ? 1 : 0;
    if (saved && (!overlay_ || !destroy_hook_ || !tray_ready_)) {
      result->Error("overlay", "The floating companion needs an active Windows desktop and tray.");
      return;
    }
    HKEY key = nullptr;
    LSTATUS status = RegCreateKeyExW(HKEY_CURRENT_USER, L"Software\\Handuff\\Companion",
        0, nullptr, 0, KEY_SET_VALUE, nullptr, &key, nullptr);
    if (status == ERROR_SUCCESS) {
      status = RegSetValueExW(key, L"FloatingEnabled", 0, REG_DWORD,
                             reinterpret_cast<const BYTE*>(&saved), sizeof(saved));
      RegCloseKey(key);
    }
    if (status != ERROR_SUCCESS) {
      result->Error("settings", "Could not save the floating companion preference.");
      return;
    }
    enabled_ = enabled && *enabled;
    paused_ = false;
    if (enabled_) SetTimer(owner_, kOverlayTimer, 120, nullptr);
    else KillTimer(owner_, kOverlayTimer);
    Refresh();
    result->Success();
  } else if (method == "savedEnabled") {
    DWORD saved = 0;
    DWORD size = sizeof(saved);
    RegGetValueW(HKEY_CURRENT_USER, L"Software\\Handuff\\Companion",
                 L"FloatingEnabled", RRF_RT_REG_DWORD, nullptr, &saved, &size);
    enabled_ = saved != 0;
    if (enabled_) SetTimer(owner_, kOverlayTimer, 120, nullptr);
    result->Success(Value(enabled_));
  } else if (method == "ownProcess") {
    const auto pid = Integer(call.arguments());
    HANDLE process = pid ? OpenProcess(PROCESS_SET_QUOTA | PROCESS_TERMINATE, FALSE,
                                         static_cast<DWORD>(*pid)) : nullptr;
    const bool assigned = job_ && process && AssignProcessToJobObject(job_, process);
    if (process) CloseHandle(process);
    result->Success(Value(assigned));
  } else if (method == "notify") {
    if (const auto* message = std::get_if<std::string>(call.arguments())) {
      auto data = TrayData(owner_);
      data.uFlags = NIF_INFO;
      wcscpy_s(data.szInfoTitle, L"Handuff");
      wcsncpy_s(data.szInfo, Wide(*message).c_str(), _TRUNCATE);
      data.dwInfoFlags = NIIF_INFO;
      Shell_NotifyIconW(NIM_MODIFY, &data);
    }
    result->Success();
  } else if (method == "quitNow") {
    quitting_ = true;
    result->Success();
    PostMessageW(owner_, WM_CLOSE, 0, 0);
  } else {
    result->NotImplemented();
  }
}
