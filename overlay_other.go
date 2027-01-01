//go:build !windows

package main

import "strings"

type OverlayOptions struct {
	Opacity      float64 `json:"opacity"`
	Topmost      bool    `json:"topmost"`
	ClickThrough bool    `json:"click_through"`
}

var nonWinOverlayOpts = OverlayOptions{Opacity: 0.82, Topmost: true, ClickThrough: false}

func openOverlayWindow(baseURL string, opts OverlayOptions) bool {
	nonWinOverlayOpts = opts
	openAppWindow(strings.TrimRight(baseURL, "/") + "/overlay.html")
	return true
}

func updateOverlayStyle(opts OverlayOptions) bool {
	nonWinOverlayOpts = opts
	return true
}

func closeOverlayWindow() bool {
	return true
}

func getOverlayStatus() map[string]any {
	return map[string]any{
		"open":          false,
		"opacity":       nonWinOverlayOpts.Opacity,
		"topmost":       nonWinOverlayOpts.Topmost,
		"click_through": nonWinOverlayOpts.ClickThrough,
	}
}
