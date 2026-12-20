package notify

import "testing"

func TestValidateWebhookURL(t *testing.T) {
	valid := []string{
		"https://discord.example.com/api/webhooks/123/token",
		"https://hooks.example.com/notify?token=redacted",
	}
	for _, raw := range valid {
		if err := validateWebhookURL(raw); err != nil {
			t.Errorf("expected %q to be valid: %v", raw, err)
		}
	}

	invalid := []string{
		"http://discord.example.com/api/webhooks/123/token",
		"https:///missing-host",
		"https://user:password@hooks.example.com/notify",
		"ftp://hooks.example.com/notify",
	}
	for _, raw := range invalid {
		if err := validateWebhookURL(raw); err == nil {
			t.Errorf("expected %q to be rejected", raw)
		}
	}
}
