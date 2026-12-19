package core

// GuardProfileOperation pins an entire external operation to its initial profile.
// It is a package function so it is never exposed as an RPC/Wails method.
func GuardProfileOperation(a *App) func() { a.profileGate.RLock(); return a.profileGate.RUnlock }
