//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	modUser32                       = syscall.NewLazyDLL("user32.dll")
	procEnumWindows                 = modUser32.NewProc("EnumWindows")
	procGetWindowTextW              = modUser32.NewProc("GetWindowTextW")
	procIsWindowVisible             = modUser32.NewProc("IsWindowVisible")
	procGetWindowLongPtrW           = modUser32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW           = modUser32.NewProc("SetWindowLongPtrW")
	procSetLayeredWindowAttributes  = modUser32.NewProc("SetLayeredWindowAttributes")
	procSetWindowPos                = modUser32.NewProc("SetWindowPos")
	procPostMessageW                = modUser32.NewProc("PostMessageW")
)

const (
	gwlExStyle       = ^uintptr(19) // -20
	hwndTopMost      = ^uintptr(0)  // -1
	hwndNoTopMost    = ^uintptr(1)  // -2
	wsExLayered      = uintptr(0x00080000)
	wsExTransparent  = uintptr(0x00000020)
	lwaAlpha         = uintptr(0x00000002)
	swpNoSize        = uintptr(0x0001)
	swpNoMove        = uintptr(0x0002)
	swpNoActivate    = uintptr(0x0010)
	swpFrameChanged  = uintptr(0x0020)
	swpShowWindow    = uintptr(0x0040)
	wmClose          = uintptr(0x0010)
	overlayTitleMark = "MYM-A9-HUD"
)

type OverlayOptions struct {
	Opacity      float64 `json:"opacity"`       // 0.30 .. 1.00
	Topmost      bool    `json:"topmost"`       // Always-on-top over Borneo/ZXW
	ClickThrough bool    `json:"click_through"` // Mouse passes through to schematic below
}

var (
	overlayMu   sync.Mutex
	overlayOpts = OverlayOptions{Opacity: 0.82, Topmost: true, ClickThrough: false}
)

func findOverlayWindow() uintptr {
	var found uintptr
	cb := syscall.NewCallback(func(hwnd uintptr, lparam uintptr) uintptr {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		buf := make([]uint16, 256)
		n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if n > 0 {
			title := syscall.UTF16ToString(buf[:n])
			if strings.Contains(title, overlayTitleMark) {
				found = hwnd
				return 0 // stop enumeration
			}
		}
		return 1
	})
	_, _, _ = procEnumWindows.Call(cb, 0)
	return found
}

func applyOverlayStyleLocked(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	exStyle, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
	exStyle |= wsExLayered
	if overlayOpts.ClickThrough {
		exStyle |= wsExTransparent
	} else {
		exStyle &^= wsExTransparent
	}
	_, _, _ = procSetWindowLongPtrW.Call(hwnd, gwlExStyle, exStyle)

	op := overlayOpts.Opacity
	if op < 0.25 {
		op = 0.25
	}
	if op > 1.0 {
		op = 1.0
	}
	alpha := uintptr(byte(op * 255.0))
	_, _, _ = procSetLayeredWindowAttributes.Call(hwnd, 0, alpha, lwaAlpha)

	insertAfter := hwndNoTopMost
	if overlayOpts.Topmost {
		insertAfter = hwndTopMost
	}
	_, _, _ = procSetWindowPos.Call(
		hwnd,
		insertAfter,
		0, 0, 0, 0,
		swpNoMove|swpNoSize|swpNoActivate|swpFrameChanged|swpShowWindow,
	)
}

func openOverlayWindow(baseURL string, opts OverlayOptions) bool {
	overlayMu.Lock()
	if opts.Opacity >= 0.25 && opts.Opacity <= 1.0 {
		overlayOpts.Opacity = opts.Opacity
	}
	overlayOpts.Topmost = opts.Topmost
	overlayOpts.ClickThrough = opts.ClickThrough
	overlayMu.Unlock()

	if hwnd := findOverlayWindow(); hwnd != 0 {
		overlayMu.Lock()
		applyOverlayStyleLocked(hwnd)
		overlayMu.Unlock()
		return true
	}

	overlayURL := strings.TrimRight(baseURL, "/") + "/overlay.html"
	profileDir := filepath.Join(os.TempDir(), "mym_pc_a9_hud_profile")

	candidates := []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Google", "Chrome", "Application", "chrome.exe"),
	}

	launched := false
	for _, browser := range candidates {
		if browser == "" {
			continue
		}
		if _, err := os.Stat(browser); err == nil {
			cmd := exec.Command(
				browser,
				"--app="+overlayURL,
				"--window-size=380,190",
				"--window-position=70,70",
				"--user-data-dir="+profileDir,
				"--no-first-run",
				"--disable-extensions",
			)
			hideCmdWindow(cmd)
			if err := cmd.Start(); err == nil {
				launched = true
				break
			}
		}
	}
	if !launched {
		return false
	}

	// Poll briefly for the new HUD window to appear, then apply Always-on-Top + Transparency
	go func() {
		for i := 0; i < 40; i++ {
			time.Sleep(120 * time.Millisecond)
			if hwnd := findOverlayWindow(); hwnd != 0 {
				overlayMu.Lock()
				applyOverlayStyleLocked(hwnd)
				overlayMu.Unlock()
				// Re-apply once more after Chromium finishes initial paint
				time.Sleep(450 * time.Millisecond)
				overlayMu.Lock()
				applyOverlayStyleLocked(hwnd)
				overlayMu.Unlock()
				return
			}
		}
	}()
	return true
}

func updateOverlayStyle(opts OverlayOptions) bool {
	overlayMu.Lock()
	defer overlayMu.Unlock()
	if opts.Opacity >= 0.25 && opts.Opacity <= 1.0 {
		overlayOpts.Opacity = opts.Opacity
	}
	overlayOpts.Topmost = opts.Topmost
	overlayOpts.ClickThrough = opts.ClickThrough
	hwnd := findOverlayWindow()
	if hwnd == 0 {
		return false
	}
	applyOverlayStyleLocked(hwnd)
	return true
}

func closeOverlayWindow() bool {
	hwnd := findOverlayWindow()
	if hwnd == 0 {
		return false
	}
	_, _, _ = procPostMessageW.Call(hwnd, wmClose, 0, 0)
	return true
}

func getOverlayStatus() map[string]any {
	overlayMu.Lock()
	defer overlayMu.Unlock()
	return map[string]any{
		"open":          findOverlayWindow() != 0,
		"opacity":       overlayOpts.Opacity,
		"topmost":       overlayOpts.Topmost,
		"click_through": overlayOpts.ClickThrough,
	}
}
