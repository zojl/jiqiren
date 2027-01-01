package command

import (
	"strings"
	"testing"
)

func TestGenerateLoginCode(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		code, err := generateLoginCode()
		if (err != nil) {
			t.Fatal(err)
		}

		if (len(code) != loginCodeLength) {
			t.Fatalf("code %q has %d characters, want %d", code, len(code), loginCodeLength)
		}

		for _, character := range code {
			if (!strings.ContainsRune(loginCodeAlphabet, character)) {
				t.Fatalf("code %q uses a character outside the alphabet", code)
			}
		}

		if (seen[code]) {
			t.Fatalf("code %q repeated within 1000 draws", code)
		}
		seen[code] = true
	}
}

func TestLoginReply(t *testing.T) {
	panel := loginReply("ABCD1234", "")
	if (!strings.HasPrefix(panel, "https://jiqiren.huoqiang.ltd/?login=ABCD1234\n")) {
		t.Fatalf("panel link: %q", panel)
	}
	casino := loginReply("ABCD1234", "casino")
	if (!strings.HasPrefix(casino, "🎰 Казино: https://jiqiren.huoqiang.ltd/?login=ABCD1234&to=casino\n")) {
		t.Fatalf("casino link: %q", casino)
	}
	// An unknown destination never ends up in the link.
	if (strings.Contains(loginReply("ABCD1234", "https://evil.example"), "evil")) {
		t.Fatal("unknown destination in the link")
	}
}
