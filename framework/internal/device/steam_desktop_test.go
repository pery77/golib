//go:build steam && !js

package device

import (
	"os"
	"strings"
	"testing"
	"time"
)

// The Steamworks API loads and starts, or says that Steam isn't running:
// both show that GoLib calls it right. The test runs with golib test --tags
// steam, which puts the library that golib steam-sdk copied on the library
// search path, and is skipped without it. It plays Spacewar, Valve's app
// 480 for trying the API, and changes nothing on the Steam account.
func TestSteamStarts(t *testing.T) {
	if err := loadSteam(); err != nil {
		t.Skipf("no Steamworks API to try: run golib steam-sdk first (%v)", err)
	}
	t.Setenv("SteamAppId", "")
	os.Unsetenv("SteamAppId")
	relaunched, err := SteamStart(480, false)
	if relaunched {
		t.Fatal("SteamStart relaunched a debug build")
	}
	if os.Getenv("SteamAppId") != "480" {
		t.Errorf("SteamAppId is %q, want 480", os.Getenv("SteamAppId"))
	}
	if err != nil {
		if !strings.HasPrefix(err.Error(), "Steam didn't start: ") {
			t.Fatalf("SteamStart: %v, want Steam's own answer", err)
		}
		t.Logf("the API loaded, and Steam answered: %v", err)
		if SteamSetAchievement("ACH_WIN_ONE_GAME") || SteamLanguage() != "" || SteamOnDeck() {
			t.Error("Steam's functions answered without Steam")
		}
		return
	}
	defer SteamStop()
	SteamRunCallbacks()
	language := SteamLanguage()
	t.Logf("Steam runs: language %q, on a Steam Deck: %t", language, SteamOnDeck())
	if language == "" {
		t.Error("Steam runs and gives no language")
	}
	if _, ok := SteamAchievement("ACH_WIN_ONE_GAME"); !ok {
		t.Log("Spacewar's ACH_WIN_ONE_GAME is unknown: Steam may not have sent the stats yet")
	}
	if _, ok := SteamAchievement("GOLIB_NO_SUCH_ACHIEVEMENT"); ok {
		t.Error("an unknown achievement is ok")
	}
}

// Steam's browser makes a page and draws it: a red page comes back red.
// It needs the Steam client running and logged in, and is skipped without.
func TestSteamBrowserPaints(t *testing.T) {
	if err := loadSteam(); err != nil {
		t.Skipf("no Steamworks API to try: run golib steam-sdk first (%v)", err)
	}
	os.Unsetenv("SteamAppId")
	if _, err := SteamStart(480, false); err != nil {
		t.Skipf("Steam isn't running: %v", err)
	}
	defer SteamStop()
	if !steamBrowserLayoutOK() {
		t.Skip("Steam's browser is only on Windows")
	}
	var browser uint32
	var ready, red bool
	SetSteamBrowserEvents(SteamBrowserEvents{
		Ready: func(call uint64, b uint32, ok bool) {
			if !ok {
				t.Error("Steam couldn't make the browser")
			}
			browser, ready = b, ok
			SteamBrowserSize(b, 64, 64)
			SteamBrowserLoad(b, "data:text/html,<body style='margin:0;background:rgb(255,0,0)'></body>")
		},
		Paint: func(b uint32, bgra []byte, wide, tall, x, y, w, h int) {
			center := ((tall/2)*wide + wide/2) * 4
			red = red || bgra[center+2] > 200 && bgra[center+1] < 50 && bgra[center] < 50
		},
		Navigate: func(b uint32, url string) bool { return true },
	})
	defer SetSteamBrowserEvents(SteamBrowserEvents{})
	if _, err := SteamBrowserCreate(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for !red && time.Now().Before(deadline) {
		SteamRunCallbacks()
		time.Sleep(10 * time.Millisecond)
	}
	if !ready {
		t.Fatal("the browser never got ready")
	}
	SteamBrowserRemove(browser)
	if !red {
		t.Error("the red page never came back red")
	}
}

// A lobby is made, with this player as its owner and only member, and left:
// that shows the lobby's calls and the layouts of LobbyCreated_t and
// LobbyEnter_t are Steam's. A message this player sends itself shows the
// layout of SteamNetworkingMessage_t. It needs the Steam client running
// and logged in, and is skipped without; it plays Spacewar, app 480.
func TestSteamLobby(t *testing.T) {
	if err := loadSteam(); err != nil {
		t.Skipf("no Steamworks API to try: run golib steam-sdk first (%v)", err)
	}
	if _, err := SteamStart(480, false); err != nil {
		t.Skipf("no Steam to try: %v", err)
	}
	defer SteamStop()
	me := SteamUserID()
	if me == 0 || SteamUserName(me) == "" {
		t.Fatalf("this player is %d, %q", me, SteamUserName(me))
	}
	if !SteamCreateLobby(4) {
		t.Fatal("Steam didn't take the request for a lobby")
	}
	var events []SteamNetEvent
	deadline := time.Now().Add(15 * time.Second)
	for SteamLobby() == 0 && time.Now().Before(deadline) {
		SteamRunCallbacks()
		events = append(events, SteamNetEvents()...)
		time.Sleep(20 * time.Millisecond)
	}
	events = append(events, SteamNetEvents()...)
	t.Logf("events: %+v", events)
	lobby := SteamLobby()
	if lobby == 0 {
		t.Fatal("no lobby after 15 seconds")
	}
	created, entered := false, false
	for _, e := range events {
		created = created || e.Kind == SteamNetCreated && e.Lobby == lobby && e.Code == steamResultOK
		entered = entered || e.Kind == SteamNetEntered && e.Lobby == lobby && e.Code == steamEnterSuccess
	}
	if !created || !entered {
		t.Errorf("lobby %d: made %t, entered %t", lobby, created, entered)
	}
	if owner := SteamLobbyOwner(); owner != me {
		t.Errorf("the lobby's owner is %d, not this player, %d", owner, me)
	}
	if members := SteamLobbyMembers(); len(members) != 1 || members[0] != me {
		t.Errorf("the lobby's members are %v, want only %d", members, me)
	}
	if !SteamSend(me, []byte("hello"), true) {
		t.Error("Steam didn't take a message to this player itself")
	} else {
		var got []SteamNetMessage
		for deadline := time.Now().Add(5 * time.Second); len(got) == 0 && time.Now().Before(deadline); {
			SteamRunCallbacks()
			got = append(got, SteamReceive()...)
			time.Sleep(20 * time.Millisecond)
		}
		if len(got) != 1 || got[0].From != me || string(got[0].Data) != "hello" {
			t.Errorf("a message to this player itself came back as %+v", got)
		}
	}
	SteamLeaveLobby()
	if SteamLobby() != 0 || len(SteamLobbyMembers()) != 0 {
		t.Error("still in the lobby after leaving it")
	}
}
