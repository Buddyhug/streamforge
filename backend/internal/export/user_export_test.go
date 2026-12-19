package export

import "testing"

func TestBuildProxyStreamURL(t *testing.T) {
	got := BuildProxyStreamURL("https://streamforge.example/", "room/user", "pass?word", 42)
	want := "https://streamforge.example/live/room%2Fuser/pass%3Fword/42.ts"
	if got != want {
		t.Fatalf("BuildProxyStreamURL() = %q, want %q", got, want)
	}
}
