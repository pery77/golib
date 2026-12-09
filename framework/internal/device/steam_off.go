//go:build !steam || js

package device

import (
	"errors"
	"runtime"
)

// SteamUnavailable says why this build has no Steam: it wasn't built with
// the build tag steam, or it runs in a browser.
func SteamUnavailable() error {
	if runtime.GOOS == "js" {
		return errors.New("Steam isn't in a browser: a web build plays without it")
	}
	return errors.New("the game wasn't built with the build tag steam: build it with --tags steam, with \"steamAppID\" in game.json (see docs/tooling.md#steamworks)")
}

// SteamStart does nothing without Steam, and says why.
func SteamStart(appID uint32, restartThroughSteam bool) (relaunched bool, err error) {
	return false, SteamUnavailable()
}

func SteamRunCallbacks()                                      {}
func SteamStop()                                              {}
func SteamSetAchievement(id string) bool                      { return false }
func SteamAchievement(id string) (unlocked, ok bool)          { return false, false }
func SteamClearAchievement(id string) bool                    { return false }
func SteamStoreStats() bool                                   { return false }
func SteamAchievementProgress(id string, current, max uint32) {}
func SteamLanguage() string                                   { return "" }
func SteamOnDeck() bool                                       { return false }

// Steam's browser, without Steam: there is none.

// SteamBrowserEvents are what package golib does with what a browser says.
type SteamBrowserEvents struct {
	Ready     func(call uint64, browser uint32, ok bool)
	Paint     func(browser uint32, bgra []byte, wide, tall, x, y, w, h int)
	Navigate  func(browser uint32, url string) bool
	Title     func(browser uint32, title string)
	Restarted func(old, browser uint32)
}

func SetSteamBrowserEvents(events SteamBrowserEvents) {}

// SteamBrowserCreate says why there is no browser.
func SteamBrowserCreate() (call uint64, err error) { return 0, SteamUnavailable() }

func SteamBrowserRemove(browser uint32)                             {}
func SteamBrowserLoad(browser uint32, url string)                   {}
func SteamBrowserSize(browser uint32, w, h int)                     {}
func SteamBrowserMouseMove(browser uint32, x, y int)                {}
func SteamBrowserMouseButton(browser uint32, button int, down bool) {}
func SteamBrowserWheel(browser uint32, delta int)                   {}
func SteamBrowserFocus(browser uint32, focus bool)                  {}

// Playing together through Steam, without Steam: no lobby and no messages.

// The kinds of SteamNetEvent.
const (
	SteamNetCreated = 1 + iota
	SteamNetEntered
	SteamNetJoined
	SteamNetLeft
	SteamNetJoinRequest
)

// SteamNetEvent is something Steam said about the lobby.
type SteamNetEvent struct {
	Kind  int
	Lobby uint64
	User  uint64
	Code  uint32
}

// SteamNetMessage is a message from another player.
type SteamNetMessage struct {
	From uint64
	Data []byte
}

func SteamUserID() uint64                                  { return 0 }
func SteamUserName(user uint64) string                     { return "" }
func SteamCreateLobby(members int) bool                    { return false }
func SteamJoinLobby(lobby uint64) bool                     { return false }
func SteamLeaveLobby()                                     {}
func SteamLobby() uint64                                   { return 0 }
func SteamLobbyOwner() uint64                              { return 0 }
func SteamLobbyMembers() []uint64                          { return nil }
func SteamInviteDialog() bool                              { return false }
func SteamNetEvents() []SteamNetEvent                      { return nil }
func SteamSend(to uint64, data []byte, reliable bool) bool { return false }
func SteamReceive() []SteamNetMessage                      { return nil }
