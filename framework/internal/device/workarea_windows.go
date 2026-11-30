//go:build !js

package device

import (
	"syscall"
	"unsafe"

	rl "github.com/gen2brain/raylib-go/raylib"
)

var (
	monitorFromWindow = syscall.NewLazyDLL("user32.dll").NewProc("MonitorFromWindow")
	getMonitorInfo    = syscall.NewLazyDLL("user32.dll").NewProc("GetMonitorInfoW")
)

// monitorDefaultToNearest asks MonitorFromWindow for the monitor nearest to a
// window that is on none.
const monitorDefaultToNearest = 2

// winRect is Windows's RECT.
type winRect struct{ Left, Top, Right, Bottom int32 }

// winMonitorInfo is Windows's MONITORINFO.
type winMonitorInfo struct {
	Size    uint32
	Monitor winRect
	Work    winRect
	Flags   uint32
}

// WorkArea returns the part of the monitor the window is on that the taskbar
// leaves free, from the monitor's top-left corner. The whole monitor when
// Windows doesn't say.
func WorkArea() (x, y, width, height int) {
	info := winMonitorInfo{Size: uint32(unsafe.Sizeof(winMonitorInfo{}))}
	monitor, _, _ := monitorFromWindow.Call(uintptr(rl.GetWindowHandle()), monitorDefaultToNearest)
	if monitor != 0 {
		if ok, _, _ := getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok != 0 {
			return int(info.Work.Left - info.Monitor.Left), int(info.Work.Top - info.Monitor.Top),
				int(info.Work.Right - info.Work.Left), int(info.Work.Bottom - info.Work.Top)
		}
	}
	_, _, width, height = MonitorBounds()
	return 0, 0, width, height
}
