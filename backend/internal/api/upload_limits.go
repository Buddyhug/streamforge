package api

import (
	"errors"
	"io"
	"net/http"
)

const (
	// Small control-plane uploads are deliberately bounded well below the
	// ingestion limits so malformed requests cannot consume unbounded memory or
	// temporary disk space.
	maxLogoRequestBytes     int64 = 8 << 20
	maxSubtitleRequestBytes int64 = 8 << 20
	maxSubtitleBytes        int64 = 5 << 20
	maxBackupRequestBytes   int64 = 128 << 20
	maxBackupJSONBytes      int64 = 64 << 20

	// M3U and XMLTV are streamed by the ingest package and may legitimately be
	// hundreds of megabytes. Keep a finite ceiling, but do not regress the
	// documented 300 MB XMLTV use case.
	maxM3URequestBytes int64 = 512 << 20
	maxEPGRequestBytes int64 = 512 << 20
)

var errPayloadTooLarge = errors.New("payload too large")

func limitRequestBody(w http.ResponseWriter, r *http.Request, maxBytes int64) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
}

func cleanupMultipartForm(r *http.Request) {
	if r.MultipartForm != nil {
		_ = r.MultipartForm.RemoveAll()
	}
}

func isPayloadTooLarge(err error) bool {
	if errors.Is(err, errPayloadTooLarge) {
		return true
	}
	var maxErr *http.MaxBytesError
	return errors.As(err, &maxErr)
}

func writePayloadTooLarge(w http.ResponseWriter, message string) {
	writeError(w, http.StatusRequestEntityTooLarge, "file_too_large", message)
}

// readAtMost reads a small control-plane payload while rejecting, rather than
// silently truncating, data that exceeds the configured limit.
func readAtMost(r io.Reader, maxBytes int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxBytes {
		return nil, errPayloadTooLarge
	}
	return b, nil
}
