package browser

// Owned reports whether the browser answering on c's port is the session's own (see ownedWS).
func Owned(c Config) bool {
	r := IsRunning(c)
	return r.Running && ownedWS(c, r.ws)
}
