//go:build !js

package device

import (
	"syscall"
	"testing"
	"unsafe"
)

// A variable on the stack that a C function fills, through glCall, has to
// keep its place while glCall runs, even when the goroutine's stack grows and
// moves on the way there. When it didn't, compileShader read a status of 0
// from a shader that had compiled, and the game stopped with "the graphics
// card gave no reason", on some runs.
func TestGLCallKeepsItsPointersWhenTheStackMoves(t *testing.T) {
	now := syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemTimeAsFileTime").Addr()
	for depth := range 400 {
		written := make(chan bool)
		go func() { written <- fillFromDeep(now, depth) }()
		if !<-written {
			t.Fatalf("at a depth of %d frames, the C function wrote where the variable no longer was", depth)
		}
	}
}

// fillFromDeep calls fn, which fills a variable on this stack, from depth
// frames down, so that across depths the stack's end lands on every step of
// the way into the call.
func fillFromDeep(fn uintptr, depth int) bool {
	if depth > 0 {
		return fillFromDeep(fn, depth-1)
	}
	var filled uint64
	glCall(fn, uintptr(unsafe.Pointer(&filled)))
	return filled != 0
}
