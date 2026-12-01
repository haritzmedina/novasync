//go:build windows

package notify

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const AppUserModelID = "NovaSync.App"

const (
	nimAdd        = 0x00000000
	nimDelete     = 0x00000002
	nimSetVersion = 0x00000004

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010

	niifInfo    = 0x00000001
	niifWarning = 0x00000002
	niifError   = 0x00000003

	notifyIconVersion4 = 4
	imageIcon          = 1
	lrLoadFromFile     = 0x00000010
	lrDefaultSize      = 0x00000040
	idiApplication     = 32512
	hwndMessage        = ^uintptr(2) // HWND_MESSAGE ((HWND)-3)
)

var (
	user32DLL           = windows.NewLazySystemDLL("user32.dll")
	shell32DLL          = windows.NewLazySystemDLL("shell32.dll")
	kernel32DLL         = windows.NewLazySystemDLL("kernel32.dll")
	procCreateWindowExW = user32DLL.NewProc("CreateWindowExW")
	procDestroyWindow   = user32DLL.NewProc("DestroyWindow")
	procLoadImageW      = user32DLL.NewProc("LoadImageW")
	procLoadIconW       = user32DLL.NewProc("LoadIconW")
	procDestroyIcon     = user32DLL.NewProc("DestroyIcon")
	procShellNotifyIcon = shell32DLL.NewProc("Shell_NotifyIconW")
	procGetModuleHandle = kernel32DLL.NewProc("GetModuleHandleW")
)

type winGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type notifyIconDataW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         winGUID
	HBalloonIcon     uintptr
}

// WindowsNotifier shows native Windows desktop notifications via Shell_NotifyIconW (Win32 API).
type WindowsNotifier struct {
	IconPath string
}

// NewWindowsNotifier creates a WindowsNotifier resolving novasync.ico beside the executable when available.
func NewWindowsNotifier() *WindowsNotifier {
	icon := ""
	if exe, err := os.Executable(); err == nil {
		cand := filepath.Join(filepath.Dir(exe), "novasync.ico")
		if info, statErr := os.Stat(cand); statErr == nil && !info.IsDir() {
			icon = cand
		}
	}
	return &WindowsNotifier{IconPath: icon}
}

func ensureAUMID(iconPath string) {
	keyPath := `Software\Classes\AppUserModelId\` + AppUserModelID
	k, _, err := registry.CreateKey(registry.CURRENT_USER, keyPath, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	_ = k.SetStringValue("DisplayName", "NovaSync")
	if strings.TrimSpace(iconPath) != "" {
		_ = k.SetStringValue("IconUri", iconPath)
	}
}

// BuildToastXML builds an XML-escaped ToastGeneric payload.
func BuildToastXML(title, body string) string {
	var tBuf, bBuf bytes.Buffer
	_ = xml.EscapeText(&tBuf, []byte(strings.TrimSpace(title)))
	_ = xml.EscapeText(&bBuf, []byte(strings.TrimSpace(body)))
	return fmt.Sprintf(
		`<toast><visual><binding template="ToastGeneric"><text>%s</text><text>%s</text></binding></visual></toast>`,
		tBuf.String(), bBuf.String(),
	)
}

func copyUTF16(dst []uint16, s string) {
	if len(dst) == 0 {
		return
	}
	runes := utf16.Encode([]rune(strings.TrimSpace(s)))
	limit := len(dst) - 1
	if len(runes) < limit {
		limit = len(runes)
	}
	copy(dst[:limit], runes[:limit])
	dst[limit] = 0
}

func loadTrayIcon(iconPath string) (icon uintptr, owned bool) {
	if strings.TrimSpace(iconPath) != "" {
		if ptr, err := windows.UTF16PtrFromString(iconPath); err == nil {
			h, _, _ := procLoadImageW.Call(
				0,
				uintptr(unsafe.Pointer(ptr)),
				imageIcon,
				0,
				0,
				lrLoadFromFile|lrDefaultSize,
			)
			if h != 0 {
				return h, true
			}
		}
	}
	h, _, _ := procLoadIconW.Call(0, uintptr(idiApplication))
	return h, false
}

// Notify displays a native Windows balloon/Action Center notification without spawning PowerShell.
func (w *WindowsNotifier) Notify(n Notification) error {
	ensureAUMID(w.IconPath)

	classPtr, err := windows.UTF16PtrFromString("STATIC")
	if err != nil {
		return err
	}
	titlePtr, err := windows.UTF16PtrFromString("NovaSync")
	if err != nil {
		return err
	}
	hInst, _, _ := procGetModuleHandle.Call(0)
	hwnd, _, winErr := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(classPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		0,
		0, 0, 0, 0,
		hwndMessage,
		0,
		hInst,
		0,
	)
	if hwnd == 0 {
		return fmt.Errorf("create notification window: %w", winErr)
	}
	defer procDestroyWindow.Call(hwnd)

	hIcon, ownedIcon := loadTrayIcon(w.IconPath)
	if ownedIcon && hIcon != 0 {
		defer procDestroyIcon.Call(hIcon)
	}

	flags := uint32(niifInfo)
	switch strings.ToLower(strings.TrimSpace(n.Level)) {
	case "error":
		flags = niifError
	case "warning":
		flags = niifWarning
	}

	nid := notifyIconDataW{
		CbSize:           uint32(unsafe.Sizeof(notifyIconDataW{})),
		HWnd:             hwnd,
		UID:              1,
		UFlags:           nifIcon | nifTip | nifInfo | nifMessage,
		UCallbackMessage: 0x0401,
		HIcon:            hIcon,
		UVersion:         notifyIconVersion4,
		DwInfoFlags:      flags,
	}
	copyUTF16(nid.SzTip[:], "NovaSync")
	copyUTF16(nid.SzInfoTitle[:], n.Title)
	copyUTF16(nid.SzInfo[:], n.Body)

	ok, _, sErr := procShellNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	if ok == 0 {
		return fmt.Errorf("Shell_NotifyIconW(NIM_ADD): %w", sErr)
	}
	_, _, _ = procShellNotifyIcon.Call(nimSetVersion, uintptr(unsafe.Pointer(&nid)))

	// Allow Explorer's notification host a brief window to ingest the toast before removing the transient tray icon.
	time.Sleep(350 * time.Millisecond)

	del := notifyIconDataW{
		CbSize: uint32(unsafe.Sizeof(notifyIconDataW{})),
		HWnd:   hwnd,
		UID:    1,
	}
	_, _, _ = procShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&del)))
	return nil
}
