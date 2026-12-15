package api

import (
	"net/http"
	"strings"
)

// LanguageOption describes a filterable language across EPG, Sources, and TV Guide.
type LanguageOption struct {
	Code      string   `json:"code"`
	Name      string   `json:"name"`
	Countries []string `json:"countries"`
	TagRegex  string   `json:"-"`
	IDSuffix  string   `json:"-"`
}

var supportedLanguages = []LanguageOption{
	{
		Code:      "en",
		Name:      "English",
		Countries: []string{"US", "UK", "GB", "CA", "AU", "NZ", "IE"},
		TagRegex:  `(^|[\s|\[:(/-])(us|usa|uk|gb|ca|can|au|aus|nz|ie|en|eng|english)([\s|\]:)/-]|$)`,
		IDSuffix:  `\.(us|uk|gb|ca|au|nz|ie)([0-9]*)$`,
	},
	{
		Code:      "es",
		Name:      "Spanish (Español)",
		Countries: []string{"ES", "MX", "AR", "CO", "CL", "PE", "LATAM"},
		TagRegex:  `(^|[\s|\[:(/-])(es|esp|mx|mex|latam|latino|spanish|espanol|español|ar|co|cl)([\s|\]:)/-]|$)`,
		IDSuffix:  `\.(es|mx|ar|co|cl|pe)([0-9]*)$`,
	},
	{
		Code:      "fr",
		Name:      "French (Français)",
		Countries: []string{"FR", "QC", "BE", "CH"},
		TagRegex:  `(^|[\s|\[:(/-])(fr|fra|french|francais|français|qc|quebec)([\s|\]:)/-]|$)`,
		IDSuffix:  `\.(fr|qc|be)([0-9]*)$`,
	},
	{
		Code:      "de",
		Name:      "German (Deutsch)",
		Countries: []string{"DE", "AT", "CH"},
		TagRegex:  `(^|[\s|\[:(/-])(de|ger|deutsch|german|at|dach)([\s|\]:)/-]|$)`,
		IDSuffix:  `\.(de|at)([0-9]*)$`,
	},
	{
		Code:      "it",
		Name:      "Italian (Italiano)",
		Countries: []string{"IT"},
		TagRegex:  `(^|[\s|\[:(/-])(it|ita|italy|italian|italiano)([\s|\]:)/-]|$)`,
		IDSuffix:  `\.it([0-9]*)$`,
	},
	{
		Code:      "pt",
		Name:      "Portuguese (Português)",
		Countries: []string{"PT", "BR"},
		TagRegex:  `(^|[\s|\[:(/-])(pt|por|br|bra|brazil|brasil|portugues|portuguese)([\s|\]:)/-]|$)`,
		IDSuffix:  `\.(pt|br)([0-9]*)$`,
	},
	{
		Code:      "ar",
		Name:      "Arabic (العربية)",
		Countries: []string{"AR", "AE", "SA", "EG", "QA", "LB", "MA"},
		TagRegex:  `(^|[\s|\[:(/-])(ar|arb|arabic|mena|uae|ksa|egypt)([\s|\]:)/-]|$)`,
		IDSuffix:  `\.(ae|sa|eg|qa|lb|ma)([0-9]*)$`,
	},
	{
		Code:      "tr",
		Name:      "Turkish (Türkçe)",
		Countries: []string{"TR"},
		TagRegex:  `(^|[\s|\[:(/-])(tr|tur|turk|turkey|turkish)([\s|\]:)/-]|$)`,
		IDSuffix:  `\.tr([0-9]*)$`,
	},
	{
		Code:      "hi",
		Name:      "Hindi / South Asian",
		Countries: []string{"IN", "PK"},
		TagRegex:  `(^|[\s|\[:(/-])(in|ind|hindi|india|desi|bollywood|pk)([\s|\]:)/-]|$)`,
		IDSuffix:  `\.(in|pk)([0-9]*)$`,
	},
	{
		Code:      "nl",
		Name:      "Dutch (Nederlands)",
		Countries: []string{"NL", "BE"},
		TagRegex:  `(^|[\s|\[:(/-])(nl|dutch|ned|nederland)([\s|\]:)/-]|$)`,
		IDSuffix:  `\.nl([0-9]*)$`,
	},
}

func lookupLanguage(code string) (LanguageOption, bool) {
	c := strings.ToLower(strings.TrimSpace(code))
	for _, opt := range supportedLanguages {
		if opt.Code == c {
			return opt, true
		}
	}
	return LanguageOption{}, false
}

func (s *Server) handleListLanguages(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"languages": supportedLanguages,
	})
}
