package basispoints

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// MaxProtocolBodyBytes is the ceiling for a request and its converted wire body.
// The gateway can apply a smaller HTTP limit before reading the request.
const MaxProtocolBodyBytes = 64 << 20

const (
	maxJSONDepth      = 128
	maxJSONSeparators = 256 << 10
	maxStreamEvents   = 65536
	maxSearchCalls    = 16
	maxCatalogTools   = 1024
)

var errBodyLimit = errors.New("basispoints protocol body exceeds 64 MiB")

// Check shape before decoding into maps and slices. A small array of tiny
// values can require far more heap than an equally sized inline image string.
// encoding/json remains responsible for all syntax and escape validation.
func checkJSONBudget(raw []byte) error {
	if len(raw) > MaxProtocolBodyBytes {
		return errBodyLimit
	}
	depth, separators := 0, 0
	quoted := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if quoted {
			switch c {
			case '\\':
				i++
			case '"':
				quoted = false
			}
			continue
		}
		switch c {
		case '"':
			quoted = true
		case '[', '{':
			depth++
			if depth > maxJSONDepth {
				return errors.New("basispoints JSON exceeds the nesting limit")
			}
		case ']', '}':
			depth--
		case ',', ':':
			separators++
			if separators > maxJSONSeparators {
				return errors.New("basispoints JSON exceeds the item limit")
			}
		}
	}
	return nil
}

func marshalBody(value any) ([]byte, error) {
	raw, err := json.Marshal(value)
	if len(raw) > MaxProtocolBodyBytes {
		return nil, errBodyLimit
	}
	return raw, err
}

// Validate upstream-controlled names before putting them in a literal SSE header.
// Charge each complete frame before writing it, including its framing bytes.
type eventWriter struct {
	out   io.Writer
	bytes int
}

func (w *eventWriter) write(kind string, payload object) error {
	if len(kind) == 0 || len(kind) > 128 || strings.IndexFunc(kind, func(c rune) bool {
		allowed := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-'
		return !allowed
	}) >= 0 {
		return errors.New("basispoints invalid SSE event name")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	size := len("event: \ndata: \n\n") + len(kind) + len(raw)
	if size > MaxProtocolBodyBytes-w.bytes {
		return errors.New("basispoints converted stream exceeds 64 MiB")
	}
	w.bytes += size
	if _, err = fmt.Fprintf(w.out, "event: %s\ndata: ", kind); err != nil {
		return err
	}
	if _, err = w.out.Write(raw); err != nil {
		return err
	}
	_, err = io.WriteString(w.out, "\n\n")
	return err
}
