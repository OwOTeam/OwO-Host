package main

// sameOwner has nothing to do on Windows: owohostctl runs as the user who owns the data folder.
func sameOwner(dir, file string) error { return nil }
