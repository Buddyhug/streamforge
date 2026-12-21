package sundayroom

import "testing"

func TestValidateEndpoint(t *testing.T) {
	valid := []string{"https://room.example.com/publish", "https://room.example.com"}
	for _, endpoint := range valid {
		if err := ValidateEndpoint(endpoint); err != nil {
			t.Errorf("expected %q to be valid: %v", endpoint, err)
		}
	}
	invalid := []string{"http://room.example.com", "https://127.0.0.1/publish", "https://10.0.0.8/publish", "https://user:pass@room.example.com", "https://room.example.com/publish?token=secret", "https://room.example.com/publish#fragment"}
	for _, endpoint := range invalid {
		if err := ValidateEndpoint(endpoint); err == nil {
			t.Errorf("expected %q to be rejected", endpoint)
		}
	}
}
