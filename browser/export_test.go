package browser

// Owned reports whether the browser answering on config's port is the session's own (see
// ownedWebSocket).
func Owned(config Config) bool {
	webSocket := WebSocketURL(config)
	return webSocket != "" && ownedWebSocket(config, webSocket)
}
