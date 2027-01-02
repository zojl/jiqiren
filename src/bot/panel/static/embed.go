package static

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
)

//go:embed style.css panel.js
var Files embed.FS

// Version changes whenever the files do — a hash of their contents. Pages
// link the files with ?v=Version, so a new deploy is never served from a
// cached old copy.
var Version = func() string {
	digest := sha256.New()
	for _, name := range []string{"style.css", "panel.js"} {
		content, err := Files.ReadFile(name)
		if (err != nil) {
			panic(err)
		}
		digest.Write(content)
	}

	return hex.EncodeToString(digest.Sum(nil))[:12]
}()
