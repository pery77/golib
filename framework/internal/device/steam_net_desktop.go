//go:build steam && !js

package device

import (
	"encoding/binary"
	"os"
	"strconv"
	"unsafe"
)

// Playing together through Steam: a lobby, Steam's room for players who
// play one game together, made by one player, who invites friends to it,
// and messages between its members, carried by Steam's relays from one
// player's machine to another's, with no address or port to open
// (ISteamMatchmaking, ISteamFriends and ISteamNetworkingMessages).
//
// Steam's callbacks come through manual dispatch (steamDispatch), as plain
// structures, whose fields are read here at their offsets: Steam packs them
// to 8 bytes on Windows and to 4 on Linux and macOS, which moves some.

// The callbacks and call results these handle, k_iCallback in the SDK's
// headers.
const (
	steamLobbyEnter            = 504  // LobbyEnter_t
	steamLobbyChatUpdate       = 506  // LobbyChatUpdate_t
	steamLobbyCreated          = 513  // LobbyCreated_t
	steamLobbyJoinRequested    = 333  // GameLobbyJoinRequested_t
	steamNetSessionRequest     = 1251 // SteamNetworkingMessagesSessionRequest_t
	steamNetSessionFailed      = 1252 // SteamNetworkingMessagesSessionFailed_t
	steamLobbyFriendsOnly      = 1    // ELobbyType's k_ELobbyTypeFriendsOnly
	steamEnterSuccess          = 1    // EChatRoomEnterResponse's k_EChatRoomEnterResponseSuccess
	steamResultOK              = 1    // EResult's k_EResultOK
	steamIdentitySteamID       = 16   // ESteamNetworkingIdentityType's k_ESteamNetworkingIdentityType_SteamID
	steamSendReliableNoNagle   = 8 | 1
	steamSendUnreliableNoNagle = 1 // unreliable, sent at once
	steamSendAutoRestart       = 32
	steamMemberEntered         = 0x01 // EChatMemberStateChange
	steamMemberGone            = 0x02 | 0x04 | 0x08 | 0x10
	steamReceiveBatch          = 64
	steamMessageDataOffset     = 0  // SteamNetworkingMessage_t's m_pData
	steamMessageSizeOffset     = 8  // its m_cbSize
	steamMessagePeerOffset     = 16 // its m_identityPeer, a SteamNetworkingIdentity
	steamIdentitySteamIDField  = 8  // a SteamNetworkingIdentity's m_steamID64
)

// steamIdentity is SteamNetworkingIdentity, packed to 1 byte in every
// system: its type, its size, and 128 bytes that hold a Steam ID in their
// first 8.
type steamIdentity struct {
	kind int32
	size int32
	id   uint64
	_    [120]byte
}

func steamIdentityOf(user uint64) steamIdentity {
	return steamIdentity{kind: steamIdentitySteamID, size: 8, id: user}
}

// The kinds of SteamNetEvent.
const (
	SteamNetCreated     = 1 + iota // a lobby was made, or wasn't: Code is Steam's EResult
	SteamNetEntered                // this player is in Lobby, or isn't: Code is Steam's EChatRoomEnterResponse
	SteamNetJoined                 // User came into the lobby
	SteamNetLeft                   // User left it, or was dropped
	SteamNetJoinRequest            // the player asked Steam to join Lobby, a friend's, User's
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

var steamNet struct {
	user, friends, matchmaking, messages, utils uintptr // the interfaces, once Steam runs
	relays                                      bool    // Steam's relays were asked for

	lobby  uint64 // the lobby this player is in, or 0
	events []SteamNetEvent
	waiting map[uint64]bool // players who asked for a session before they were seen in the lobby

	userInterface        func() uintptr
	friendsInterface     func() uintptr
	matchmakingInterface func() uintptr
	messagesInterface    func() uintptr
	utilsInterface       func() uintptr

	steamID        func(self uintptr) uint64
	personaName    func(self uintptr) string
	friendName     func(self uintptr, user uint64) string
	inviteDialog   func(self uintptr, lobby uint64)
	createLobby    func(self uintptr, kind int32, members int32) uint64
	joinLobby      func(self uintptr, lobby uint64) uint64
	leaveLobby     func(self uintptr, lobby uint64)
	memberCount    func(self uintptr, lobby uint64) int32
	memberByIndex  func(self uintptr, lobby uint64, index int32) uint64
	lobbyOwner     func(self uintptr, lobby uint64) uint64
	sendToUser     func(self uintptr, to *steamIdentity, data unsafe.Pointer, size uint32, flags int32, channel int32) int32
	receive        func(self uintptr, channel int32, out *unsafe.Pointer, max int32) int32
	acceptSession  func(self uintptr, from *steamIdentity) bool
	closeSession   func(self uintptr, from *steamIdentity) bool
	releaseMessage func(msg unsafe.Pointer)
	initRelays     func(self uintptr)
}

// steamNetFunctions are the lobby's and the messages' functions, for
// loadSteam.
func steamNetFunctions() []steamFunction {
	n := &steamNet
	return []steamFunction{
		{&n.userInterface, steamUserInterface},
		{&n.friendsInterface, steamFriendsInterface},
		{&n.matchmakingInterface, steamMatchmakingInterface},
		{&n.messagesInterface, steamMessagesInterface},
		{&n.utilsInterface, steamNetworkingUtilsInterface},
		{&n.steamID, "SteamAPI_ISteamUser_GetSteamID"},
		{&n.personaName, "SteamAPI_ISteamFriends_GetPersonaName"},
		{&n.friendName, "SteamAPI_ISteamFriends_GetFriendPersonaName"},
		{&n.inviteDialog, "SteamAPI_ISteamFriends_ActivateGameOverlayInviteDialog"},
		{&n.createLobby, "SteamAPI_ISteamMatchmaking_CreateLobby"},
		{&n.joinLobby, "SteamAPI_ISteamMatchmaking_JoinLobby"},
		{&n.leaveLobby, "SteamAPI_ISteamMatchmaking_LeaveLobby"},
		{&n.memberCount, "SteamAPI_ISteamMatchmaking_GetNumLobbyMembers"},
		{&n.memberByIndex, "SteamAPI_ISteamMatchmaking_GetLobbyMemberByIndex"},
		{&n.lobbyOwner, "SteamAPI_ISteamMatchmaking_GetLobbyOwner"},
		{&n.sendToUser, "SteamAPI_ISteamNetworkingMessages_SendMessageToUser"},
		{&n.receive, "SteamAPI_ISteamNetworkingMessages_ReceiveMessagesOnChannel"},
		{&n.acceptSession, "SteamAPI_ISteamNetworkingMessages_AcceptSessionWithUser"},
		{&n.closeSession, "SteamAPI_ISteamNetworkingMessages_CloseSessionWithUser"},
		{&n.releaseMessage, "SteamAPI_SteamNetworkingMessage_t_Release"},
		{&n.initRelays, "SteamAPI_ISteamNetworkingUtils_InitRelayNetworkAccess"},
	}
}

// startSteamNet finds the interfaces, once Steam has started, and reads the
// lobby the game was started to join, as Steam starts a game for a friend's
// invitation: with +connect_lobby and the lobby's ID.
func startSteamNet() {
	n := &steamNet
	n.user, n.friends, n.matchmaking = n.userInterface(), n.friendsInterface(), n.matchmakingInterface()
	n.messages, n.utils = n.messagesInterface(), n.utilsInterface()
	n.lobby, n.events, n.relays = 0, nil, false
	for i, arg := range os.Args {
		if arg == "+connect_lobby" && i+1 < len(os.Args) {
			if lobby, err := strconv.ParseUint(os.Args[i+1], 10, 64); err == nil && lobby != 0 {
				n.events = append(n.events, SteamNetEvent{Kind: SteamNetJoinRequest, Lobby: lobby})
			}
		}
	}
}

// steamNetReady says whether Steam runs with every interface the lobby
// needs.
func steamNetReady() bool {
	n := &steamNet
	return steam.running && n.user != 0 && n.friends != 0 && n.matchmaking != 0 && n.messages != 0
}

// steamNetRelays asks Steam to reach its relays now, so that the first
// message doesn't wait for them.
func steamNetRelays() {
	if !steamNet.relays && steamNet.utils != 0 {
		steamNet.initRelays(steamNet.utils)
		steamNet.relays = true
	}
}

// SteamUserID is this player's Steam ID, or 0 without Steam.
func SteamUserID() uint64 {
	if !steamNetReady() {
		return 0
	}
	return steamNet.steamID(steamNet.user)
}

// SteamUserName is the name a player shows on Steam: this player's, or a
// friend's or another member's of the lobby.
func SteamUserName(user uint64) string {
	if !steamNetReady() {
		return ""
	}
	if user == SteamUserID() {
		return steamNet.personaName(steamNet.friends)
	}
	return steamNet.friendName(steamNet.friends, user)
}

// SteamCreateLobby asks Steam for a lobby for friends, of up to members
// players; SteamNetEntered says when this player is in it.
func SteamCreateLobby(members int) bool {
	if !steamNetReady() {
		return false
	}
	steamNetRelays()
	SteamLeaveLobby()
	return steamNet.createLobby(steamNet.matchmaking, steamLobbyFriendsOnly, int32(members)) != 0
}

// SteamJoinLobby asks Steam to enter a lobby; SteamNetEntered says when.
func SteamJoinLobby(lobby uint64) bool {
	if !steamNetReady() || lobby == 0 {
		return false
	}
	steamNetRelays()
	if lobby == steamNet.lobby {
		return true
	}
	SteamLeaveLobby()
	return steamNet.joinLobby(steamNet.matchmaking, lobby) != 0
}

// SteamLeaveLobby leaves the lobby this player is in, and ends the
// sessions with its members.
func SteamLeaveLobby() {
	n := &steamNet
	if !steamNetReady() || n.lobby == 0 {
		n.lobby = 0
		return
	}
	me := SteamUserID()
	for _, m := range SteamLobbyMembers() {
		if m == me {
			continue
		}
		id := steamIdentityOf(m)
		n.closeSession(n.messages, &id)
	}
	n.leaveLobby(n.matchmaking, n.lobby)
	n.lobby, n.waiting = 0, nil
}

// SteamLobby is the lobby this player is in, or 0.
func SteamLobby() uint64 {
	if !steamNetReady() {
		return 0
	}
	return steamNet.lobby
}

// SteamLobbyOwner is the player who owns the lobby: who made it, until it
// leaves, when Steam gives it to another member.
func SteamLobbyOwner() uint64 {
	if SteamLobby() == 0 {
		return 0
	}
	return steamNet.lobbyOwner(steamNet.matchmaking, steamNet.lobby)
}

// SteamLobbyMembers are the players in the lobby, this one included.
func SteamLobbyMembers() []uint64 {
	if SteamLobby() == 0 {
		return nil
	}
	n := &steamNet
	count := n.memberCount(n.matchmaking, n.lobby)
	members := make([]uint64, 0, count)
	for i := range count {
		if m := n.memberByIndex(n.matchmaking, n.lobby, i); m != 0 {
			members = append(members, m)
		}
	}
	return members
}

// SteamInviteDialog opens Steam's overlay on its list of friends to invite
// to the lobby.
func SteamInviteDialog() bool {
	if SteamLobby() == 0 {
		return false
	}
	steamNet.inviteDialog(steamNet.friends, steamNet.lobby)
	return true
}

// SteamNetEvents returns what Steam said about the lobby since the last
// call.
func SteamNetEvents() []SteamNetEvent {
	events := steamNet.events
	steamNet.events = nil
	return events
}

// SteamSend sends data to another player, reliably, in order, or not, and
// says whether Steam took it: false when it has too much waiting for that
// player, or no way to reach it.
func SteamSend(to uint64, data []byte, reliable bool) bool {
	if !steamNetReady() || to == 0 || len(data) == 0 {
		return false
	}
	flags := int32(steamSendUnreliableNoNagle | steamSendAutoRestart)
	if reliable {
		flags = steamSendReliableNoNagle | steamSendAutoRestart
	}
	id := steamIdentityOf(to)
	return steamNet.sendToUser(steamNet.messages, &id, unsafe.Pointer(&data[0]), uint32(len(data)), flags, 0) == steamResultOK
}

// SteamReceive returns the messages that came in since the last call.
func SteamReceive() []SteamNetMessage {
	if !steamNetReady() {
		return nil
	}
	n := &steamNet
	var out []SteamNetMessage
	var batch [steamReceiveBatch]unsafe.Pointer
	for {
		count := n.receive(n.messages, 0, &batch[0], steamReceiveBatch)
		for _, msg := range batch[:max(0, count)] {
			out = append(out, steamReadMessage(msg))
			n.releaseMessage(msg)
		}
		if count < steamReceiveBatch {
			return out
		}
	}
}

// steamReadMessage copies a SteamNetworkingMessage_t's data and sender out
// of Steam's memory, before it is released.
func steamReadMessage(p unsafe.Pointer) SteamNetMessage {
	data := *(*unsafe.Pointer)(unsafe.Add(p, steamMessageDataOffset))
	size := *(*int32)(unsafe.Add(p, steamMessageSizeOffset))
	from := steamU64(p, steamMessagePeerOffset+steamIdentitySteamIDField)
	var copied []byte
	if data != nil && size > 0 {
		copied = append([]byte(nil), unsafe.Slice((*byte)(data), int(size))...)
	}
	return SteamNetMessage{From: from, Data: copied}
}

// steamU64 reads a uint64 at offset bytes into p, aligned or not.
func steamU64(p unsafe.Pointer, offset int) uint64 {
	return binary.LittleEndian.Uint64(unsafe.Slice((*byte)(unsafe.Add(p, offset)), 8))
}

func steamU32(p unsafe.Pointer, offset int) uint32 {
	return binary.LittleEndian.Uint32(unsafe.Slice((*byte)(unsafe.Add(p, offset)), 4))
}

// steamAfterResult is where a uint64 that follows a 4-byte field starts:
// at 8 where Steam packs its structures to 8 bytes, and at 4 where it packs
// them to 4.
func steamAfterResult() int {
	if steamCallbacksPackedTo8 {
		return 8
	}
	return 4
}

// steamNetCallResult handles the end of a lobby's call, LobbyCreated_t or
// LobbyEnter_t, and says whether it was one.
func steamNetCallResult(call uint64, callback int32) bool {
	switch callback {
	case steamLobbyCreated:
		var buf [16]byte
		var failed bool
		ok := steam.callResult(steam.pipe, call, unsafe.Pointer(&buf[0]), int32(8+steamAfterResult()), steamLobbyCreated, &failed)
		result := binary.LittleEndian.Uint32(buf[0:4])
		lobby := binary.LittleEndian.Uint64(buf[steamAfterResult():])
		if !ok || failed {
			result = 0
		}
		steamNet.events = append(steamNet.events, SteamNetEvent{Kind: SteamNetCreated, Lobby: lobby, Code: result})
		return true
	case steamLobbyEnter:
		var buf [24]byte
		var failed bool
		if steam.callResult(steam.pipe, call, unsafe.Pointer(&buf[0]), 20, steamLobbyEnter, &failed) && !failed {
			steamNetEntered(unsafe.Pointer(&buf[0]))
		}
		return true
	}
	return false
}

// steamNetHandle handles a callback of the lobby's or the messages', and
// says whether it was one.
func steamNetHandle(msg *steamCallbackMsg) bool {
	n := &steamNet
	p := msg.param
	switch msg.callback {
	case steamLobbyEnter:
		steamNetEntered(p)
	case steamLobbyChatUpdate:
		lobby, user, state := steamU64(p, 0), steamU64(p, 8), steamU32(p, 24)
		if lobby != n.lobby {
			return true
		}
		switch {
		case state&steamMemberEntered != 0:
			n.events = append(n.events, SteamNetEvent{Kind: SteamNetJoined, Lobby: lobby, User: user, Code: state})
			steamNetAcceptWaiting()
		case state&steamMemberGone != 0:
			id := steamIdentityOf(user)
			n.closeSession(n.messages, &id)
			n.events = append(n.events, SteamNetEvent{Kind: SteamNetLeft, Lobby: lobby, User: user, Code: state})
		}
	case steamLobbyJoinRequested:
		n.events = append(n.events, SteamNetEvent{Kind: SteamNetJoinRequest, Lobby: steamU64(p, 0), User: steamU64(p, 8)})
	case steamNetSessionRequest:
		// Steam drops a player's messages until a session with it is
		// accepted: only members of this player's lobby are.
		// One can ask before Steam has told this machine it is in the lobby,
		// or that it came in: it waits until then.
		from := steamU64(p, steamIdentitySteamIDField)
		if n.waiting == nil {
			n.waiting = map[uint64]bool{}
		}
		n.waiting[from] = true
		steamNetAcceptWaiting()
	case steamNetSessionFailed:
		// AutoRestartBrokenSession tries again with the next message.
	default:
		return false
	}
	return true
}

// steamNetEntered handles LobbyEnter_t, which comes both as a callback and
// as the end of the call that made or joined the lobby: only the first
// counts.
func steamNetEntered(p unsafe.Pointer) {
	n := &steamNet
	lobby, response := steamU64(p, 0), steamU32(p, 16)
	if response != steamEnterSuccess {
		n.events = append(n.events, SteamNetEvent{Kind: SteamNetEntered, Lobby: lobby, Code: response})
		return
	}
	if lobby == n.lobby {
		return
	}
	n.lobby = lobby
	n.events = append(n.events, SteamNetEvent{Kind: SteamNetEntered, Lobby: lobby, Code: response})
	steamNetAcceptWaiting()
}

// steamNetAcceptWaiting accepts the sessions asked for by players who are
// in this player's lobby now.
func steamNetAcceptWaiting() {
	n := &steamNet
	if n.lobby == 0 {
		return
	}
	for user := range n.waiting {
		if steamNetMember(user) {
			id := steamIdentityOf(user)
			n.acceptSession(n.messages, &id)
			delete(n.waiting, user)
		}
	}
}

// steamNetMember says whether a player is in this player's lobby.
func steamNetMember(user uint64) bool {
	for _, m := range SteamLobbyMembers() {
		if m == user {
			return true
		}
	}
	return false
}

// stopSteamNet leaves the lobby, before Steam ends.
func stopSteamNet() {
	if steam.running {
		SteamLeaveLobby()
	}
	n := &steamNet
	n.user, n.friends, n.matchmaking, n.messages, n.utils = 0, 0, 0, 0, 0
	n.lobby, n.events, n.relays, n.waiting = 0, nil, false, nil
}
