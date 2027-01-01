package auth

import "testing"

func TestLoginDestination(t *testing.T) {
	cases := map[string]string{
		"": "/panel",
		"casino": "/panel/casino",
		// Only known names: never a path or URL taken from the link.
		"/panel/managers": "/panel",
		"https://evil.example": "/panel",
		"//evil.example": "/panel",
	}
	for to, want := range cases {
		if got := LoginDestination(to); (got != want) {
			t.Errorf("LoginDestination(%q) = %q, want %q", to, got, want)
		}
	}
	if (!IsLoginDestination("casino") || IsLoginDestination("evil")) {
		t.Fatal("IsLoginDestination")
	}
}
