package sundayroom

import "testing"

func TestNormalizeHistoryLimit(t *testing.T) {
	tests := []struct {
		name  string
		input int
		want  int
	}{
		{name: "default", input: 0, want: 20},
		{name: "negative uses default", input: -4, want: 20},
		{name: "keeps requested limit", input: 12, want: 12},
		{name: "caps large limit", input: 500, want: 100},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizeHistoryLimit(tt.input); got != tt.want {
				t.Fatalf("normalizeHistoryLimit(%d) = %d, want %d", tt.input, got, tt.want)
			}
		})
	}
}
