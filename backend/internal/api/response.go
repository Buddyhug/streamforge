package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

type errorEnvelope struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorEnvelope{
		Error: errorBody{
			Code:    code,
			Message: message,
		},
	})
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

// decodeJSONWithLimit rejects oversized JSON even when the first JSON value
// itself is valid before the request body ends. This is used for backup restore,
// where the payload is intentionally larger than normal editor mutations.
func decodeJSONWithLimit(r io.Reader, dst any, maxBytes int64) error {
	counted := &countingReader{reader: r}
	dec := json.NewDecoder(io.LimitReader(counted, maxBytes+1))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if counted.n > maxBytes {
			return errPayloadTooLarge
		}
		return err
	}
	if counted.n > maxBytes {
		return errPayloadTooLarge
	}

	var extra any
	if err := dec.Decode(&extra); err != nil {
		if errors.Is(err, io.EOF) {
			if counted.n > maxBytes {
				return errPayloadTooLarge
			}
			return nil
		}
		if counted.n > maxBytes {
			return errPayloadTooLarge
		}
		return err
	}
	return errors.New("multiple JSON values")
}

type countingReader struct {
	reader io.Reader
	n      int64
}

func (r *countingReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	r.n += int64(n)
	return n, err
}
