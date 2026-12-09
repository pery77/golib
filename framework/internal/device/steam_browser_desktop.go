//go:build steam && !js

package device

import (
	"errors"
	"runtime"
	"unsafe"
)

// Steam's browser, ISteamHTMLSurface: a web page Steam draws off the screen
// and hands the game as pixels, through callbacks. Callbacks come through
// Steam's manual dispatch (steamDispatch), as plain structures: the
// classic dispatch hands them to C++ objects, which purego can't make.

// The callbacks GoLib handles, k_iCallback in the SDK's headers.
const (
	steamCallCompleted        = 703 // SteamAPICallCompleted_t
	steamHTML                 = 4500
	steamHTMLBrowserReady     = steamHTML + 1
	steamHTMLNeedsPaint       = steamHTML + 2
	steamHTMLStartRequest     = steamHTML + 3
	steamHTMLFinishedRequest  = steamHTML + 6
	steamHTMLChangedTitle     = steamHTML + 8
	steamHTMLJSAlert          = steamHTML + 14
	steamHTMLJSConfirm        = steamHTML + 15
	steamHTMLBrowserRestarted = steamHTML + 27
)

// The callbacks' structures, as Steam lays them out on 64-bit Windows,
// packed to 8 bytes, which Go's own layout matches. (Linux and macOS pack
// them to 4: see steamBrowserLayoutOK.)
type steamCallbackMsg struct {
	user     int32
	callback int32
	param    unsafe.Pointer
	size     int32
}

type steamCallCompletedMsg struct {
	call     uint64
	callback int32
	size     uint32
}

type steamNeedsPaint struct {
	browser                uint32
	_                      [4]byte
	bgra                   unsafe.Pointer
	wide, tall             uint32
	updateX, updateY       uint32
	updateWide, updateTall uint32
	scrollX, scrollY       uint32
	scale                  float32
	serial                 uint32
}

type steamBrowserText struct {
	browser uint32
	_       [4]byte
	text    *byte
}

type steamBrowserRestarted struct {
	browser, old uint32
}

// SteamBrowserEvents are what package golib does with what a browser says.
// Paint's pixels are B, G, R, A, the whole page, wide by tall, valid only
// during the call; x, y, w, h is the part that changed.
type SteamBrowserEvents struct {
	Ready     func(call uint64, browser uint32, ok bool)
	Paint     func(browser uint32, bgra []byte, wide, tall, x, y, w, h int)
	Navigate  func(browser uint32, url string) bool // whether to let the page go to url
	Title     func(browser uint32, title string)
	Restarted func(old, browser uint32)
}

var steamBrowser struct {
	events      SteamBrowserEvents
	surface     uintptr // ISteamHTMLSurface, once a browser is asked for
	initialized bool

	htmlInterface func() uintptr
	htmlInit      func(self uintptr) bool
	htmlShutdown  func(self uintptr) bool
	create        func(self uintptr, agent, css *byte) uint64
	remove        func(self uintptr, browser uint32)
	load          func(self uintptr, browser uint32, url string, post *byte)
	setSize       func(self uintptr, browser uint32, w, h uint32)
	allow         func(self uintptr, browser uint32, allowed bool)
	jsResponse    func(self uintptr, browser uint32, result bool)
	mouseMove     func(self uintptr, browser uint32, x, y int32)
	mouseDown     func(self uintptr, browser uint32, button int32)
	mouseUp       func(self uintptr, browser uint32, button int32)
	mouseWheel    func(self uintptr, browser uint32, delta int32)
	keyFocus      func(self uintptr, browser uint32, focus bool)
}

// steamBrowserFunctions are the browser's functions, for loadSteam.
func steamBrowserFunctions() []steamFunction {
	b := &steamBrowser
	return []steamFunction{
		{&b.htmlInterface, steamHTMLSurfaceInterface},
		{&b.htmlInit, "SteamAPI_ISteamHTMLSurface_Init"},
		{&b.htmlShutdown, "SteamAPI_ISteamHTMLSurface_Shutdown"},
		{&b.create, "SteamAPI_ISteamHTMLSurface_CreateBrowser"},
		{&b.remove, "SteamAPI_ISteamHTMLSurface_RemoveBrowser"},
		{&b.load, "SteamAPI_ISteamHTMLSurface_LoadURL"},
		{&b.setSize, "SteamAPI_ISteamHTMLSurface_SetSize"},
		{&b.allow, "SteamAPI_ISteamHTMLSurface_AllowStartRequest"},
		{&b.jsResponse, "SteamAPI_ISteamHTMLSurface_JSDialogResponse"},
		{&b.mouseMove, "SteamAPI_ISteamHTMLSurface_MouseMove"},
		{&b.mouseDown, "SteamAPI_ISteamHTMLSurface_MouseDown"},
		{&b.mouseUp, "SteamAPI_ISteamHTMLSurface_MouseUp"},
		{&b.mouseWheel, "SteamAPI_ISteamHTMLSurface_MouseWheel"},
		{&b.keyFocus, "SteamAPI_ISteamHTMLSurface_SetKeyFocus"},
	}
}

// steamBrowserLayoutOK says whether the structures above are Steam's on
// this system: on Windows, which packs callbacks to 8 bytes. Elsewhere the
// browser isn't offered until someone checks the 4-byte layout.
func steamBrowserLayoutOK() bool {
	return steamCallbacksPackedTo8
}

// SetSteamBrowserEvents gives the browsers' callbacks to package golib.
func SetSteamBrowserEvents(events SteamBrowserEvents) {
	steamBrowser.events = events
}

// SteamBrowserCreate asks Steam for a browser, and returns the call whose
// end Ready reports.
func SteamBrowserCreate() (call uint64, err error) {
	if !steam.running {
		return 0, errors.New("Steam isn't running")
	}
	if !steamBrowserLayoutOK() {
		return 0, errors.New("Steam's browser is only on Windows in this GoLib")
	}
	b := &steamBrowser
	if !b.initialized {
		b.surface = b.htmlInterface()
		if b.surface == 0 || !b.htmlInit(b.surface) {
			return 0, errors.New("Steam didn't give its browser (ISteamHTMLSurface)")
		}
		b.initialized = true
	}
	call = b.create(b.surface, nil, nil)
	if call == 0 {
		return 0, errors.New("Steam refused to make a browser")
	}
	return call, nil
}

// SteamBrowserRemove closes a browser.
func SteamBrowserRemove(browser uint32) {
	if steamBrowser.initialized && steam.running {
		steamBrowser.remove(steamBrowser.surface, browser)
	}
}

// SteamBrowserLoad opens url in a browser.
func SteamBrowserLoad(browser uint32, url string) {
	if steamBrowser.initialized && steam.running {
		steamBrowser.load(steamBrowser.surface, browser, url, nil)
	}
}

// SteamBrowserSize sets the size of a browser's page, in pixels.
func SteamBrowserSize(browser uint32, w, h int) {
	if steamBrowser.initialized && steam.running {
		steamBrowser.setSize(steamBrowser.surface, browser, uint32(w), uint32(h))
	}
}

// SteamBrowserMouseMove moves the mouse over a browser's page, in its
// pixels.
func SteamBrowserMouseMove(browser uint32, x, y int) {
	if steamBrowser.initialized && steam.running {
		steamBrowser.mouseMove(steamBrowser.surface, browser, int32(x), int32(y))
	}
}

// SteamBrowserMouseButton presses or releases a mouse button over a
// browser's page: 0 left, 1 right, 2 middle, as Steam numbers them.
func SteamBrowserMouseButton(browser uint32, button int, down bool) {
	if !steamBrowser.initialized || !steam.running {
		return
	}
	if down {
		steamBrowser.mouseDown(steamBrowser.surface, browser, int32(button))
	} else {
		steamBrowser.mouseUp(steamBrowser.surface, browser, int32(button))
	}
}

// SteamBrowserWheel turns the mouse wheel over a browser's page, in the
// wheel's own steps of 120 a notch.
func SteamBrowserWheel(browser uint32, delta int) {
	if steamBrowser.initialized && steam.running {
		steamBrowser.mouseWheel(steamBrowser.surface, browser, int32(delta))
	}
}

// SteamBrowserFocus tells a browser whether it has the keyboard, which
// shows its text cursor.
func SteamBrowserFocus(browser uint32, focus bool) {
	if steamBrowser.initialized && steam.running {
		steamBrowser.keyFocus(steamBrowser.surface, browser, focus)
	}
}

// stopSteamBrowser shuts the browsers down, before Steam ends.
func stopSteamBrowser() {
	if steamBrowser.initialized {
		steamBrowser.htmlShutdown(steamBrowser.surface)
		steamBrowser.initialized, steamBrowser.surface = false, 0
	}
}

// steamDispatch hands each callback Steam has to its handler, once a frame,
// through Steam's manual dispatch: what SteamAPI_RunCallbacks does with C++
// objects.
func steamDispatch() {
	steam.runFrame(steam.pipe)
	var msg steamCallbackMsg
	for steam.nextCallback(steam.pipe, &msg) {
		steamHandle(&msg)
		steam.freeLastCallback(steam.pipe)
	}
}

// steamHandle handles one callback. Those GoLib has no use for are let go.
func steamHandle(msg *steamCallbackMsg) {
	b := &steamBrowser
	ev := b.events
	switch msg.callback {
	case steamCallCompleted:
		done := (*steamCallCompletedMsg)(msg.param)
		if steamNetCallResult(done.call, done.callback) {
			return
		}
		if done.callback != steamHTMLBrowserReady || ev.Ready == nil {
			return
		}
		var ready struct{ browser uint32 }
		var failed bool
		ok := steam.callResult(steam.pipe, done.call, unsafe.Pointer(&ready), int32(unsafe.Sizeof(ready)), steamHTMLBrowserReady, &failed)
		ev.Ready(done.call, ready.browser, ok && !failed)
	case steamHTMLNeedsPaint:
		p := (*steamNeedsPaint)(msg.param)
		if ev.Paint != nil && p.bgra != nil {
			pixels := unsafe.Slice((*byte)(p.bgra), int(p.wide)*int(p.tall)*4)
			ev.Paint(p.browser, pixels, int(p.wide), int(p.tall), int(p.updateX), int(p.updateY), int(p.updateWide), int(p.updateTall))
		}
	case steamHTMLStartRequest:
		// Steam waits for an answer to every page the browser would open.
		p := (*steamBrowserText)(msg.param)
		allowed := ev.Navigate == nil || ev.Navigate(p.browser, steamText(p.text))
		b.allow(b.surface, p.browser, allowed)
	case steamHTMLChangedTitle:
		p := (*steamBrowserText)(msg.param)
		if ev.Title != nil {
			ev.Title(p.browser, steamText(p.text))
		}
	case steamHTMLJSAlert, steamHTMLJSConfirm:
		// A page's alert or confirm waits for an answer too: it gets an OK.
		p := (*steamBrowserText)(msg.param)
		b.jsResponse(b.surface, p.browser, true)
	case steamHTMLBrowserRestarted:
		p := (*steamBrowserRestarted)(msg.param)
		if ev.Restarted != nil {
			ev.Restarted(p.old, p.browser)
		}
	default:
		steamNetHandle(msg)
	}
}

// steamText reads text of Steam's, C's, ended by a zero.
func steamText(p *byte) string {
	if p == nil {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice(p, n))
}

// steamFunction is a function of the library and the variable purego fills
// with it.
type steamFunction struct {
	to   any
	name string
}

// steamCallbacksPackedTo8: Steam packs its callbacks to 8 bytes on Windows,
// and to 4 on Linux and macOS.
const steamCallbacksPackedTo8 = runtime.GOOS == "windows"
