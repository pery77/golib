package golib

import (
	"fmt"

	"golib/internal/device"
)

// Playing online with friends through Steam: one player makes a lobby,
// Steam's room for the players of one game, and invites friends to it from
// Steam's overlay; a friend who accepts joins it; and the members send each
// other messages, which Steam carries through its relays, with no address
// to type and no port to open. The game decides what the messages say and
// who keeps the game: usually the lobby's owner, who made it.
//
//	golib.SteamCreateLobby(4)                  // the host, from a menu
//	for _, e := range golib.SteamLobbyEvents() // every update, host and friends
//	golib.SteamInviteFriends()                 // once SteamLobbyEntered came
//	golib.SteamSend(owner, data, true)         // a message to another member
//	for _, m := range golib.SteamReceive()     // the messages that came
//
// It needs Steam: a game built with the build tag steam that Steam runs for
// (see SteamRunning). Without it every function does nothing: there is no
// lobby, nobody to send to and nothing comes.

// SteamID is a player's or a lobby's ID on Steam. 0 is none.
type SteamID uint64

// SteamLobbyEventKind says what a SteamLobbyEvent is.
type SteamLobbyEventKind int

// The kinds of SteamLobbyEvent.
const (
	// SteamLobbyEntered: this player is in Lobby now, the one it made or
	// joined.
	SteamLobbyEntered SteamLobbyEventKind = iota + 1
	// SteamLobbyFailed: Steam couldn't make the lobby, or this player
	// couldn't join it: Err says why.
	SteamLobbyFailed
	// SteamMemberJoined: Member came into the lobby.
	SteamMemberJoined
	// SteamMemberLeft: Member left the lobby, or Steam lost it.
	SteamMemberLeft
	// SteamJoinRequested: the player accepted Member's invitation to Lobby
	// in Steam, or chose "Join game" on a friend in Steam's list. Nothing
	// is joined until the game calls SteamJoinLobby(Lobby).
	SteamJoinRequested
)

// SteamLobbyEvent is something that happened to the lobby.
type SteamLobbyEvent struct {
	Kind   SteamLobbyEventKind
	Lobby  SteamID
	Member SteamID // who joined or left, or whose invitation was accepted
	Err    error   // why, for SteamLobbyFailed
}

// SteamMessage is a message from another member of the lobby.
type SteamMessage struct {
	From SteamID
	Data []byte
}

// SteamUser returns this player's Steam ID, or 0 without Steam.
func SteamUser() SteamID {
	if !SteamRunning() {
		return 0
	}
	return SteamID(device.SteamUserID())
}

// SteamName returns the name a player shows on Steam: this player's, or a
// friend's or a lobby member's. It is "" without Steam, and may be "" or
// "[unknown]" for a player Steam hasn't told this machine about yet.
func SteamName(player SteamID) string {
	if !SteamRunning() {
		return ""
	}
	return device.SteamUserName(uint64(player))
}

// SteamCreateLobby makes a lobby for up to maxPlayers players, this one
// included, that friends can join: those invited, and those who choose
// "Join game" on this player in Steam's list of friends. This player leaves
// any lobby it was in. SteamLobbyEntered comes when it is made, or
// SteamLobbyFailed.
func SteamCreateLobby(maxPlayers int) {
	if !SteamRunning() {
		return
	}
	maxPlayers = min(max(maxPlayers, 1), 250)
	if !device.SteamCreateLobby(maxPlayers) {
		steamLobbyFailed(0, "Steam didn't take the request")
	}
}

// SteamJoinLobby enters a lobby, such as the one of a SteamJoinRequested
// event, leaving any other. SteamLobbyEntered comes when this player is in
// it, or SteamLobbyFailed.
func SteamJoinLobby(lobby SteamID) {
	if !SteamRunning() {
		return
	}
	if !device.SteamJoinLobby(uint64(lobby)) {
		steamLobbyFailed(lobby, "Steam didn't take the request")
	}
}

// SteamLeaveLobby leaves the lobby this player is in. Its owner leaving
// gives the lobby to another member: a game that the owner keeps ends for
// everyone then, as the game decides.
func SteamLeaveLobby() {
	if SteamRunning() {
		device.SteamLeaveLobby()
	}
}

// SteamInviteFriends opens Steam's overlay on the player's friends, to
// invite them to the lobby: a friend gets the invitation in Steam's chat.
// It does nothing out of a lobby. Steam draws its overlay over the window
// because Run starts Steam before it opens the window; a friend can also be
// invited from Steam's own list of friends, or join from it.
func SteamInviteFriends() {
	if SteamRunning() {
		device.SteamInviteDialog()
	}
}

// SteamLobby returns the lobby this player is in, or 0.
func SteamLobby() SteamID {
	if !SteamRunning() {
		return 0
	}
	return SteamID(device.SteamLobby())
}

// SteamLobbyOwner returns the lobby's owner: who made it, until it leaves.
// 0 out of a lobby.
func SteamLobbyOwner() SteamID {
	if !SteamRunning() {
		return 0
	}
	return SteamID(device.SteamLobbyOwner())
}

// SteamLobbyMembers returns the players in the lobby, this one included,
// in the order they came, or none out of a lobby.
func SteamLobbyMembers() []SteamID {
	if !SteamRunning() {
		return nil
	}
	var out []SteamID
	for _, m := range device.SteamLobbyMembers() {
		out = append(out, SteamID(m))
	}
	return out
}

// steamLobbyLate are the lobby's events that GoLib itself made, such as a
// request Steam refused at once, for the next SteamLobbyEvents.
var steamLobbyLate []SteamLobbyEvent

func steamLobbyFailed(lobby SteamID, why string) {
	steamLobbyLate = append(steamLobbyLate, SteamLobbyEvent{Kind: SteamLobbyFailed, Lobby: lobby, Err: fmt.Errorf("golib: no Steam lobby: %s", why)})
}

// SteamLobbyEvents returns what happened to the lobby since the last call:
// call it every update while playing online, or waiting for an invitation.
// A game started by Steam for an invitation, as a game sold on Steam is,
// gets SteamJoinRequested for it in its first call.
func SteamLobbyEvents() []SteamLobbyEvent {
	out := steamLobbyLate
	steamLobbyLate = nil
	if !SteamRunning() {
		return out
	}
	for _, e := range device.SteamNetEvents() {
		event := SteamLobbyEvent{Lobby: SteamID(e.Lobby), Member: SteamID(e.User)}
		switch e.Kind {
		case device.SteamNetCreated:
			if e.Code == 1 {
				continue // SteamLobbyEntered follows
			}
			event.Kind = SteamLobbyFailed
			event.Err = fmt.Errorf("golib: Steam couldn't make the lobby (EResult %d)", e.Code)
		case device.SteamNetEntered:
			event.Kind = SteamLobbyEntered
			if e.Code != 1 {
				event.Kind = SteamLobbyFailed
				event.Err = fmt.Errorf("golib: couldn't join the Steam lobby: %s", steamEnterResponse(e.Code))
			}
		case device.SteamNetJoined:
			event.Kind = SteamMemberJoined
		case device.SteamNetLeft:
			event.Kind = SteamMemberLeft
		case device.SteamNetJoinRequest:
			event.Kind = SteamJoinRequested
		default:
			continue
		}
		out = append(out, event)
	}
	return out
}

// steamEnterResponse says what Steam's EChatRoomEnterResponse means.
func steamEnterResponse(code uint32) string {
	switch code {
	case 2:
		return "the lobby is gone"
	case 3:
		return "it isn't open to this player"
	case 4:
		return "it is full"
	case 6:
		return "this player is banned from it"
	case 7:
		return "this Steam account is limited, and can't join"
	case 10:
		return "a member of it blocked this player"
	case 11:
		return "this player blocked a member of it"
	case 15:
		return "too many tries: wait a moment"
	}
	return fmt.Sprintf("Steam said no (EChatRoomEnterResponse %d)", code)
}

// SteamSend sends data to another member of the lobby, and reports whether
// Steam took it. Reliable messages arrive whole, once and in the order they
// were sent, up to 512 KB each; unreliable ones may not arrive, and are for
// what is sent again soon anyway, best under 1200 bytes, one packet. It
// is false without Steam, out of a lobby, and when Steam has too much
// waiting for that player, as when it is gone. The first message to a
// player takes a moment longer, while Steam finds the way.
func SteamSend(to SteamID, data []byte, reliable bool) bool {
	if !SteamRunning() || SteamLobby() == 0 {
		return false
	}
	return device.SteamSend(uint64(to), data, reliable)
}

// SteamReceive returns the messages the other members of the lobby sent
// since the last call, in the order they came. Only members of this
// player's lobby can send to it: Steam drops what others send.
func SteamReceive() []SteamMessage {
	if !SteamRunning() {
		return nil
	}
	var out []SteamMessage
	for _, m := range device.SteamReceive() {
		out = append(out, SteamMessage{From: SteamID(m.From), Data: m.Data})
	}
	return out
}
