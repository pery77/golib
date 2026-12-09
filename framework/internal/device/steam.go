package device

// Steam in the contract: Valve's Steamworks API, a library of Valve's that
// golib copies next to a game built with the build tag steam, called through
// purego (steam_desktop.go). Without the tag, and in a browser, the same
// functions do nothing (steam_off.go), so a game built without it neither
// carries nor needs the library.
//
// The names below are Steamworks' flat C API of SDK 1.65, whose interfaces
// carry their versions in their names. A newer SDK keeps the old versions
// working; when GoLib moves to new ones, these change with them (see
// docs/tooling.md#steamworks).
const (
	steamUserStatsInterface       = "SteamAPI_SteamUserStats_v013"
	steamAppsInterface            = "SteamAPI_SteamApps_v009"
	steamUtilsInterface           = "SteamAPI_SteamUtils_v011"
	steamHTMLSurfaceInterface     = "SteamAPI_SteamHTMLSurface_v005"
	steamUserInterface            = "SteamAPI_SteamUser_v023"
	steamFriendsInterface         = "SteamAPI_SteamFriends_v018"
	steamMatchmakingInterface     = "SteamAPI_SteamMatchmaking_v009"
	steamMessagesInterface        = "SteamAPI_SteamNetworkingMessages_SteamAPI_v002"
	steamNetworkingUtilsInterface = "SteamAPI_SteamNetworkingUtils_SteamAPI_v004"
)

// The results of SteamAPI_InitFlat, ESteamAPIInitResult.
const (
	steamInitOK              = 0
	steamInitFailedGeneric   = 1 // some other failure
	steamInitNoSteamClient   = 2 // Steam isn't running, or isn't logged in
	steamInitVersionMismatch = 3 // the Steam client is older than the library
)

// steamHardwareSteamDeck is ESteamHardwareType's Steam Deck, which
// ISteamUtils::IsRunningOnSteamHardware returns there (SDK 1.65 replaced
// IsSteamRunningOnSteamDeck with it).
const steamHardwareSteamDeck = 1
