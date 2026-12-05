package golib

import (
	"strings"
	"testing"
)

// Steam hands pages as B, G, R, A; only the part that changed is copied,
// as R, G, B and opaque.
func TestImageCopyBGRA(t *testing.T) {
	img := NewImage(4, 3)
	bgra := make([]byte, 4*3*4)
	for i := 0; i < len(bgra); i += 4 {
		bgra[i], bgra[i+1], bgra[i+2], bgra[i+3] = 10, 20, 30, 0 // B, G, R, A
	}
	img.copyBGRA(bgra, 4, 3, 1, 1, 2, 1)
	want := Color{R: 30, G: 20, B: 10, A: 255}
	for y := range 3 {
		for x := range 4 {
			changed := y == 1 && (x == 1 || x == 2)
			got := img.Pixel(x, y)
			if changed && got != want || !changed && got != (Color{}) {
				t.Errorf("pixel %d, %d is %v, changed %t", x, y, got, changed)
			}
		}
	}
	// A part that runs off the picture, or a picture larger than it, is
	// cut, not a crash.
	img.copyBGRA(make([]byte, 8*8*4), 8, 8, 2, 2, 6, 6)
	img.copyBGRA(bgra, 4, 3, -5, -5, 100, 100)
	img.copyBGRA(bgra[:8], 4, 3, 0, 0, 4, 3)
}

// Without Steam there is no browser, and it says why; nothing else breaks.
func TestSteamBrowserWithoutSteam(t *testing.T) {
	if SteamRunning() {
		t.Skip("Steam runs")
	}
	b := NewSteamBrowser(64, 32)
	if b.Error() == nil || !strings.Contains(b.Error().Error(), "no Steam") {
		t.Errorf("Error is %v, want why there is no Steam", b.Error())
	}
	if b.Image() == nil || b.Image().Width() != 64 || b.Image().Height() != 32 {
		t.Error("the browser has no picture of its size to draw")
	}
	b.Open("https://example.com/")
	b.Mouse(&Input{}, Rectangle{Width: 64, Height: 32})
	b.Click(10, 10)
	b.Close()
	b.Close()
	if b.Painted() {
		t.Error("a browser without Steam painted")
	}
	if NewSteamBrowser(0, 10).Error() == nil {
		t.Error("a page 0 pixels wide has no error")
	}
	bad := NewSteamBrowser(8, 8)
	bad.Open("file:///c:/secret.txt")
	if bad.Error() == nil || !strings.Contains(bad.Error().Error(), "http") {
		t.Errorf("opening a file gave %v, want an error", bad.Error())
	}
}
