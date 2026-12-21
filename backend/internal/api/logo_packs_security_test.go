package api

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateExternalURLBlocksPrivateLogoPackSources(t *testing.T) {
	for _, raw := range []string{
		"http://127.0.0.1:8080/pack.json",
		"http://169.254.169.254/latest/meta-data/",
		"http://postgres:5432/pack.json",
	} {
		if _, err := validateExternalURL(raw, false); !errors.Is(err, errBlockedPrivateHost) {
			t.Errorf("expected %q to be blocked as private, got %v", raw, err)
		}
	}

	if _, err := validateExternalURL("https://cdn.example.com/pack.json", false); err != nil {
		t.Fatalf("expected public HTTPS source to be allowed, got %v", err)
	}
}

func TestReadAtMostRejectsOversizedLogoPackResponse(t *testing.T) {
	if _, err := readAtMost(strings.NewReader("123456789"), 8); !errors.Is(err, errPayloadTooLarge) {
		t.Fatalf("expected oversized logo pack response to be rejected, got %v", err)
	}
}
