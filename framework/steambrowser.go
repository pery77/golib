package golib

import (
	"errors"
	"fmt"
	"net/url"

	"golib/internal/device"
)

// SteamBrowser is a web page that Steam's own browser draws for the game,
// off the screen, as a picture the game draws where it likes: for what
// only a page can show, such as the official player of a stream on Twitch
// or YouTube, whose rules allow no other. Steam's browser plays their video
// and sound (it is Chromium, with H.264, VP9, AV1, AAC and Opus), and opens
// no window over the game: the page is an [Image].
//
//	// In the scene's constructor, once Run has started Steam:
//	s.stream = golib.NewSteamBrowser(1280, 720)
//	s.stream.Open("https://example.com/player.html")
//
//	s.stream.Mouse(input, area)                                  // in Update
//	screen.DrawImage(s.stream.Image(), area.X, area.Y)           // in Draw
//	s.stream.Close()                                             // when done
//
// It needs Steam: a game built with the build tag steam that Steam runs
// for (see [SteamRunning]). Without it, [SteamBrowser.Error] says why, and
// the picture stays transparent. It is in Windows builds only, for now.
//
// The page may only go to pages on the host of the address Open gave, so a
// link clicked in it can't take the game's screen elsewhere; links that
// would open a new window are ignored. A page's alerts and confirms get an
// OK. Browsers play sound only after a click on the page, as any browser:
// pass the mouse to it with Mouse, or click it from the game with Click.
type SteamBrowser struct {
	width, height int
	image         *Image
	call          uint64 // Steam's call that makes it, until it is ready
	handle        uint32 // Steam's browser, once ready
	ready         bool
	closed        bool
	err           error
	address       string // the page asked for
	host          string // the pages it may go to
	title         string
	painted       bool
	buttons       [3]bool // the mouse buttons pressed over the page
	lastX, lastY  int
}

// The browsers Steam is making or has made, by its call and by its handle,
// for its callbacks.
var steamBrowsers = struct {
	byCall   map[uint64]*SteamBrowser
	byHandle map[uint32]*SteamBrowser
	hooked   bool
}{byCall: map[uint64]*SteamBrowser{}, byHandle: map[uint32]*SteamBrowser{}}

// NewSteamBrowser asks Steam for a browser whose page is width by height
// pixels, 1 to 4096 each way. Steam makes it in a moment; the page given to
// Open meanwhile opens then. Call it once Run has started, from a scene:
// Steam starts with Run.
func NewSteamBrowser(width, height int) *SteamBrowser {
	b := &SteamBrowser{width: width, height: height, image: NewImage(width, height)}
	if err := b.image.sizeError(); err != nil {
		b.err = fmt.Errorf("golib.NewSteamBrowser(%d, %d): a page is 1 to %d pixels wide and high", width, height, maxImageSide)
		return b
	}
	if !SteamRunning() {
		why := SteamError()
		if why == nil {
			why = errors.New("Steam isn't running")
		}
		b.err = fmt.Errorf("golib.NewSteamBrowser: no Steam, so no browser: %w", why)
		return b
	}
	hookSteamBrowsers()
	call, err := device.SteamBrowserCreate()
	if err != nil {
		b.err = fmt.Errorf("golib.NewSteamBrowser: %w", err)
		return b
	}
	b.call = call
	steamBrowsers.byCall[call] = b
	return b
}

// Open shows the page at address, an https:// or http:// one, now or as
// soon as Steam has made the browser.
func (b *SteamBrowser) Open(address string) {
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		b.err = fmt.Errorf("golib.SteamBrowser.Open(%q): give a whole http:// or https:// address", address)
		return
	}
	b.address, b.host = address, u.Hostname()
	if b.ready && !b.closed {
		device.SteamBrowserLoad(b.handle, address)
	}
}

// Image is the page as Steam last drew it, for Screen.DrawImage:
// transparent until it first does.
func (b *SteamBrowser) Image() *Image { return b.image }

// Painted reports whether Steam has drawn the page at least once.
func (b *SteamBrowser) Painted() bool { return b.painted }

// Title is the page's title, as it last said.
func (b *SteamBrowser) Title() string { return b.title }

// Error says why there is no page: no Steam, a build without the build tag
// steam, or a browser Steam couldn't make. It is nil while all is well.
func (b *SteamBrowser) Error() error { return b.err }

// Mouse passes the mouse to the page while it is over area, the place on
// the screen the page is drawn at, whatever its scale: moving, the left,
// right and middle buttons, and the wheel. Call it in Update.
func (b *SteamBrowser) Mouse(input *Input, area Rectangle) {
	if !b.ready || b.closed || area.Width <= 0 || area.Height <= 0 {
		return
	}
	mx, my := input.MousePosition()
	over := area.Contains(mx, my)
	x := int((mx - area.X) * float32(b.width) / area.Width)
	y := int((my - area.Y) * float32(b.height) / area.Height)
	if over && (x != b.lastX || y != b.lastY) {
		b.lastX, b.lastY = x, y
		device.SteamBrowserMouseMove(b.handle, x, y)
	}
	for i, button := range []MouseButton{MouseLeft, MouseRight, MouseMiddle} {
		down := input.MouseDown(button)
		switch {
		case down && !b.buttons[i] && over:
			b.buttons[i] = true
			device.SteamBrowserMouseButton(b.handle, i, true)
		case !down && b.buttons[i]:
			b.buttons[i] = false
			device.SteamBrowserMouseButton(b.handle, i, false)
		}
	}
	if wheel := input.MouseWheel(); over && wheel != 0 {
		device.SteamBrowserWheel(b.handle, int(wheel*120))
	}
}

// Click clicks the left mouse button at x, y of the page, in its pixels, as
// a player would. A browser takes it as the player's own click, so it lets
// the page play sound: a page made to start its player on a click starts
// it with sound.
func (b *SteamBrowser) Click(x, y int) {
	if !b.ready || b.closed {
		return
	}
	device.SteamBrowserMouseMove(b.handle, x, y)
	device.SteamBrowserMouseButton(b.handle, 0, true)
	device.SteamBrowserMouseButton(b.handle, 0, false)
	b.lastX, b.lastY = x, y
}

// Close closes the page, stops its sound and frees its picture.
func (b *SteamBrowser) Close() {
	if b.closed {
		return
	}
	b.closed = true
	if b.ready {
		device.SteamBrowserRemove(b.handle)
		delete(steamBrowsers.byHandle, b.handle)
	}
	delete(steamBrowsers.byCall, b.call)
	loadedImages.free(b.image)
}

// hookSteamBrowsers gives Steam's browser callbacks to the browsers, once.
func hookSteamBrowsers() {
	if steamBrowsers.hooked {
		return
	}
	steamBrowsers.hooked = true
	device.SetSteamBrowserEvents(device.SteamBrowserEvents{
		Ready: func(call uint64, handle uint32, ok bool) {
			b := steamBrowsers.byCall[call]
			delete(steamBrowsers.byCall, call)
			switch {
			case b == nil:
			case !ok:
				b.err = errors.New("golib.NewSteamBrowser: Steam couldn't make the browser")
			case b.closed:
				device.SteamBrowserRemove(handle)
			default:
				b.ready, b.handle = true, handle
				steamBrowsers.byHandle[handle] = b
				device.SteamBrowserSize(handle, b.width, b.height)
				if b.address != "" {
					device.SteamBrowserLoad(handle, b.address)
				}
			}
		},
		Paint: func(handle uint32, bgra []byte, wide, tall, x, y, w, h int) {
			if b := steamBrowsers.byHandle[handle]; b != nil {
				b.image.copyBGRA(bgra, wide, tall, x, y, w, h)
				b.painted = true
			}
		},
		Navigate: func(handle uint32, address string) bool {
			b := steamBrowsers.byHandle[handle]
			if b == nil {
				return false
			}
			u, err := url.Parse(address)
			return err == nil && (address == b.address || u.Hostname() == b.host)
		},
		Title: func(handle uint32, title string) {
			if b := steamBrowsers.byHandle[handle]; b != nil {
				b.title = title
			}
		},
		Restarted: func(old, handle uint32) {
			// Steam's browser process started again: the same page in the
			// new browser.
			if b := steamBrowsers.byHandle[old]; b != nil {
				delete(steamBrowsers.byHandle, old)
				b.handle = handle
				steamBrowsers.byHandle[handle] = b
				device.SteamBrowserSize(handle, b.width, b.height)
				if b.address != "" {
					device.SteamBrowserLoad(handle, b.address)
				}
			}
		},
	})
}

// copyBGRA puts the part x, y, w, h of a picture of Steam's, B, G, R, A,
// wide by tall, into the image, as opaque pixels: the part that changed.
// What falls outside the image is left out.
func (img *Image) copyBGRA(bgra []byte, wide, tall, x, y, w, h int) {
	img.mu.Lock()
	defer img.mu.Unlock()
	if img.pixels == nil {
		return
	}
	x1, y1 := min(x+w, wide, img.width), min(y+h, tall, img.height)
	x, y = max(x, 0), max(y, 0)
	if x >= x1 || y >= y1 || len(bgra) < wide*tall*4 {
		return
	}
	for row := y; row < y1; row++ {
		src := bgra[(row*wide+x)*4 : (row*wide+x1)*4]
		dst := img.pixels[(row*img.width+x)*4 : (row*img.width+x1)*4]
		for i := 0; i < len(src); i += 4 {
			dst[i], dst[i+1], dst[i+2], dst[i+3] = src[i+2], src[i+1], src[i], 255
		}
	}
	img.sharp.changed, img.smooth.changed = true, true
}
