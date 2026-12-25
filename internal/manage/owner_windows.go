package manage

// trusted: on Windows the permissions of the VM folder decide who may put files there.
func trusted(string) bool { return true }
