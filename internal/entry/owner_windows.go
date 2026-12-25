package entry

import "os"

// ownerOf has nothing to do on Windows: owohostctl runs as the user who owns the data folder.
func ownerOf(string, *os.File) error { return nil }
