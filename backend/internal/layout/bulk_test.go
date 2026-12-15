package layout

import "testing"

func TestApplyFormatRulesPipeline(t *testing.T) {
	rules := []FormatRule{
		{Type: "strip_tags"},
		{Type: "regex_replace", Find: `\s*-\s*East$`, Replacement: " (East)"},
		{Type: "trim"},
		{Type: "case", CaseMode: "title"},
	}

	got, err := ApplyFormatRules("US | espn 2 FHD HEVC - East", rules)
	if err != nil {
		t.Fatalf("ApplyFormatRules failed: %v", err)
	}
	want := "Espn 2 (east)"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	// Prefix/suffix/replace test.
	got2, err := ApplyFormatRules("[VIP] HBO HD (Backup)", []FormatRule{
		{Type: "strip_prefix", Find: "[VIP] "},
		{Type: "strip_suffix", Find: " (Backup)"},
		{Type: "replace", Find: " HD", Replacement: ""},
	})
	if err != nil {
		t.Fatalf("ApplyFormatRules #2 failed: %v", err)
	}
	if got2 != "HBO" {
		t.Fatalf("got %q, want %q", got2, "HBO")
	}

	// Invalid regex returns an error cleanly.
	if _, err := ApplyFormatRules("ESPN", []FormatRule{{Type: "regex_replace", Find: "[unclosed"}}); err == nil {
		t.Fatalf("expected error for invalid regex")
	}
}
