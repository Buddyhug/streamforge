package sundayroom

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// Destination is the non-secret configuration needed to publish a manifest.
// The credential is intentionally represented as ciphertext at this boundary.
type Destination struct {
	Name                string `json:"name"`
	Endpoint            string `json:"endpoint"`
	EncryptedCredential string `json:"-"`
}

// ValidateEndpoint accepts only HTTPS destinations and rejects obvious local
// or private targets before any network client is constructed.
func ValidateEndpoint(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("destination endpoint must be an HTTPS URL without user info")
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()) {
		return fmt.Errorf("destination endpoint cannot target a local or private address")
	}
	return nil
}
